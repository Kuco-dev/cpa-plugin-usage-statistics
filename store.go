package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const dbSchemaVersion = 1

type store struct {
	db *sql.DB
}

func openStore(path string) (*store, error) {
	if errDir := ensureParentDir(path); errDir != nil {
		return nil, errDir
	}
	dsn := "file:" + strings.ReplaceAll(path, "\\", "/") + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, errOpen := sql.Open("sqlite", dsn)
	if errOpen != nil {
		return nil, fmt.Errorf("open sqlite: %w", errOpen)
	}
	// Single writer: the plugin owns this database exclusively.
	db.SetMaxOpenConns(1)

	s := &store{db: db}
	if errWAL := s.enableWALIfSupported(); errWAL != nil {
		_ = db.Close()
		return nil, errWAL
	}
	if errMigrate := s.migrate(); errMigrate != nil {
		_ = db.Close()
		return nil, errMigrate
	}
	return s, nil
}

// enableWALIfSupported tests WAL on the current filesystem and falls back to
// the default journal mode when WAL cannot be activated.
func (s *store) enableWALIfSupported() error {
	var mode string
	if errWAL := s.db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); errWAL != nil {
		return fmt.Errorf("set journal mode: %w", errWAL)
	}
	// If WAL is unsupported SQLite keeps a working fallback mode; both are fine.
	return nil
}

func (s *store) close() {
	if s == nil || s.db == nil {
		return
	}
	_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	_, _ = s.db.Exec("PRAGMA optimize")
	_ = s.db.Close()
}

func (s *store) migrate() error {
	if _, errCreate := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); errCreate != nil {
		return fmt.Errorf("create schema_migrations: %w", errCreate)
	}

	var current int
	if errScan := s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); errScan != nil {
		return errScan
	}
	if current >= dbSchemaVersion {
		return nil
	}

	tx, errBegin := s.db.Begin()
	if errBegin != nil {
		return errBegin
	}
	defer func() { _ = tx.Rollback() }()

	if current < 1 {
		statements := []string{
			`CREATE TABLE IF NOT EXISTS usage_events (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				event_fingerprint TEXT NOT NULL UNIQUE,
				timestamp TEXT NOT NULL,
				model TEXT NOT NULL,
				input_tokens INTEGER NOT NULL,
				output_tokens INTEGER NOT NULL,
				reported_total_tokens INTEGER,
				calculated_total_tokens INTEGER NOT NULL,
				total_tokens_mismatch INTEGER NOT NULL DEFAULT 0,
				estimated_cost_usd REAL,
				pricing_rule_id TEXT,
				pricing_rule_version INTEGER,
				source_path TEXT NOT NULL,
				source_offset INTEGER,
				source_file_identity TEXT,
				parse_warnings TEXT,
				collected_at TEXT NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_events_timestamp ON usage_events(timestamp)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_events_model ON usage_events(model)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_events_timestamp_model ON usage_events(timestamp, model)`,
			`CREATE TABLE IF NOT EXISTS collector_state (
				source_path TEXT PRIMARY KEY,
				file_identity TEXT,
				last_offset INTEGER NOT NULL DEFAULT 0,
				last_size INTEGER NOT NULL DEFAULT 0,
				partial_line TEXT,
				last_event_timestamp TEXT,
				last_success_at TEXT,
				last_error TEXT,
				updated_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS pricing_rules (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				model TEXT NOT NULL,
				input_price_per_million REAL NOT NULL,
				output_price_per_million REAL NOT NULL,
				version INTEGER NOT NULL DEFAULT 1,
				effective_at TEXT NOT NULL,
				updated_at TEXT NOT NULL,
				active INTEGER NOT NULL DEFAULT 1
			)`,
			`CREATE INDEX IF NOT EXISTS idx_pricing_rules_model ON pricing_rules(model, active)`,
			`CREATE TABLE IF NOT EXISTS exchange_rate_settings (
				id INTEGER PRIMARY KEY CHECK (id = 1),
				base_currency TEXT NOT NULL DEFAULT 'USD',
				quote_currency TEXT NOT NULL DEFAULT 'KRW',
				rate REAL,
				source TEXT NOT NULL DEFAULT 'manual',
				source_name TEXT,
				effective_at TEXT,
				updated_at TEXT
			)`,
			`INSERT OR IGNORE INTO exchange_rate_settings (id) VALUES (1)`,
			`CREATE TABLE IF NOT EXISTS parser_errors (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				source_path TEXT NOT NULL,
				source_offset INTEGER,
				reason TEXT NOT NULL,
				occurred_at TEXT NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS daily_usage_aggregates (
				day TEXT NOT NULL,
				model TEXT NOT NULL,
				events INTEGER NOT NULL,
				input_tokens INTEGER NOT NULL,
				output_tokens INTEGER NOT NULL,
				total_tokens INTEGER NOT NULL,
				estimated_cost_usd REAL,
				updated_at TEXT NOT NULL,
				PRIMARY KEY (day, model)
			)`,
			`CREATE TABLE IF NOT EXISTS meta (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL
			)`,
		}
		for _, stmt := range statements {
			if _, errExec := tx.Exec(stmt); errExec != nil {
				return fmt.Errorf("migration v1: %w", errExec)
			}
		}
		if _, errMark := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (1, ?)`, time.Now().UTC().Format(time.RFC3339)); errMark != nil {
			return errMark
		}
	}

	return tx.Commit()
}

// ---- meta ----

func (s *store) metaValue(key string) (string, error) {
	var value string
	errScan := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(errScan, sql.ErrNoRows) {
		return "", nil
	}
	return value, errScan
}

func (s *store) setMetaValue(key, value string) error {
	_, errExec := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return errExec
}

// collectorSecret loads (or creates once) the per-database HMAC secret.
func (s *store) collectorSecret() ([]byte, error) {
	existing, errGet := s.metaValue("collector_secret")
	if errGet != nil {
		return nil, errGet
	}
	if existing != "" {
		return []byte(existing), nil
	}
	secret, errNew := newCollectorSecret()
	if errNew != nil {
		return nil, errNew
	}
	if errSet := s.setMetaValue("collector_secret", secret); errSet != nil {
		return nil, errSet
	}
	return []byte(secret), nil
}

// ---- collector state ----

type collectorState struct {
	SourcePath         string
	FileIdentity       string
	LastOffset         int64
	LastSize           int64
	PartialLine        string
	LastEventTimestamp string
	LastSuccessAt      string
	LastError          string
}

func (s *store) loadCollectorState(sourcePath string) (collectorState, error) {
	state := collectorState{SourcePath: sourcePath}
	row := s.db.QueryRow(`SELECT file_identity, last_offset, last_size, COALESCE(partial_line, ''),
		COALESCE(last_event_timestamp, ''), COALESCE(last_success_at, ''), COALESCE(last_error, '')
		FROM collector_state WHERE source_path = ?`, sourcePath)
	errScan := row.Scan(&state.FileIdentity, &state.LastOffset, &state.LastSize,
		&state.PartialLine, &state.LastEventTimestamp, &state.LastSuccessAt, &state.LastError)
	if errors.Is(errScan, sql.ErrNoRows) {
		return state, nil
	}
	return state, errScan
}

func (s *store) saveCollectorState(state collectorState) error {
	_, errExec := s.db.Exec(`INSERT INTO collector_state
		(source_path, file_identity, last_offset, last_size, partial_line, last_event_timestamp, last_success_at, last_error, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_path) DO UPDATE SET
			file_identity = excluded.file_identity,
			last_offset = excluded.last_offset,
			last_size = excluded.last_size,
			partial_line = excluded.partial_line,
			last_event_timestamp = excluded.last_event_timestamp,
			last_success_at = excluded.last_success_at,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		state.SourcePath, state.FileIdentity, state.LastOffset, state.LastSize,
		state.PartialLine, state.LastEventTimestamp, state.LastSuccessAt, state.LastError,
		time.Now().UTC().Format(time.RFC3339))
	return errExec
}

// ---- events ----

// insertEvents writes a batch of events in one transaction. Duplicate
// fingerprints are ignored. Returns the number of inserted rows.
func (s *store) insertEvents(events []usageEvent, fingerprints []string, fileIdentity string, costs []*float64, ruleIDs []*int64, ruleVersions []*int64) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	tx, errBegin := s.db.Begin()
	if errBegin != nil {
		return 0, errBegin
	}
	defer func() { _ = tx.Rollback() }()

	stmt, errPrepare := tx.Prepare(`INSERT OR IGNORE INTO usage_events
		(event_fingerprint, timestamp, model, input_tokens, output_tokens,
		 reported_total_tokens, calculated_total_tokens, total_tokens_mismatch,
		 estimated_cost_usd, pricing_rule_id, pricing_rule_version,
		 source_path, source_offset, source_file_identity, parse_warnings, collected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if errPrepare != nil {
		return 0, errPrepare
	}
	defer func() { _ = stmt.Close() }()

	inserted := 0
	for i, event := range events {
		var warningsJSON any
		if len(event.ParseWarnings) > 0 {
			raw, _ := json.Marshal(event.ParseWarnings)
			warningsJSON = string(raw)
		}
		var reported any
		if event.ReportedTotalTokens != nil {
			reported = *event.ReportedTotalTokens
		}
		var cost, ruleID, ruleVersion any
		if costs[i] != nil {
			cost = *costs[i]
		}
		if ruleIDs[i] != nil {
			ruleID = fmt.Sprintf("%d", *ruleIDs[i])
		}
		if ruleVersions[i] != nil {
			ruleVersion = *ruleVersions[i]
		}
		result, errExec := stmt.Exec(
			fingerprints[i], event.Timestamp, event.Model,
			event.InputTokens, event.OutputTokens,
			reported, event.CalculatedTotalTokens, boolToInt(event.TotalTokensMismatch),
			cost, ruleID, ruleVersion,
			event.SourceFile, event.SourceOffset, fileIdentity, warningsJSON, event.CollectedAt)
		if errExec != nil {
			return 0, errExec
		}
		if n, _ := result.RowsAffected(); n > 0 {
			inserted++
		}
	}
	if errCommit := tx.Commit(); errCommit != nil {
		return 0, errCommit
	}
	return inserted, nil
}

func (s *store) recordParserError(sourcePath string, offset int64, reason string) {
	_, _ = s.db.Exec(`INSERT INTO parser_errors (source_path, source_offset, reason, occurred_at)
		VALUES (?, ?, ?, ?)`, sourcePath, offset, reason, time.Now().UTC().Format(time.RFC3339))
}

// ---- pricing ----

type pricingRule struct {
	ID                    int64   `json:"id"`
	Model                 string  `json:"model"`
	InputPricePerMillion  float64 `json:"inputPricePerMillion"`
	OutputPricePerMillion float64 `json:"outputPricePerMillion"`
	Version               int64   `json:"version"`
	EffectiveAt           string  `json:"effectiveAt"`
	UpdatedAt             string  `json:"updatedAt"`
	Active                bool    `json:"active"`
}

func (s *store) activePricingRules() (map[string]pricingRule, error) {
	rows, errQuery := s.db.Query(`SELECT id, model, input_price_per_million, output_price_per_million, version, effective_at, updated_at
		FROM pricing_rules WHERE active = 1`)
	if errQuery != nil {
		return nil, errQuery
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]pricingRule)
	for rows.Next() {
		var rule pricingRule
		if errScan := rows.Scan(&rule.ID, &rule.Model, &rule.InputPricePerMillion, &rule.OutputPricePerMillion, &rule.Version, &rule.EffectiveAt, &rule.UpdatedAt); errScan != nil {
			return nil, errScan
		}
		rule.Active = true
		out[rule.Model] = rule
	}
	return out, rows.Err()
}

// upsertPricingRule deactivates any existing active rule for the model and
// inserts a new versioned rule. Historical events keep their recorded cost.
func (s *store) upsertPricingRule(model string, inputPrice, outputPrice float64) (pricingRule, error) {
	tx, errBegin := s.db.Begin()
	if errBegin != nil {
		return pricingRule{}, errBegin
	}
	defer func() { _ = tx.Rollback() }()

	var version int64
	if errScan := tx.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM pricing_rules WHERE model = ?`, model).Scan(&version); errScan != nil {
		return pricingRule{}, errScan
	}
	version++
	if _, errDeactivate := tx.Exec(`UPDATE pricing_rules SET active = 0 WHERE model = ? AND active = 1`, model); errDeactivate != nil {
		return pricingRule{}, errDeactivate
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, errInsert := tx.Exec(`INSERT INTO pricing_rules
		(model, input_price_per_million, output_price_per_million, version, effective_at, updated_at, active)
		VALUES (?, ?, ?, ?, ?, ?, 1)`, model, inputPrice, outputPrice, version, now, now)
	if errInsert != nil {
		return pricingRule{}, errInsert
	}
	id, _ := result.LastInsertId()
	if errCommit := tx.Commit(); errCommit != nil {
		return pricingRule{}, errCommit
	}
	return pricingRule{ID: id, Model: model, InputPricePerMillion: inputPrice, OutputPricePerMillion: outputPrice, Version: version, EffectiveAt: now, UpdatedAt: now, Active: true}, nil
}

func (s *store) deactivatePricingRule(model string) error {
	_, errExec := s.db.Exec(`UPDATE pricing_rules SET active = 0 WHERE model = ? AND active = 1`, model)
	return errExec
}

// ---- exchange rate ----

type exchangeRateSettings struct {
	BaseCurrency  string   `json:"baseCurrency"`
	QuoteCurrency string   `json:"quoteCurrency"`
	Rate          *float64 `json:"rate"`
	Source        string   `json:"source"`
	SourceName    string   `json:"sourceName,omitempty"`
	EffectiveAt   string   `json:"effectiveAt,omitempty"`
	UpdatedAt     string   `json:"updatedAt,omitempty"`
}

func (s *store) exchangeRate() (exchangeRateSettings, error) {
	settings := exchangeRateSettings{BaseCurrency: "USD", QuoteCurrency: "KRW", Source: "manual"}
	var rate sql.NullFloat64
	var sourceName, effectiveAt, updatedAt sql.NullString
	row := s.db.QueryRow(`SELECT rate, source, source_name, effective_at, updated_at FROM exchange_rate_settings WHERE id = 1`)
	if errScan := row.Scan(&rate, &settings.Source, &sourceName, &effectiveAt, &updatedAt); errScan != nil {
		if errors.Is(errScan, sql.ErrNoRows) {
			return settings, nil
		}
		return settings, errScan
	}
	if rate.Valid {
		settings.Rate = &rate.Float64
	}
	settings.SourceName = sourceName.String
	settings.EffectiveAt = effectiveAt.String
	settings.UpdatedAt = updatedAt.String
	return settings, nil
}

func (s *store) saveExchangeRate(rate float64, sourceName, effectiveAt string) (exchangeRateSettings, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(effectiveAt) == "" {
		effectiveAt = now
	}
	_, errExec := s.db.Exec(`UPDATE exchange_rate_settings
		SET rate = ?, source = 'manual', source_name = ?, effective_at = ?, updated_at = ?
		WHERE id = 1`, rate, sourceName, effectiveAt, now)
	if errExec != nil {
		return exchangeRateSettings{}, errExec
	}
	return s.exchangeRate()
}

// ---- cleanup / retention ----

type cleanupResult struct {
	RanAt                string `json:"ranAt"`
	DeletedEvents        int64  `json:"deletedEvents"`
	DeletedAggregates    int64  `json:"deletedAggregates"`
	DeletedParserErrors  int64  `json:"deletedParserErrors"`
	AggregatedDays       int64  `json:"aggregatedDays"`
	RetentionDays        int    `json:"retentionDays"`
	AggregateRetention   int    `json:"aggregateRetentionDays"`
	DurationMilliseconds int64  `json:"durationMs"`
}

// runCleanup aggregates events older than the retention cutoff into
// daily_usage_aggregates and then deletes them, all in one transaction.
func (s *store) runCleanup(retentionDays, aggregateRetentionDays int, now time.Time) (cleanupResult, error) {
	started := time.Now()
	cutoff := now.UTC().AddDate(0, 0, -retentionDays).Format(time.RFC3339)
	aggregateCutoffDay := now.UTC().AddDate(0, 0, -aggregateRetentionDays).Format("2006-01-02")

	tx, errBegin := s.db.Begin()
	if errBegin != nil {
		return cleanupResult{}, errBegin
	}
	defer func() { _ = tx.Rollback() }()

	// Aggregate expiring detail rows into daily buckets before deletion.
	aggregated, errAggregate := tx.Exec(`INSERT INTO daily_usage_aggregates (day, model, events, input_tokens, output_tokens, total_tokens, estimated_cost_usd, updated_at)
		SELECT substr(timestamp, 1, 10) AS day, model, COUNT(*), SUM(input_tokens), SUM(output_tokens),
			SUM(COALESCE(reported_total_tokens, calculated_total_tokens)), SUM(estimated_cost_usd), ?
		FROM usage_events WHERE timestamp < ?
		GROUP BY day, model
		ON CONFLICT(day, model) DO UPDATE SET
			events = events + excluded.events,
			input_tokens = input_tokens + excluded.input_tokens,
			output_tokens = output_tokens + excluded.output_tokens,
			total_tokens = total_tokens + excluded.total_tokens,
			estimated_cost_usd = COALESCE(estimated_cost_usd, 0) + COALESCE(excluded.estimated_cost_usd, 0),
			updated_at = excluded.updated_at`,
		now.UTC().Format(time.RFC3339), cutoff)
	if errAggregate != nil {
		return cleanupResult{}, fmt.Errorf("aggregate expiring events: %w", errAggregate)
	}
	aggregatedRows, _ := aggregated.RowsAffected()

	deletedEvents, errDelete := tx.Exec(`DELETE FROM usage_events WHERE timestamp < ?`, cutoff)
	if errDelete != nil {
		return cleanupResult{}, fmt.Errorf("delete expired events: %w", errDelete)
	}
	deletedEventRows, _ := deletedEvents.RowsAffected()

	deletedAggregates, errDeleteAgg := tx.Exec(`DELETE FROM daily_usage_aggregates WHERE day < ?`, aggregateCutoffDay)
	if errDeleteAgg != nil {
		return cleanupResult{}, fmt.Errorf("delete expired aggregates: %w", errDeleteAgg)
	}
	deletedAggregateRows, _ := deletedAggregates.RowsAffected()

	deletedErrors, errDeleteErrors := tx.Exec(`DELETE FROM parser_errors WHERE occurred_at < ?`, cutoff)
	if errDeleteErrors != nil {
		return cleanupResult{}, fmt.Errorf("delete expired parser errors: %w", errDeleteErrors)
	}
	deletedErrorRows, _ := deletedErrors.RowsAffected()

	if errCommit := tx.Commit(); errCommit != nil {
		return cleanupResult{}, errCommit
	}

	result := cleanupResult{
		RanAt:                now.UTC().Format(time.RFC3339),
		DeletedEvents:        deletedEventRows,
		DeletedAggregates:    deletedAggregateRows,
		DeletedParserErrors:  deletedErrorRows,
		AggregatedDays:       aggregatedRows,
		RetentionDays:        retentionDays,
		AggregateRetention:   aggregateRetentionDays,
		DurationMilliseconds: time.Since(started).Milliseconds(),
	}
	raw, _ := json.Marshal(result)
	_ = s.setMetaValue("last_cleanup_result", string(raw))
	_ = s.setMetaValue("last_cleanup_at", result.RanAt)
	return result, nil
}

func (s *store) lastCleanup() (string, json.RawMessage) {
	at, _ := s.metaValue("last_cleanup_at")
	raw, _ := s.metaValue("last_cleanup_result")
	if raw == "" {
		return at, nil
	}
	return at, json.RawMessage(raw)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
