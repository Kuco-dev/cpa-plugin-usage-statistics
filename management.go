package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

const maxManagementBodyBytes = 1 << 20

func handleManagement(raw []byte) ([]byte, error) {
	var req managementRequest
	if errUnmarshal := json.Unmarshal(raw, &req); errUnmarshal != nil {
		return nil, errUnmarshal
	}

	path := strings.TrimRight(strings.TrimSpace(req.Path), "/")
	method := strings.ToUpper(strings.TrimSpace(req.Method))

	// Public browser-navigable shell only. Its client reuses a saved host login;
	// all statistics and mutations stay behind CPA's management middleware.
	if method == http.MethodGet && path == resourceBasePath+"/usage" {
		return okEnvelope(htmlResponse(http.StatusOK, usagePageHTML()))
	}

	svc := currentService()

	switch {
	case method == http.MethodGet && path == managementBase+"/capabilities":
		return okEnvelope(handleCapabilities(svc))
	case method == http.MethodGet && path == managementBase+"/health":
		return okEnvelope(handleHealth(svc))
	}

	if svc == nil {
		return okEnvelope(jsonResponse(http.StatusServiceUnavailable, map[string]any{"error": "usage statistics plugin is disabled"}))
	}
	if !svc.healthy() {
		return okEnvelope(jsonResponse(http.StatusServiceUnavailable, map[string]any{"error": "usage statistics service failed to start: " + svc.startupError}))
	}
	if len(req.Body) > maxManagementBodyBytes {
		return okEnvelope(jsonResponse(http.StatusRequestEntityTooLarge, map[string]any{"error": "request body is too large"}))
	}

	switch {
	case method == http.MethodGet && path == managementBase+"/summary":
		return okEnvelope(handleSummary(svc, req.ManagementRequest))
	case method == http.MethodGet && path == managementBase+"/timeseries":
		return okEnvelope(handleTimeseries(svc, req.ManagementRequest))
	case method == http.MethodGet && path == managementBase+"/models":
		return okEnvelope(handleModels(svc, req.ManagementRequest))
	case method == http.MethodGet && path == managementBase+"/events":
		return okEnvelope(handleEvents(svc, req.ManagementRequest))
	case method == http.MethodGet && path == managementBase+"/pricing":
		return okEnvelope(handleGetPricing(svc))
	case method == http.MethodPut && path == managementBase+"/pricing":
		return okEnvelope(handlePutPricing(svc, req.ManagementRequest))
	case method == http.MethodGet && path == managementBase+"/exchange-rate":
		return okEnvelope(handleGetExchangeRate(svc))
	case method == http.MethodPut && path == managementBase+"/exchange-rate":
		return okEnvelope(handlePutExchangeRate(svc, req.ManagementRequest))
	case method == http.MethodPost && path == managementBase+"/cleanup":
		return okEnvelope(handleCleanup(svc))
	default:
		return okEnvelope(jsonResponse(http.StatusNotFound, map[string]any{"error": "plugin route not found"}))
	}
}

// ---- capabilities / health ----

func handleCapabilities(svc *usageService) pluginapi.ManagementResponse {
	enabled := svc != nil
	logPath := defaultLogPath
	dbPath := defaultDatabasePath
	retention := defaultRetentionDays
	if svc != nil {
		logPath = svc.cfg.LogPath
		dbPath = svc.cfg.DatabasePath
		retention = svc.cfg.RetentionDays
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"schemaVersion": usageFeatureSchemaVersion,
		"supported":     true,
		"enabled":       enabled,
		"source": map[string]any{
			"type": "jsonl-access-log",
			"path": logPath,
		},
		"fields": map[string]bool{
			"timestamp":            true,
			"model":                true,
			"inputTokens":          true,
			"outputTokens":         true,
			"totalTokens":          true,
			"provider":             false,
			"reasoningTokens":      false,
			"cacheTokens":          false,
			"latency":              false,
			"ttft":                 false,
			"statusCode":           false,
			"credentialIdentifier": false,
		},
		"storage": map[string]any{
			"type":          "sqlite",
			"path":          dbPath,
			"retentionDays": retention,
		},
		"currencies": []string{"USD", "KRW"},
	})
}

func handleHealth(svc *usageService) pluginapi.ManagementResponse {
	if svc == nil {
		return jsonResponse(http.StatusOK, map[string]any{"enabled": false, "healthy": false, "reason": "plugin disabled in configuration"})
	}
	if !svc.healthy() {
		return jsonResponse(http.StatusOK, map[string]any{"enabled": true, "healthy": false, "reason": svc.startupError})
	}
	state, errState := svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
	if errState != nil {
		return jsonResponse(http.StatusOK, map[string]any{"enabled": true, "healthy": false, "reason": errState.Error()})
	}
	lastCleanupAt, lastCleanupResult := svc.db.lastCleanup()
	var parserErrors int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM parser_errors`).Scan(&parserErrors)
	var mismatches int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events WHERE total_tokens_mismatch = 1`).Scan(&mismatches)
	return jsonResponse(http.StatusOK, map[string]any{
		"enabled": true,
		"healthy": state.LastError == "",
		"collector": map[string]any{
			"sourcePath":         svc.cfg.LogPath,
			"lastOffset":         state.LastOffset,
			"lastSize":           state.LastSize,
			"lastSuccessAt":      state.LastSuccessAt,
			"lastEventTimestamp": state.LastEventTimestamp,
			"lastError":          state.LastError,
			"hasPartialLine":     state.PartialLine != "",
		},
		"parserErrorCount":         parserErrors,
		"totalTokensMismatchCount": mismatches,
		"lastCleanupAt":            lastCleanupAt,
		"lastCleanupResult":        lastCleanupResult,
	})
}

// ---- range parsing ----

type timeRange struct {
	From string
	To   string
}

func parseRange(req pluginapi.ManagementRequest) timeRange {
	tr := timeRange{}
	if from := strings.TrimSpace(req.Query.Get("from")); from != "" {
		if parsed, errParse := parseTimestamp(from); errParse == nil {
			tr.From = parsed.UTC().Format(time.RFC3339)
		}
	}
	if to := strings.TrimSpace(req.Query.Get("to")); to != "" {
		if parsed, errParse := parseTimestamp(to); errParse == nil {
			tr.To = parsed.UTC().Format(time.RFC3339)
		}
	}
	return tr
}

func (tr timeRange) whereClause() (string, []any) {
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 2)
	if tr.From != "" {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, tr.From)
	}
	if tr.To != "" {
		clauses = append(clauses, "timestamp <= ?")
		args = append(args, tr.To)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// ---- summary ----

func handleSummary(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	tr := parseRange(req)
	where, args := tr.whereClause()

	row := svc.db.db.QueryRow(`SELECT COUNT(*),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(COALESCE(reported_total_tokens, calculated_total_tokens)), 0),
		COALESCE(SUM(estimated_cost_usd), 0),
		COALESCE(SUM(CASE WHEN estimated_cost_usd IS NULL THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(total_tokens_mismatch), 0)
		FROM usage_events`+where, args...)

	var events, inputTokens, outputTokens, totalTokens, unpriced, mismatches int64
	var costUSD float64
	if errScan := row.Scan(&events, &inputTokens, &outputTokens, &totalTokens, &costUSD, &unpriced, &mismatches); errScan != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errScan.Error()})
	}

	state, _ := svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
	rate, _ := svc.db.exchangeRate()

	return jsonResponse(http.StatusOK, map[string]any{
		"events":             events,
		"inputTokens":        inputTokens,
		"outputTokens":       outputTokens,
		"totalTokens":        totalTokens,
		"estimatedCostUsd":   costUSD,
		"unpricedEvents":     unpriced,
		"mismatchEvents":     mismatches,
		"lastCollectedAt":    state.LastSuccessAt,
		"lastEventTimestamp": state.LastEventTimestamp,
		"exchangeRate":       rate,
		"retentionDays":      svc.cfg.RetentionDays,
	})
}

// ---- timeseries ----

func handleTimeseries(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	tr := parseRange(req)
	where, args := tr.whereClause()

	bucket := strings.TrimSpace(req.Query.Get("bucket"))
	var bucketExpr string
	switch bucket {
	case "day":
		bucketExpr = "substr(timestamp, 1, 10)"
	default:
		bucket = "hour"
		bucketExpr = "substr(timestamp, 1, 13)"
	}

	if strings.TrimSpace(req.Query.Get("groupBy")) == "model" {
		return handleTimeseriesByModel(svc, bucket, bucketExpr, where, args)
	}

	rows, errQuery := svc.db.db.Query(`SELECT `+bucketExpr+` AS bucket,
		COUNT(*),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(COALESCE(reported_total_tokens, calculated_total_tokens)), 0),
		COALESCE(SUM(estimated_cost_usd), 0)
		FROM usage_events`+where+`
		GROUP BY bucket ORDER BY bucket ASC LIMIT 5000`, args...)
	if errQuery != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errQuery.Error()})
	}
	defer func() { _ = rows.Close() }()

	type point struct {
		Bucket           string  `json:"bucket"`
		Events           int64   `json:"events"`
		InputTokens      int64   `json:"inputTokens"`
		OutputTokens     int64   `json:"outputTokens"`
		TotalTokens      int64   `json:"totalTokens"`
		EstimatedCostUsd float64 `json:"estimatedCostUsd"`
	}
	points := make([]point, 0, 256)
	for rows.Next() {
		var p point
		if errScan := rows.Scan(&p.Bucket, &p.Events, &p.InputTokens, &p.OutputTokens, &p.TotalTokens, &p.EstimatedCostUsd); errScan != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errScan.Error()})
		}
		points = append(points, p)
	}
	return jsonResponse(http.StatusOK, map[string]any{"bucket": bucket, "points": points})
}

// handleTimeseriesByModel returns per-model time series for multi-line charts.
func handleTimeseriesByModel(svc *usageService, bucket, bucketExpr, where string, args []any) pluginapi.ManagementResponse {
	rows, errQuery := svc.db.db.Query(`SELECT `+bucketExpr+` AS bucket, model,
		COALESCE(SUM(COALESCE(reported_total_tokens, calculated_total_tokens)), 0),
		COALESCE(SUM(estimated_cost_usd), 0)
		FROM usage_events`+where+`
		GROUP BY bucket, model ORDER BY bucket ASC LIMIT 20000`, args...)
	if errQuery != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errQuery.Error()})
	}
	defer func() { _ = rows.Close() }()

	type modelPoint struct {
		Bucket           string  `json:"bucket"`
		Model            string  `json:"model"`
		TotalTokens      int64   `json:"totalTokens"`
		EstimatedCostUsd float64 `json:"estimatedCostUsd"`
	}
	points := make([]modelPoint, 0, 512)
	for rows.Next() {
		var p modelPoint
		if errScan := rows.Scan(&p.Bucket, &p.Model, &p.TotalTokens, &p.EstimatedCostUsd); errScan != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errScan.Error()})
		}
		points = append(points, p)
	}
	return jsonResponse(http.StatusOK, map[string]any{"bucket": bucket, "groupBy": "model", "points": points})
}

// ---- models ----

func handleModels(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	tr := parseRange(req)
	where, args := tr.whereClause()

	// Load pricing rules before opening the rows cursor: the store runs with
	// a single SQLite connection, so a nested query while rows are open
	// would deadlock.
	pricingRules, _ := svc.db.activePricingRules()

	rows, errQuery := svc.db.db.Query(`SELECT model,
		COUNT(*),
		COALESCE(SUM(input_tokens), 0),
		COALESCE(SUM(output_tokens), 0),
		COALESCE(SUM(reported_total_tokens), 0),
		COALESCE(SUM(calculated_total_tokens), 0),
		COALESCE(SUM(estimated_cost_usd), 0),
		COALESCE(SUM(CASE WHEN estimated_cost_usd IS NULL THEN 1 ELSE 0 END), 0),
		MAX(timestamp)
		FROM usage_events`+where+`
		GROUP BY model ORDER BY SUM(COALESCE(reported_total_tokens, calculated_total_tokens)) DESC LIMIT 1000`, args...)
	if errQuery != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errQuery.Error()})
	}
	defer func() { _ = rows.Close() }()

	type modelRow struct {
		Model            string  `json:"model"`
		Events           int64   `json:"events"`
		InputTokens      int64   `json:"inputTokens"`
		OutputTokens     int64   `json:"outputTokens"`
		ReportedTokens   int64   `json:"reportedTotalTokens"`
		CalculatedTokens int64   `json:"calculatedTotalTokens"`
		EstimatedCostUsd float64 `json:"estimatedCostUsd"`
		UnpricedEvents   int64   `json:"unpricedEvents"`
		HasPricing       bool    `json:"hasPricing"`
		LastUsedAt       string  `json:"lastUsedAt"`
	}
	models := make([]modelRow, 0, 32)
	for rows.Next() {
		var m modelRow
		var lastUsed sql.NullString
		if errScan := rows.Scan(&m.Model, &m.Events, &m.InputTokens, &m.OutputTokens, &m.ReportedTokens, &m.CalculatedTokens, &m.EstimatedCostUsd, &m.UnpricedEvents, &lastUsed); errScan != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errScan.Error()})
		}
		m.LastUsedAt = lastUsed.String
		_, m.HasPricing = pricingRules[m.Model]
		models = append(models, m)
	}
	return jsonResponse(http.StatusOK, map[string]any{"models": models})
}

// ---- events ----

func handleEvents(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	tr := parseRange(req)
	where, args := tr.whereClause()

	if model := strings.TrimSpace(req.Query.Get("model")); model != "" {
		if where == "" {
			where = " WHERE model = ?"
		} else {
			where += " AND model = ?"
		}
		args = append(args, model)
	}

	limit := 100
	if rawLimit := strings.TrimSpace(req.Query.Get("limit")); rawLimit != "" {
		if parsed, errParse := strconv.Atoi(rawLimit); errParse == nil && parsed > 0 && parsed <= 1000 {
			limit = parsed
		}
	}
	offset := 0
	if rawOffset := strings.TrimSpace(req.Query.Get("offset")); rawOffset != "" {
		if parsed, errParse := strconv.Atoi(rawOffset); errParse == nil && parsed >= 0 {
			offset = parsed
		}
	}

	query := fmt.Sprintf(`SELECT id, timestamp, model, input_tokens, output_tokens,
		reported_total_tokens, calculated_total_tokens, total_tokens_mismatch,
		estimated_cost_usd, pricing_rule_id, pricing_rule_version, parse_warnings, collected_at
		FROM usage_events%s ORDER BY timestamp DESC, id DESC LIMIT %d OFFSET %d`, where, limit, offset)
	rows, errQuery := svc.db.db.Query(query, args...)
	if errQuery != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errQuery.Error()})
	}
	defer func() { _ = rows.Close() }()

	type eventRow struct {
		ID                    int64    `json:"id"`
		Timestamp             string   `json:"timestamp"`
		Model                 string   `json:"model"`
		InputTokens           int64    `json:"inputTokens"`
		OutputTokens          int64    `json:"outputTokens"`
		ReportedTotalTokens   *int64   `json:"reportedTotalTokens"`
		CalculatedTotalTokens int64    `json:"calculatedTotalTokens"`
		TotalTokensMismatch   bool     `json:"totalTokensMismatch"`
		EstimatedCostUsd      *float64 `json:"estimatedCostUsd"`
		PricingRuleID         *string  `json:"pricingRuleId"`
		PricingRuleVersion    *int64   `json:"pricingRuleVersion"`
		ParseWarnings         []string `json:"parseWarnings,omitempty"`
		CollectedAt           string   `json:"collectedAt"`
	}
	events := make([]eventRow, 0, limit)
	for rows.Next() {
		var e eventRow
		var reported sql.NullInt64
		var mismatch int
		var cost sql.NullFloat64
		var ruleID sql.NullString
		var ruleVersion sql.NullInt64
		var warnings sql.NullString
		if errScan := rows.Scan(&e.ID, &e.Timestamp, &e.Model, &e.InputTokens, &e.OutputTokens,
			&reported, &e.CalculatedTotalTokens, &mismatch, &cost, &ruleID, &ruleVersion, &warnings, &e.CollectedAt); errScan != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errScan.Error()})
		}
		if reported.Valid {
			e.ReportedTotalTokens = &reported.Int64
		}
		e.TotalTokensMismatch = mismatch != 0
		if cost.Valid {
			e.EstimatedCostUsd = &cost.Float64
		}
		if ruleID.Valid {
			e.PricingRuleID = &ruleID.String
		}
		if ruleVersion.Valid {
			e.PricingRuleVersion = &ruleVersion.Int64
		}
		if warnings.Valid && warnings.String != "" {
			_ = json.Unmarshal([]byte(warnings.String), &e.ParseWarnings)
		}
		events = append(events, e)
	}
	return jsonResponse(http.StatusOK, map[string]any{"events": events, "limit": limit, "offset": offset})
}

// ---- pricing ----

func handleGetPricing(svc *usageService) pluginapi.ManagementResponse {
	rules, errRules := svc.db.activePricingRules()
	if errRules != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errRules.Error()})
	}
	out := make([]pricingRule, 0, len(rules))
	for _, rule := range rules {
		out = append(out, rule)
	}
	return jsonResponse(http.StatusOK, map[string]any{"rules": out})
}

type putPricingRequest struct {
	Model                 string   `json:"model"`
	InputPricePerMillion  *float64 `json:"inputPricePerMillion"`
	OutputPricePerMillion *float64 `json:"outputPricePerMillion"`
	Remove                bool     `json:"remove,omitempty"`
	Recalculate           bool     `json:"recalculate,omitempty"`
}

func handlePutPricing(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	var payload putPricingRequest
	if errUnmarshal := json.Unmarshal(req.Body, &payload); errUnmarshal != nil {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "invalid JSON request body"})
	}
	model := strings.TrimSpace(payload.Model)
	if model == "" {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "model is required"})
	}
	if payload.Remove {
		if errDeactivate := svc.db.deactivatePricingRule(model); errDeactivate != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errDeactivate.Error()})
		}
		return jsonResponse(http.StatusOK, map[string]any{"status": "removed", "model": model})
	}
	if payload.InputPricePerMillion == nil || payload.OutputPricePerMillion == nil {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "inputPricePerMillion and outputPricePerMillion are required"})
	}
	if *payload.InputPricePerMillion < 0 || *payload.OutputPricePerMillion < 0 {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "prices must be non-negative"})
	}
	rule, errUpsert := svc.db.upsertPricingRule(model, *payload.InputPricePerMillion, *payload.OutputPricePerMillion)
	if errUpsert != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errUpsert.Error()})
	}

	recalculated := int64(0)
	if payload.Recalculate {
		// Explicit opt-in: recompute cost for this model's historical events.
		result, errRecalc := svc.recalculateModelCosts(model, rule)
		if errRecalc != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errRecalc.Error()})
		}
		recalculated = result
	} else {
		// Price new/unpriced events only: fill cost where missing.
		result, errFill := svc.fillUnpricedCosts(model, rule)
		if errFill != nil {
			return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errFill.Error()})
		}
		recalculated = result
	}
	return jsonResponse(http.StatusOK, map[string]any{"status": "saved", "rule": rule, "updatedEvents": recalculated})
}

// fillUnpricedCosts prices events of the model that have no recorded cost.
// Historical events with an existing cost are left untouched.
func (svc *usageService) fillUnpricedCosts(model string, rule pricingRule) (int64, error) {
	return svc.updateModelCosts(model, rule, "AND estimated_cost_usd IS NULL")
}

// recalculateModelCosts rewrites cost for all events of the model. This only
// runs when the administrator explicitly requests recalculation.
func (svc *usageService) recalculateModelCosts(model string, rule pricingRule) (int64, error) {
	return svc.updateModelCosts(model, rule, "")
}

func (svc *usageService) updateModelCosts(model string, rule pricingRule, extraWhere string) (int64, error) {
	// Per-token nano-USD prices; SQL divides the summed nano-USD by 1e9.
	result, errExec := svc.db.db.Exec(`UPDATE usage_events SET
		estimated_cost_usd = (input_tokens * ? + output_tokens * ?) / 1000000000.0,
		pricing_rule_id = ?,
		pricing_rule_version = ?
		WHERE model = ? `+extraWhere,
		int64(rule.InputPricePerMillion*nanoPerUSD/1_000_000),
		int64(rule.OutputPricePerMillion*nanoPerUSD/1_000_000),
		fmt.Sprintf("%d", rule.ID), rule.Version, model)
	if errExec != nil {
		return 0, errExec
	}
	rows, _ := result.RowsAffected()
	return rows, nil
}

// ---- exchange rate ----

func handleGetExchangeRate(svc *usageService) pluginapi.ManagementResponse {
	settings, errGet := svc.db.exchangeRate()
	if errGet != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errGet.Error()})
	}
	return jsonResponse(http.StatusOK, settings)
}

type putExchangeRateRequest struct {
	Rate        *float64 `json:"rate"`
	SourceName  string   `json:"sourceName,omitempty"`
	EffectiveAt string   `json:"effectiveAt,omitempty"`
}

func handlePutExchangeRate(svc *usageService, req pluginapi.ManagementRequest) pluginapi.ManagementResponse {
	var payload putExchangeRateRequest
	if errUnmarshal := json.Unmarshal(req.Body, &payload); errUnmarshal != nil {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "invalid JSON request body"})
	}
	if payload.Rate == nil || *payload.Rate <= 0 {
		return jsonResponse(http.StatusBadRequest, map[string]any{"error": "rate must be a positive number"})
	}
	settings, errSave := svc.db.saveExchangeRate(*payload.Rate, strings.TrimSpace(payload.SourceName), strings.TrimSpace(payload.EffectiveAt))
	if errSave != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errSave.Error()})
	}
	return jsonResponse(http.StatusOK, settings)
}

// ---- cleanup ----

func handleCleanup(svc *usageService) pluginapi.ManagementResponse {
	result, errCleanup := svc.db.runCleanup(svc.cfg.RetentionDays, svc.cfg.aggregateRetentionDays(), time.Now())
	if errCleanup != nil {
		return jsonResponse(http.StatusInternalServerError, map[string]any{"error": errCleanup.Error()})
	}
	return jsonResponse(http.StatusOK, result)
}
