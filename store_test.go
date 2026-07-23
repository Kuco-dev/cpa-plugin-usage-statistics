package main

import (
	"testing"
	"time"
)

func TestRetentionCleanup(t *testing.T) {
	svc := newTestService(t)

	old := `{"timestamp":"2024-01-01T00:00:00Z","model":"m-old","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}` + "\n"
	fresh := `{"timestamp":"2026-07-23T01:00:00Z","model":"m-new","prompt_tokens":20,"completion_tokens":10,"total_tokens":30}` + "\n"
	writeLog(t, svc, old+fresh)

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 2 {
		t.Fatalf("events = %d, want 2", got)
	}

	// Aggregate retention is longer than detail retention, so expired detail
	// rows must survive as daily aggregates.
	result, errCleanup := svc.db.runCleanup(365, 3650, testNow)
	if errCleanup != nil {
		t.Fatalf("runCleanup() error = %v", errCleanup)
	}
	if result.DeletedEvents != 1 {
		t.Fatalf("deleted = %d, want 1 (only >365d old)", result.DeletedEvents)
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("remaining = %d, want 1", got)
	}

	// Expired detail rows must be preserved in daily aggregates.
	var aggEvents int64
	_ = svc.db.db.QueryRow(`SELECT COALESCE(SUM(events),0) FROM daily_usage_aggregates WHERE model = 'm-old'`).Scan(&aggEvents)
	if aggEvents != 1 {
		t.Fatalf("aggregated events = %d, want 1", aggEvents)
	}

	// Last cleanup metadata is recorded.
	lastAt, lastResult := svc.db.lastCleanup()
	if lastAt == "" || lastResult == nil {
		t.Fatal("expected last cleanup metadata")
	}
}

func TestMaybeCleanupSkipsWithin24h(t *testing.T) {
	svc := newTestService(t)
	if _, errCleanup := svc.db.runCleanup(365, 365, testNow); errCleanup != nil {
		t.Fatalf("runCleanup() error = %v", errCleanup)
	}
	firstAt, _ := svc.db.lastCleanup()

	svc.maybeCleanup(testNow.Add(1 * time.Hour))
	secondAt, _ := svc.db.lastCleanup()
	if firstAt != secondAt {
		t.Fatal("cleanup must not run again within 24h")
	}

	svc.maybeCleanup(testNow.Add(25 * time.Hour))
	thirdAt, _ := svc.db.lastCleanup()
	if thirdAt == firstAt {
		t.Fatal("cleanup must run after 24h")
	}
}

func TestPricingRuleVersioningAndCost(t *testing.T) {
	svc := newTestService(t)
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"model-a","prompt_tokens":1000000,"completion_tokens":500000,"total_tokens":1500000}`+"\n")

	// Collect before pricing exists: cost must be NULL, not 0.
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	var nullCosts int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events WHERE estimated_cost_usd IS NULL`).Scan(&nullCosts)
	if nullCosts != 1 {
		t.Fatalf("null costs = %d, want 1", nullCosts)
	}

	// Register pricing: $3/M input, $15/M output.
	rule, errUpsert := svc.db.upsertPricingRule("model-a", 3, 15)
	if errUpsert != nil {
		t.Fatalf("upsertPricingRule() error = %v", errUpsert)
	}
	if rule.Version != 1 {
		t.Fatalf("version = %d, want 1", rule.Version)
	}

	// Fill unpriced events.
	updated, errFill := svc.fillUnpricedCosts("model-a", rule)
	if errFill != nil {
		t.Fatalf("fillUnpricedCosts() error = %v", errFill)
	}
	if updated != 1 {
		t.Fatalf("updated = %d, want 1", updated)
	}
	var cost float64
	_ = svc.db.db.QueryRow(`SELECT estimated_cost_usd FROM usage_events WHERE model = 'model-a'`).Scan(&cost)
	// 1M input @ $3/M + 0.5M output @ $15/M = 3 + 7.5 = 10.5
	if cost < 10.499999 || cost > 10.500001 {
		t.Fatalf("cost = %v, want 10.5", cost)
	}

	// New rule version bumps; old events unchanged without explicit recalc.
	rule2, errUpsert2 := svc.db.upsertPricingRule("model-a", 6, 30)
	if errUpsert2 != nil {
		t.Fatalf("upsertPricingRule() v2 error = %v", errUpsert2)
	}
	if rule2.Version != 2 {
		t.Fatalf("version = %d, want 2", rule2.Version)
	}
	updated2, _ := svc.fillUnpricedCosts("model-a", rule2)
	if updated2 != 0 {
		t.Fatalf("fill after priced = %d, want 0 (past costs kept)", updated2)
	}
	_ = svc.db.db.QueryRow(`SELECT estimated_cost_usd FROM usage_events WHERE model = 'model-a'`).Scan(&cost)
	if cost < 10.499999 || cost > 10.500001 {
		t.Fatalf("cost changed without explicit recalc: %v", cost)
	}

	// Explicit recalculation applies the new rule.
	recalced, errRecalc := svc.recalculateModelCosts("model-a", rule2)
	if errRecalc != nil {
		t.Fatalf("recalculateModelCosts() error = %v", errRecalc)
	}
	if recalced != 1 {
		t.Fatalf("recalced = %d, want 1", recalced)
	}
	_ = svc.db.db.QueryRow(`SELECT estimated_cost_usd FROM usage_events WHERE model = 'model-a'`).Scan(&cost)
	if cost < 20.999999 || cost > 21.000001 {
		t.Fatalf("cost = %v, want 21.0 after recalc", cost)
	}
}

func TestExchangeRateLifecycle(t *testing.T) {
	svc := newTestService(t)

	// Unset by default: rate is nil, never 0.
	settings, errGet := svc.db.exchangeRate()
	if errGet != nil {
		t.Fatalf("exchangeRate() error = %v", errGet)
	}
	if settings.Rate != nil {
		t.Fatalf("default rate = %v, want nil (unset)", settings.Rate)
	}
	if settings.BaseCurrency != "USD" || settings.QuoteCurrency != "KRW" {
		t.Fatalf("currencies = %s/%s, want USD/KRW", settings.BaseCurrency, settings.QuoteCurrency)
	}

	saved, errSave := svc.db.saveExchangeRate(1385.5, "manual test", "")
	if errSave != nil {
		t.Fatalf("saveExchangeRate() error = %v", errSave)
	}
	if saved.Rate == nil || *saved.Rate != 1385.5 {
		t.Fatalf("rate = %v, want 1385.5", saved.Rate)
	}
	if saved.Source != "manual" || saved.EffectiveAt == "" || saved.UpdatedAt == "" {
		t.Fatalf("metadata missing: %+v", saved)
	}
}

func TestCostAccumulationPrecision(t *testing.T) {
	// 10,000 events of 13 input tokens at $0.15/M must not drift.
	rule := pricingRule{InputPricePerMillion: 0.15, OutputPricePerMillion: 0.6}
	var totalNano int64
	for i := 0; i < 10000; i++ {
		totalNano += tokensCostNano(13, rule.InputPricePerMillion)
	}
	// 13 tokens * 0.15/1e6 USD = 1.95e-6 USD = 1950 nanoUSD each.
	if totalNano != 1950*10000 {
		t.Fatalf("accumulated nanoUSD = %d, want %d", totalNano, 1950*10000)
	}
}

func TestSchemaMigrationIdempotent(t *testing.T) {
	svc := newTestService(t)
	// Running migrate twice must be a no-op.
	if errMigrate := svc.db.migrate(); errMigrate != nil {
		t.Fatalf("second migrate() error = %v", errMigrate)
	}
	var version int
	_ = svc.db.db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&version)
	if version != dbSchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, dbSchemaVersion)
	}
}
