package main

// These are characterization tests of the existing plugin RPC contract, not
// tests of the host's authentication middleware or native C ABI loader. Routes
// in management.register.routes belong to the authenticated management group;
// resources are public. Do not use t.Parallel: handlers share the service global.

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

const compatManagementBase = "/v0/management/usage-statistics"
const compatResourceBase = "/v0/resource/plugins/usage-statistics"

func compatMarshal(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	return raw
}

func compatDecode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		t.Fatal("unexpected JSON null; assert nullable fields explicitly")
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return value
}

func compatObject(t *testing.T, raw []byte) map[string]json.RawMessage {
	t.Helper()
	obj := compatDecode[map[string]json.RawMessage](t, raw)
	if obj == nil {
		t.Fatalf("want JSON object, got %s", raw)
	}
	return obj
}

func compatKeys(t *testing.T, obj map[string]json.RawMessage, want ...string) {
	t.Helper()
	got := make([]string, 0, len(obj))
	for key := range obj {
		got = append(got, key)
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("JSON keys = %v, want %v", got, want)
	}
}

func compatRPC(t *testing.T, method string, request []byte) json.RawMessage {
	t.Helper()
	raw, err := handleMethod(method, request)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	env := compatObject(t, raw)
	compatKeys(t, env, "ok", "result")
	if !compatDecode[bool](t, env["ok"]) {
		t.Fatalf("%s envelope is not OK: %s", method, raw)
	}
	// A result is a JSON object, not a base64-encoded RPC envelope.
	compatObject(t, env["result"])
	return env["result"]
}

func compatManagement(t *testing.T, method, path string, body []byte, query url.Values, status int, contentType string) pluginapi.ManagementResponse {
	t.Helper()
	request := pluginapi.ManagementRequest{Method: method, Path: path, Body: body, Query: query}
	raw := compatRPC(t, "management.handle", compatMarshal(t, request))
	wire := compatObject(t, raw)
	compatKeys(t, wire, "StatusCode", "Headers", "Body")
	// SDK v7's []byte Body is base64 on the RPC wire; only the decoded Body
	// contains the HTTP JSON/HTML. Pin this distinction explicitly.
	encoded := compatDecode[string](t, wire["Body"])
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("RPC Body is not base64: %v", err)
	}
	resp := compatDecode[pluginapi.ManagementResponse](t, raw)
	if !bytes.Equal(decoded, resp.Body) {
		t.Fatal("RPC Body differs from decoded management body")
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s status = %d, want %d; body=%s", method, path, resp.StatusCode, status, resp.Body)
	}
	if got := resp.Headers.Get("Content-Type"); got != contentType {
		t.Fatalf("%s Content-Type = %q, want %q", path, got, contentType)
	}
	return resp
}

func compatJSON(t *testing.T, method, suffix string, body []byte, query url.Values, status int) map[string]json.RawMessage {
	t.Helper()
	resp := compatManagement(t, method, compatManagementBase+suffix, body, query, status, "application/json; charset=utf-8")
	return compatObject(t, resp.Body)
}

func TestCompatibilityManagementRegistration(t *testing.T) {
	raw := compatRPC(t, "management.register", nil)
	compatKeys(t, compatObject(t, raw), "routes", "resources")
	reg := compatDecode[managementRegistrationResponse](t, raw)
	want := map[string]bool{
		"GET /usage-statistics/capabilities":  true,
		"GET /usage-statistics/summary":       true,
		"GET /usage-statistics/timeseries":    true,
		"GET /usage-statistics/models":        true,
		"GET /usage-statistics/events":        true,
		"GET /usage-statistics/health":        true,
		"GET /usage-statistics/pricing":       true,
		"PUT /usage-statistics/pricing":       true,
		"GET /usage-statistics/exchange-rate": true,
		"PUT /usage-statistics/exchange-rate": true,
		"POST /usage-statistics/cleanup":      true,
	}
	if len(reg.Routes) != 11 {
		t.Fatalf("management routes = %d, want 11", len(reg.Routes))
	}
	seen := make(map[string]bool)
	for _, route := range reg.Routes {
		key := route.Method + " " + route.Path
		if !want[key] || seen[key] {
			t.Fatalf("unexpected/duplicate management route %q", key)
		}
		seen[key] = true
		// Legacy Menu on a management GET makes it a public resource in the
		// SDK contract. No statistics endpoint may opt into that behavior.
		if route.Menu != "" || route.Description != "" || route.Handler != nil {
			t.Fatalf("management route unexpectedly exposes a resource/handler: %+v", route)
		}
	}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("management route set = %v, want %v", seen, want)
	}
	if len(reg.Resources) != 1 {
		t.Fatalf("public resources = %d, want 1", len(reg.Resources))
	}
	resource := reg.Resources[0]
	if resource.Path != "/usage" || resource.Menu != "Usage & Cost" || resource.Description == "" || resource.Handler != nil {
		t.Fatalf("public resource = %+v", resource)
	}
	if managementBase != compatManagementBase || resourceBasePath != compatResourceBase {
		t.Fatalf("v0 route prefixes changed: %q / %q", managementBase, resourceBasePath)
	}
}

func TestCompatibilityResponseEnvelopes(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	t.Run("unknown_rpc_method", func(t *testing.T) {
		raw, err := handleMethod("compatibility.unknown", nil)
		if err != nil {
			t.Fatal(err)
		}
		env := compatObject(t, raw)
		compatKeys(t, env, "ok", "error")
		if compatDecode[bool](t, env["ok"]) {
			t.Fatalf("unknown method succeeded: %s", raw)
		}
		problem := compatObject(t, env["error"])
		compatKeys(t, problem, "code", "message")
		if compatDecode[string](t, problem["code"]) != "unknown_method" || compatDecode[string](t, problem["message"]) != "unknown method: compatibility.unknown" {
			t.Fatalf("unexpected RPC error: %s", env["error"])
		}
	})
	for _, method := range []string{"management.handle", "plugin.register", "plugin.reconfigure"} {
		t.Run("malformed_"+method, func(t *testing.T) {
			raw, err := handleMethod(method, []byte(`{"broken":`))
			if err == nil || len(raw) != 0 {
				t.Fatalf("malformed %s returned raw=%s err=%v", method, raw, err)
			}
			if currentService() != svc {
				t.Fatal("malformed RPC replaced the running service")
			}
		})
	}
	for _, tc := range []struct {
		name, method, suffix string
		body                 []byte
		status               int
		message              string
	}{
		{"unknown_route", "GET", "/not-registered", nil, 404, "plugin route not found"},
		{"wrong_method", "POST", "/summary", nil, 404, "plugin route not found"},
		{"invalid_json", "PUT", "/pricing", []byte(`{`), 400, "invalid JSON request body"},
		{"oversized_body", "PUT", "/pricing", bytes.Repeat([]byte("x"), (1<<20)+1), 413, "request body is too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// HTTP errors remain successful RPC envelopes, with HTTP error JSON
			// inside the decoded Body rather than an RPC-level error field.
			body := compatJSON(t, tc.method, tc.suffix, tc.body, nil, tc.status)
			compatKeys(t, body, "error")
			if compatDecode[string](t, body["error"]) != tc.message {
				t.Fatalf("HTTP error = %s, want %q", body["error"], tc.message)
			}
		})
	}
}

type compatEvent struct {
	timestamp string
	model     string
	input     int64
	output    int64
	reported  int64 // -1 means the JSONL total_tokens field is omitted.
	costNano  int64 // -1 means no pricing rule is configured.
}

// Fixed timestamps straddle every inclusive range boundary and include two
// models in the same hour, a repeated model, missing totals and mismatches.
// Costs are independent fixture expectations, never computeCostUSD results.
func compatEvents() []compatEvent {
	return []compatEvent{
		{"2026-06-01T00:00:00Z", "compat-a", 100, 10, 110, 240000},
		{"2026-06-23T11:59:59Z", "compat-b", 200, 20, 220, 720000},
		{"2026-06-23T12:00:00Z", "compat-a", 300, 30, 333, 720000},
		{"2026-07-01T01:00:00Z", "compat-b", 400, 40, -1, 1440000},
		{"2026-07-16T11:59:59Z", "compat-a", 500, 50, 550, 1200000},
		{"2026-07-16T12:00:00Z", "compat-b", 600, 60, 660, 2160000},
		{"2026-07-20T05:00:00Z", "compat-unpriced", 700, 70, 770, -1},
		{"2026-07-22T11:59:59Z", "compat-a", 800, 80, 880, 1920000},
		{"2026-07-22T12:00:00Z", "compat-b", 900, 90, 990, 3240000},
		{"2026-07-23T09:05:00Z", "compat-a", 1000, 100, 1100, 2400000},
		{"2026-07-23T09:35:00Z", "compat-b", 1100, 110, 1210, 3960000},
		{"2026-07-23T09:45:00Z", "compat-a", 1200, 120, 1320, 2880000},
		{"2026-07-23T10:00:00Z", "compat-unpriced", 1300, 130, -1, -1},
		{"2026-07-23T12:00:00Z", "compat-a", 1400, 140, 1550, 3360000},
		{"2026-07-23T12:00:01Z", "compat-b", 1500, 150, 1650, 5400000},
	}
}

func compatWriteEvents(t *testing.T, svc *usageService, events []compatEvent, now time.Time) {
	t.Helper()
	var log strings.Builder
	for _, event := range events {
		line := map[string]any{"timestamp": event.timestamp, "model": event.model, "prompt_tokens": event.input, "completion_tokens": event.output}
		if event.reported >= 0 {
			line["total_tokens"] = event.reported
		}
		log.Write(compatMarshal(t, line))
		log.WriteByte('\n')
	}
	writeLog(t, svc, log.String())
	if err := svc.collectOnce(now); err != nil {
		t.Fatalf("collect fixture: %v", err)
	}
}

func compatSeedRanges(t *testing.T) *usageService {
	t.Helper()
	svc := newTestService(t)
	setTestService(t, svc)
	for _, rule := range []struct {
		model   string
		in, out int
	}{{"compat-a", 2, 4}, {"compat-b", 3, 6}} {
		body := compatJSON(t, "PUT", "/pricing", compatMarshal(t, map[string]any{"model": rule.model, "inputPricePerMillion": rule.in, "outputPricePerMillion": rule.out}), nil, 200)
		compatEqual(t, body["updatedEvents"], int64(0))
	}
	// No collector goroutine/retention job is started for the fixed historical
	// range fixture, so it cannot expire as wall-clock time advances.
	compatWriteEvents(t, svc, compatEvents(), time.Date(2026, 7, 23, 13, 0, 0, 0, time.UTC))
	if got := countEvents(t, svc); got != int64(len(compatEvents())) {
		t.Fatalf("seed count = %d, want %d", got, len(compatEvents()))
	}
	return svc
}

func compatEqual[T comparable](t *testing.T, raw []byte, want T) {
	t.Helper()
	if got := compatDecode[T](t, raw); got != want {
		t.Fatalf("JSON value = %v, want %v", got, want)
	}
}

func compatCost(t *testing.T, raw []byte, nano int64) {
	t.Helper()
	got := compatDecode[float64](t, raw)
	want := float64(nano) / 1e9
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("estimatedCostUsd = %.12f, want %.12f", got, want)
	}
}

type compatTotals struct {
	events, input, output, total, costNano, unpriced, mismatches int64
}

func compatSum(events []compatEvent) compatTotals {
	var out compatTotals
	for _, event := range events {
		out.events++
		out.input += event.input
		out.output += event.output
		if event.reported >= 0 {
			out.total += event.reported
			if event.reported != event.input+event.output {
				out.mismatches++
			}
		} else {
			out.total += event.input + event.output
		}
		if event.costNano < 0 {
			out.unpriced++
		} else {
			out.costNano += event.costNano
		}
	}
	return out
}

func compatAssertTotals(t *testing.T, body map[string]json.RawMessage, want compatTotals) {
	t.Helper()
	for key, value := range map[string]int64{"events": want.events, "inputTokens": want.input, "outputTokens": want.output, "totalTokens": want.total} {
		if got := compatDecode[int64](t, body[key]); got != value {
			t.Fatalf("%s = %d, want %d", key, got, value)
		}
	}
	compatCost(t, body["estimatedCostUsd"], want.costNano)
}

func TestCompatibilityRangeSummaryTimeseriesAndModels(t *testing.T) {
	compatSeedRanges(t)
	events := compatEvents()
	for _, tc := range []struct {
		name, from string
		selected   []compatEvent
		want       compatTotals
	}{
		{"24h", "2026-07-22T12:00:00Z", events[8:14], compatTotals{6, 6900, 690, 7600, 15840000, 1, 1}},
		{"7d", "2026-07-16T12:00:00Z", events[5:14], compatTotals{9, 9000, 900, 9910, 19920000, 2, 1}},
		{"30d", "2026-06-23T12:00:00Z", events[2:14], compatTotals{12, 10200, 1020, 11233, 23280000, 2, 2}},
		{"all", "", events, compatTotals{15, 12000, 1200, 13213, 29640000, 2, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The backend accepts from/to, not a range=24h preset. These are
			// the exact queries a client constructs for the four UI ranges.
			query := make(url.Values)
			if tc.from != "" {
				query.Set("from", tc.from)
				query.Set("to", "2026-07-23T12:00:00Z")
			}
			t.Run("summary", func(t *testing.T) {
				body := compatJSON(t, "GET", "/summary", nil, query, 200)
				compatKeys(t, body, "events", "inputTokens", "outputTokens", "totalTokens", "estimatedCostUsd", "unpricedEvents", "mismatchEvents", "lastCollectedAt", "lastEventTimestamp", "exchangeRate", "retentionDays")
				compatAssertTotals(t, body, tc.want)
				compatEqual(t, body["unpricedEvents"], tc.want.unpriced)
				compatEqual(t, body["mismatchEvents"], tc.want.mismatches)
				compatEqual(t, body["lastCollectedAt"], "2026-07-23T13:00:00Z")
				compatEqual(t, body["lastEventTimestamp"], "2026-07-23T12:00:01Z")
				compatEqual(t, body["retentionDays"], 365)
				rate := compatObject(t, body["exchangeRate"])
				compatKeys(t, rate, "baseCurrency", "quoteCurrency", "rate", "source")
				if string(rate["rate"]) != "null" {
					t.Fatalf("unset exchange rate = %s, want null", rate["rate"])
				}
			})
			for _, bucket := range []string{"hour", "day"} {
				for _, groupBy := range []string{"", "model"} {
					t.Run("timeseries_"+bucket+"_"+groupBy, func(t *testing.T) {
						q := make(url.Values)
						for key, values := range query {
							q[key] = append([]string(nil), values...)
						}
						q.Set("bucket", bucket)
						q.Set("groupBy", groupBy)
						body := compatJSON(t, "GET", "/timeseries", nil, q, 200)
						if groupBy == "model" {
							compatKeys(t, body, "bucket", "groupBy", "points")
							compatEqual(t, body["groupBy"], "model")
						} else {
							compatKeys(t, body, "bucket", "points")
						}
						compatEqual(t, body["bucket"], bucket)
						width := 13
						if bucket == "day" {
							width = 10
						}
						groups := make(map[string][]compatEvent)
						for _, event := range tc.selected {
							key := event.timestamp[:width]
							if groupBy == "model" {
								key += "/" + event.model
							}
							groups[key] = append(groups[key], event)
						}
						points := compatDecode[[]map[string]json.RawMessage](t, body["points"])
						if points == nil || len(points) != len(groups) {
							t.Fatalf("points = %d, want %d non-null points", len(points), len(groups))
						}
						seen := make(map[string]bool)
						previousBucket := ""
						for _, point := range points {
							label := compatDecode[string](t, point["bucket"])
							if label < previousBucket {
								t.Fatal("timeseries not ordered by bucket ascending")
							}
							previousBucket = label
							key := label
							if groupBy == "model" {
								key += "/" + compatDecode[string](t, point["model"])
							}
							selected, exists := groups[key]
							if !exists || seen[key] {
								t.Fatalf("unexpected/duplicate point %q", key)
							}
							seen[key] = true
							want := compatSum(selected)
							if groupBy == "model" {
								compatKeys(t, point, "bucket", "model", "totalTokens", "estimatedCostUsd")
								compatEqual(t, point["totalTokens"], want.total)
								compatCost(t, point["estimatedCostUsd"], want.costNano)
							} else {
								compatKeys(t, point, "bucket", "events", "inputTokens", "outputTokens", "totalTokens", "estimatedCostUsd")
								compatAssertTotals(t, point, want)
							}
						}
					})
				}
			}
			t.Run("models", func(t *testing.T) {
				body := compatJSON(t, "GET", "/models", nil, query, 200)
				compatKeys(t, body, "models")
				groups := make(map[string][]compatEvent)
				for _, event := range tc.selected {
					groups[event.model] = append(groups[event.model], event)
				}
				rows := compatDecode[[]map[string]json.RawMessage](t, body["models"])
				if len(rows) != len(groups) {
					t.Fatalf("models = %d, want %d", len(rows), len(groups))
				}
				seen := make(map[string]bool)
				for _, row := range rows {
					compatKeys(t, row, "model", "events", "inputTokens", "outputTokens", "reportedTotalTokens", "calculatedTotalTokens", "estimatedCostUsd", "unpricedEvents", "hasPricing", "lastUsedAt")
					model := compatDecode[string](t, row["model"])
					selected, exists := groups[model]
					if !exists || seen[model] {
						t.Fatalf("unexpected/duplicate model %q", model)
					}
					seen[model] = true
					want := compatSum(selected)
					var reported int64
					for _, event := range selected {
						if event.reported >= 0 {
							reported += event.reported
						}
					}
					compatEqual(t, row["events"], want.events)
					compatEqual(t, row["inputTokens"], want.input)
					compatEqual(t, row["outputTokens"], want.output)
					compatEqual(t, row["reportedTotalTokens"], reported)
					compatEqual(t, row["calculatedTotalTokens"], want.input+want.output)
					compatCost(t, row["estimatedCostUsd"], want.costNano)
					compatEqual(t, row["unpricedEvents"], want.unpriced)
					compatEqual(t, row["hasPricing"], model != "compat-unpriced")
					compatEqual(t, row["lastUsedAt"], selected[len(selected)-1].timestamp)
				}
			})
		})
	}
}

func TestCompatibilityEmptyQueriesAndEventBodies(t *testing.T) {
	compatSeedRanges(t)
	t.Run("empty_range", func(t *testing.T) {
		query := url.Values{"from": {"2027-01-01T00:00:00Z"}, "to": {"2027-01-02T00:00:00Z"}}
		body := compatJSON(t, "GET", "/summary", nil, query, 200)
		compatAssertTotals(t, body, compatTotals{})
		compatEqual(t, body["unpricedEvents"], int64(0))
		compatEqual(t, body["mismatchEvents"], int64(0))
		for suffix, array := range map[string]string{"/models": "models", "/events": "events", "/timeseries": "points"} {
			body := compatJSON(t, "GET", suffix, nil, query, 200)
			if string(body[array]) != "[]" {
				t.Fatalf("%s empty array = %s, want []", suffix, body[array])
			}
		}
		query.Set("groupBy", "model")
		body = compatJSON(t, "GET", "/timeseries", nil, query, 200)
		if string(body["points"]) != "[]" {
			t.Fatalf("empty per-model points = %s", body["points"])
		}
	})
	t.Run("utc_normalization_and_default_bucket", func(t *testing.T) {
		query := url.Values{"from": {"2026-07-23T18:00:00+09:00"}, "to": {"2026-07-23T18:59:59+09:00"}, "bucket": {"not-a-bucket"}}
		body := compatJSON(t, "GET", "/timeseries", nil, query, 200)
		compatEqual(t, body["bucket"], "hour")
		points := compatDecode[[]map[string]json.RawMessage](t, body["points"])
		if len(points) != 1 {
			t.Fatalf("normalized hourly points = %d, want 1", len(points))
		}
		compatEqual(t, points[0]["bucket"], "2026-07-23T09")
		compatAssertTotals(t, points[0], compatSum(compatEvents()[9:12]))
	})
	t.Run("filtered_pagination_and_nullable_fields", func(t *testing.T) {
		query := url.Values{"model": {"compat-b"}, "limit": {"1"}, "offset": {"1"}, "from": {"2026-07-22T12:00:00Z"}, "to": {"2026-07-23T12:00:00Z"}}
		body := compatJSON(t, "GET", "/events", nil, query, 200)
		compatKeys(t, body, "events", "limit", "offset")
		compatEqual(t, body["limit"], 1)
		compatEqual(t, body["offset"], 1)
		rows := compatDecode[[]map[string]json.RawMessage](t, body["events"])
		if len(rows) != 1 {
			t.Fatalf("paginated events = %d, want 1", len(rows))
		}
		row := rows[0]
		compatKeys(t, row, "id", "timestamp", "model", "inputTokens", "outputTokens", "reportedTotalTokens", "calculatedTotalTokens", "totalTokensMismatch", "estimatedCostUsd", "pricingRuleId", "pricingRuleVersion", "collectedAt")
		compatEqual(t, row["model"], "compat-b")
		compatEqual(t, row["timestamp"], "2026-07-22T12:00:00Z")
		compatEqual(t, row["inputTokens"], int64(900))
		compatEqual(t, row["outputTokens"], int64(90))
		compatEqual(t, row["reportedTotalTokens"], int64(990))
		compatEqual(t, row["calculatedTotalTokens"], int64(990))
		compatEqual(t, row["totalTokensMismatch"], false)
		compatCost(t, row["estimatedCostUsd"], 3240000)
		if compatDecode[int64](t, row["id"]) <= 0 || compatDecode[string](t, row["pricingRuleId"]) == "" {
			t.Fatal("event/rule identifiers missing")
		}
		compatEqual(t, row["pricingRuleVersion"], int64(1))
		compatEqual(t, row["collectedAt"], "2026-07-23T13:00:00Z")

		body = compatJSON(t, "GET", "/events", nil, url.Values{"model": {"compat-unpriced"}, "limit": {"1"}}, 200)
		rows = compatDecode[[]map[string]json.RawMessage](t, body["events"])
		if len(rows) != 1 {
			t.Fatalf("unpriced events = %d, want 1", len(rows))
		}
		compatEqual(t, rows[0]["timestamp"], "2026-07-23T10:00:00Z")
		compatEqual(t, rows[0]["calculatedTotalTokens"], int64(1430))
		for _, key := range []string{"reportedTotalTokens", "estimatedCostUsd", "pricingRuleId", "pricingRuleVersion"} {
			if string(rows[0][key]) != "null" {
				t.Fatalf("unpriced %s = %s, want null", key, rows[0][key])
			}
		}
	})
}

func TestCompatibilityPricingWriteReadAndHistoricalCosts(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	compatWriteEvents(t, svc, []compatEvent{{"2026-07-23T01:00:00Z", "compat-priced", 1000, 500, 1500, -1}}, testNow)
	for _, tc := range []struct {
		input, output              float64
		recalculate                bool
		version, updated, costNano int64
	}{{2, 4, false, 1, 1, 4000000}, {4, 8, false, 2, 0, 4000000}, {6, 12, true, 3, 1, 12000000}} {
		body := compatJSON(t, "PUT", "/pricing", compatMarshal(t, map[string]any{"model": "compat-priced", "inputPricePerMillion": tc.input, "outputPricePerMillion": tc.output, "recalculate": tc.recalculate}), nil, 200)
		compatKeys(t, body, "status", "rule", "updatedEvents")
		compatEqual(t, body["status"], "saved")
		compatEqual(t, body["updatedEvents"], tc.updated)
		rule := compatObject(t, body["rule"])
		compatKeys(t, rule, "id", "model", "inputPricePerMillion", "outputPricePerMillion", "version", "effectiveAt", "updatedAt", "active")
		compatEqual(t, rule["model"], "compat-priced")
		compatEqual(t, rule["inputPricePerMillion"], tc.input)
		compatEqual(t, rule["outputPricePerMillion"], tc.output)
		compatEqual(t, rule["version"], tc.version)
		compatEqual(t, rule["active"], true)
		if compatDecode[int64](t, rule["id"]) <= 0 {
			t.Fatal("pricing ID missing")
		}
		for _, key := range []string{"effectiveAt", "updatedAt"} {
			compatTime(t, rule[key])
		}
		read := compatJSON(t, "GET", "/pricing", nil, nil, 200)
		compatKeys(t, read, "rules")
		rules := compatDecode[[]map[string]json.RawMessage](t, read["rules"])
		if len(rules) != 1 || !reflect.DeepEqual(rules[0], rule) {
			t.Fatalf("pricing readback differs from PUT: %s", read["rules"])
		}
		summary := compatJSON(t, "GET", "/summary", nil, nil, 200)
		compatCost(t, summary["estimatedCostUsd"], tc.costNano)
		compatEqual(t, summary["unpricedEvents"], int64(0))
	}
	body := compatJSON(t, "PUT", "/pricing", []byte(`{"model":"compat-priced","remove":true}`), nil, 200)
	compatKeys(t, body, "status", "model")
	compatEqual(t, body["status"], "removed")
	compatEqual(t, body["model"], "compat-priced")
	read := compatJSON(t, "GET", "/pricing", nil, nil, 200)
	if string(read["rules"]) != "[]" {
		t.Fatalf("removed pricing remains active: %s", read["rules"])
	}
	// Removing a rule never destroys already recorded historical costs.
	compatCost(t, compatJSON(t, "GET", "/summary", nil, nil, 200)["estimatedCostUsd"], 12000000)
}

func compatTime(t *testing.T, raw []byte) time.Time {
	t.Helper()
	value := compatDecode[string](t, raw)
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("invalid timestamp %q: %v", value, err)
	}
	return parsed
}

func TestCompatibilityExchangeRateWriteRead(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	unset := compatJSON(t, "GET", "/exchange-rate", nil, nil, 200)
	compatKeys(t, unset, "baseCurrency", "quoteCurrency", "rate", "source")
	if string(unset["rate"]) != "null" {
		t.Fatalf("unset rate = %s, want null", unset["rate"])
	}
	for _, rate := range []float64{1385.5, 1401.25} {
		body := compatJSON(t, "PUT", "/exchange-rate", compatMarshal(t, map[string]any{"rate": rate, "sourceName": "  compatibility fixture  ", "effectiveAt": "2026-07-23T00:00:00Z"}), nil, 200)
		compatKeys(t, body, "baseCurrency", "quoteCurrency", "rate", "source", "sourceName", "effectiveAt", "updatedAt")
		compatEqual(t, body["baseCurrency"], "USD")
		compatEqual(t, body["quoteCurrency"], "KRW")
		compatEqual(t, body["rate"], rate)
		compatEqual(t, body["source"], "manual")
		compatEqual(t, body["sourceName"], "compatibility fixture")
		compatEqual(t, body["effectiveAt"], "2026-07-23T00:00:00Z")
		compatTime(t, body["updatedAt"])
		read := compatJSON(t, "GET", "/exchange-rate", nil, nil, 200)
		if !reflect.DeepEqual(read, body) {
			t.Fatalf("exchange rate readback differs: %v / %v", read, body)
		}
		summary := compatJSON(t, "GET", "/summary", nil, nil, 200)
		if !reflect.DeepEqual(compatObject(t, summary["exchangeRate"]), body) {
			t.Fatal("summary exchange rate differs from settings")
		}
	}
	for _, invalid := range []string{`{`, `{}`, `{"rate":null}`, `{"rate":0}`, `{"rate":-1}`, `{"rate":"bad"}`} {
		body := compatJSON(t, "PUT", "/exchange-rate", []byte(invalid), nil, 400)
		compatKeys(t, body, "error")
		compatEqual(t, compatJSON(t, "GET", "/exchange-rate", nil, nil, 200)["rate"], 1401.25)
	}
}

func TestCompatibilityHealthAndCapabilities(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	line := `{"timestamp":"2026-07-23T01:00:00Z","model":"compat-health","prompt_tokens":10,"completion_tokens":5,"total_tokens":20}` + "\n"
	log := "not-json\n" + line + `{"timestamp":`
	writeLog(t, svc, log)
	if err := svc.collectOnce(testNow); err != nil {
		t.Fatal(err)
	}
	body := compatJSON(t, "GET", "/capabilities", nil, nil, 200)
	compatKeys(t, body, "schemaVersion", "supported", "enabled", "source", "fields", "storage", "currencies")
	compatEqual(t, body["schemaVersion"], 1)
	compatEqual(t, body["supported"], true)
	compatEqual(t, body["enabled"], true)
	wantFields := map[string]bool{"timestamp": true, "model": true, "inputTokens": true, "outputTokens": true, "totalTokens": true, "provider": false, "reasoningTokens": false, "cacheTokens": false, "latency": false, "ttft": false, "statusCode": false, "credentialIdentifier": false}
	if got := compatDecode[map[string]bool](t, body["fields"]); !reflect.DeepEqual(got, wantFields) {
		t.Fatalf("capability fields = %v, want %v", got, wantFields)
	}
	if got := compatDecode[[]string](t, body["currencies"]); !reflect.DeepEqual(got, []string{"USD", "KRW"}) {
		t.Fatalf("currencies = %v", got)
	}
	source := compatObject(t, body["source"])
	compatKeys(t, source, "type", "path")
	compatEqual(t, source["type"], "jsonl-access-log")
	compatEqual(t, source["path"], svc.cfg.LogPath)
	storage := compatObject(t, body["storage"])
	compatKeys(t, storage, "type", "path", "retentionDays")
	compatEqual(t, storage["type"], "sqlite")
	compatEqual(t, storage["path"], svc.cfg.DatabasePath)
	compatEqual(t, storage["retentionDays"], svc.cfg.RetentionDays)

	body = compatJSON(t, "GET", "/health", nil, nil, 200)
	compatKeys(t, body, "enabled", "healthy", "collector", "parserErrorCount", "totalTokensMismatchCount", "lastCleanupAt", "lastCleanupResult")
	compatEqual(t, body["enabled"], true)
	compatEqual(t, body["healthy"], true)
	compatEqual(t, body["parserErrorCount"], int64(1))
	compatEqual(t, body["totalTokensMismatchCount"], int64(1))
	compatEqual(t, body["lastCleanupAt"], "")
	if string(body["lastCleanupResult"]) != "null" {
		t.Fatalf("initial cleanup result = %s", body["lastCleanupResult"])
	}
	collector := compatObject(t, body["collector"])
	compatKeys(t, collector, "sourcePath", "lastOffset", "lastSize", "lastSuccessAt", "lastEventTimestamp", "lastError", "hasPartialLine")
	compatEqual(t, collector["sourcePath"], svc.cfg.LogPath)
	compatEqual(t, collector["lastOffset"], int64(len(log)))
	compatEqual(t, collector["lastSize"], int64(len(log)))
	compatEqual(t, collector["lastSuccessAt"], testNow.UTC().Format(time.RFC3339))
	compatEqual(t, collector["lastEventTimestamp"], "2026-07-23T01:00:00Z")
	compatEqual(t, collector["lastError"], "")
	compatEqual(t, collector["hasPartialLine"], true)
	state, err := svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
	if err != nil {
		t.Fatal(err)
	}
	state.LastError = "compatibility collector error"
	if err := svc.db.saveCollectorState(state); err != nil {
		t.Fatal(err)
	}
	body = compatJSON(t, "GET", "/health", nil, nil, 200)
	compatEqual(t, body["healthy"], false)
	compatEqual(t, compatObject(t, body["collector"])["lastError"], state.LastError)

	t.Run("disabled", func(t *testing.T) {
		setTestService(t, nil)
		body := compatJSON(t, "GET", "/health", nil, nil, 200)
		compatKeys(t, body, "enabled", "healthy", "reason")
		compatEqual(t, body["enabled"], false)
		compatEqual(t, body["healthy"], false)
		compatEqual(t, body["reason"], "plugin disabled in configuration")
		compatEqual(t, compatJSON(t, "GET", "/capabilities", nil, nil, 200)["enabled"], false)
		compatKeys(t, compatJSON(t, "GET", "/summary", nil, nil, 503), "error")
		// Public shell is still routable without a service, but carries no DB.
		compatManagement(t, "GET", compatResourceBase+"/usage", nil, nil, 200, "text/html; charset=utf-8")
	})
}

func TestCompatibilityCleanupOnlyIsolatedFixtures(t *testing.T) {
	svc := newTestService(t)
	svc.cfg.RetentionDays = 7
	svc.cfg.AggregateRetentionDays = 30
	setTestService(t, svc)
	now := time.Now().UTC().Truncate(time.Second)
	old := now.AddDate(0, 0, -40).Format(time.RFC3339)
	archived := now.AddDate(0, 0, -14).Format(time.RFC3339)
	fresh := now.AddDate(0, 0, -1).Format(time.RFC3339)
	compatJSON(t, "PUT", "/pricing", []byte(`{"model":"compat-cleanup","inputPricePerMillion":2,"outputPricePerMillion":4}`), nil, 200)
	compatWriteEvents(t, svc, []compatEvent{{old, "compat-cleanup", 10, 5, 15, 40000}, {archived, "compat-cleanup", 20, 10, 30, 80000}, {fresh, "compat-cleanup", 30, 15, 45, 120000}}, now)
	for _, stamp := range []string{old, fresh} {
		if _, err := svc.db.db.Exec(`INSERT INTO parser_errors (source_path, source_offset, reason, occurred_at) VALUES (?, 0, 'fixture error', ?)`, svc.cfg.resolvedLogPath, stamp); err != nil {
			t.Fatal(err)
		}
	}
	// A second temp database is a control: cleanup may only affect the
	// currently configured fixture, never any neighboring store or source log.
	control := newTestService(t)
	compatWriteEvents(t, control, []compatEvent{{old, "compat-control", 1, 1, 2, -1}}, now)
	before, err := os.ReadFile(svc.cfg.resolvedLogPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []struct{ deleted, aggregated, expiredAggregates, expiredErrors int64 }{{2, 2, 1, 1}, {0, 0, 0, 0}} {
		body := compatJSON(t, "POST", "/cleanup", nil, nil, 200)
		compatKeys(t, body, "ranAt", "deletedEvents", "deletedAggregates", "deletedParserErrors", "aggregatedDays", "retentionDays", "aggregateRetentionDays", "durationMs")
		compatEqual(t, body["deletedEvents"], expected.deleted)
		compatEqual(t, body["aggregatedDays"], expected.aggregated)
		compatEqual(t, body["deletedAggregates"], expected.expiredAggregates)
		compatEqual(t, body["deletedParserErrors"], expected.expiredErrors)
		compatEqual(t, body["retentionDays"], 7)
		compatEqual(t, body["aggregateRetentionDays"], 30)
		if compatTime(t, body["ranAt"]).Before(now) || compatDecode[int64](t, body["durationMs"]) < 0 {
			t.Fatal("invalid cleanup timing")
		}
		health := compatJSON(t, "GET", "/health", nil, nil, 200)
		compatEqual(t, health["lastCleanupAt"], compatDecode[string](t, body["ranAt"]))
		if !reflect.DeepEqual(compatObject(t, health["lastCleanupResult"]), body) {
			t.Fatal("cleanup health readback differs from POST result")
		}
		compatEqual(t, health["parserErrorCount"], int64(1))
		summary := compatJSON(t, "GET", "/summary", nil, nil, 200)
		compatAssertTotals(t, summary, compatTotals{events: 1, input: 30, output: 15, total: 45, costNano: 120000})
		var day, model string
		var events, input, output, total int64
		var cost float64
		if err := svc.db.db.QueryRow(`SELECT day, model, events, input_tokens, output_tokens, total_tokens, estimated_cost_usd FROM daily_usage_aggregates`).Scan(&day, &model, &events, &input, &output, &total, &cost); err != nil {
			t.Fatal(err)
		}
		if day != archived[:10] || model != "compat-cleanup" || events != 1 || input != 20 || output != 10 || total != 30 {
			t.Fatalf("unexpected surviving aggregate: %s %s %d %d %d %d", day, model, events, input, output, total)
		}
		compatCost(t, compatMarshal(t, cost), 80000)
		var aggregates int
		if err := svc.db.db.QueryRow(`SELECT COUNT(*) FROM daily_usage_aggregates`).Scan(&aggregates); err != nil {
			t.Fatal(err)
		}
		if aggregates != 1 || countEvents(t, control) != 1 {
			t.Fatal("cleanup affected the wrong aggregate/database")
		}
	}
	after, err := os.ReadFile(svc.cfg.resolvedLogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("cleanup rewrote the access log")
	}
}

func compatLifecycleConfig(t *testing.T, dir string) map[string]any {
	t.Helper()
	return map[string]any{
		"enabled":                  true,
		"log-path":                 filepath.Join(dir, "access.log"),
		"database-path":            filepath.Join(dir, "stats.db"),
		"retention-days":           60,
		"aggregate-retention-days": 120,
		"poll-interval-seconds":    3600,
		"write-access-log":         true,
	}
}

func compatConfigure(t *testing.T, method string, cfg map[string]any) {
	t.Helper()
	// JSON is valid YAML. []byte config_yaml is encoded as base64 on the wire,
	// exactly as a lifecycle RPC, with both filesystem paths explicitly set.
	raw := compatRPC(t, method, compatMarshal(t, map[string]any{"config_yaml": compatMarshal(t, cfg)}))
	body := compatObject(t, raw)
	compatKeys(t, body, "schema_version", "metadata", "capabilities")
	compatEqual(t, body["schema_version"], 1)
	caps := compatObject(t, body["capabilities"])
	compatKeys(t, caps, "usage_plugin", "management_api")
	compatEqual(t, caps["usage_plugin"], true)
	compatEqual(t, caps["management_api"], true)
	reg := compatDecode[registration](t, raw)
	if reg.Metadata.Name != "Usage Statistics" || reg.Metadata.Version == "" || len(reg.Metadata.ConfigFields) == 0 {
		t.Fatalf("incomplete registration: %+v", reg)
	}
}

func compatIsolateLifecycle(t *testing.T) {
	t.Helper()
	setTestService(t, nil)
	// Cleanup order: stop only this test's service, then restore the previous
	// global. t.TempDir removal runs after closing every fixture database.
	t.Cleanup(shutdownService)
}

func compatWaitCollected(t *testing.T, svc *usageService, count, offset int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var state collectorState
	var got int64
	var err error
	for time.Now().Before(deadline) {
		state, err = svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
		if err != nil {
			t.Fatal(err)
		}
		if err = svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		cleanup, _ := svc.db.lastCleanup()
		if got == count && state.LastOffset == offset && state.LastSuccessAt != "" && cleanup != "" {
			if state.LastError != "" {
				t.Fatalf("collector error: %s", state.LastError)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("collector did not converge: count=%d/%d state=%+v wantOffset=%d", got, count, state, offset)
}

type compatStoredEvent struct {
	ID               int64
	Fingerprint      string
	Offset           int64
	Timestamp, Model string
	Input, Output    int64
}

type compatStoredState struct {
	Secret    string
	Collector collectorState
	Events    []compatStoredEvent
}

func compatSnapshot(t *testing.T, db *store, logPath string) compatStoredState {
	t.Helper()
	var out compatStoredState
	var err error
	out.Secret, err = db.metaValue("collector_secret")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := hex.DecodeString(out.Secret)
	if err != nil || len(secret) != 32 {
		t.Fatal("stored HMAC secret must be 32-byte hex")
	}
	out.Collector, err = db.loadCollectorState(logPath)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.db.Query(`SELECT id, event_fingerprint, source_offset, timestamp, model, input_tokens, output_tokens FROM usage_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var row compatStoredEvent
		if err := rows.Scan(&row.ID, &row.Fingerprint, &row.Offset, &row.Timestamp, &row.Model, &row.Input, &row.Output); err != nil {
			t.Fatal(err)
		}
		fingerprint, err := hex.DecodeString(row.Fingerprint)
		if err != nil || len(fingerprint) != 32 {
			t.Fatal("stored fingerprint must be SHA256-sized hex")
		}
		out.Events = append(out.Events, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func compatAssertPreserved(t *testing.T, before, after compatStoredState) {
	t.Helper()
	if before.Secret != after.Secret {
		t.Fatal("restart changed the per-database HMAC secret")
	}
	if before.Collector.FileIdentity == "" || before.Collector.FileIdentity != after.Collector.FileIdentity || before.Collector.SourcePath != after.Collector.SourcePath {
		t.Fatal("restart lost source identity/path")
	}
	if len(after.Events) < len(before.Events) || !reflect.DeepEqual(before.Events, after.Events[:len(before.Events)]) {
		t.Fatalf("restart changed previously persisted events: before=%+v after=%+v", before.Events, after.Events)
	}
}

func TestCompatibilityPluginLifecyclePreservesSQLiteAndCollector(t *testing.T) {
	dir := t.TempDir()
	compatIsolateLifecycle(t)
	cfg := compatLifecycleConfig(t, dir)
	logPath := cfg["log-path"].(string)
	dbPath := cfg["database-path"].(string)
	// Startup runs real wall-clock retention. Anchor these fixtures recently,
	// far from cutoffs; fixed historical range fixtures are tested separately.
	now := time.Now().UTC().Truncate(time.Second)
	stamp := now.Add(-time.Hour).Format(time.RFC3339)
	line := string(compatMarshal(t, accessLogLine{Timestamp: stamp, Model: "compat-life", PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15})) + "\n"
	partial := line[:len(line)/2]
	initialLog := line + partial
	if err := os.WriteFile(logPath, []byte(initialLog), 0o600); err != nil {
		t.Fatal(err)
	}
	compatConfigure(t, "plugin.register", cfg)
	first := currentService()
	if first == nil || !first.healthy() {
		t.Fatal("plugin.register did not start the fixture service")
	}
	compatWaitCollected(t, first, 1, int64(len(initialLog)))
	initial := compatSnapshot(t, first.db, logPath)
	if initial.Collector.PartialLine != partial || initial.Collector.LastSize != int64(len(initialLog)) || initial.Events[0].Offset != 0 || initial.Secret != string(first.secret) {
		t.Fatal("initial collector did not persist the partial line, offset or secret")
	}
	compatJSON(t, "PUT", "/pricing", []byte(`{"model":"compat-life","inputPricePerMillion":2,"outputPricePerMillion":4}`), nil, 200)
	compatJSON(t, "PUT", "/exchange-rate", []byte(`{"rate":1385.5,"sourceName":"lifecycle fixture"}`), nil, 200)
	for range 2 {
		compatKeys(t, compatObject(t, compatRPC(t, "plugin.shutdown", nil)))
		if currentService() != nil {
			t.Fatal("shutdown retained the global service")
		}
	}
	if err := first.db.db.Ping(); err == nil {
		t.Fatal("shutdown did not close the first SQLite connection")
	}
	// Read the exact fixture from disk while the plugin is stopped.
	reopened, err := openStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.close)
	onDisk := compatSnapshot(t, reopened, logPath)
	if !reflect.DeepEqual(initial, onDisk) {
		t.Fatal("shutdown did not preserve SQLite events/collector state")
	}
	reopened.close()
	writeLog(t, first, line[len(partial):])
	compatConfigure(t, "plugin.register", cfg)
	second := currentService()
	if second == nil || second == first || !second.healthy() {
		t.Fatal("re-register did not reopen the service")
	}
	compatWaitCollected(t, second, 2, int64(2*len(line)))
	afterRegister := compatSnapshot(t, second.db, logPath)
	compatAssertPreserved(t, initial, afterRegister)
	if string(second.secret) != initial.Secret {
		t.Fatal("re-register did not load the persisted HMAC secret")
	}
	if afterRegister.Collector.PartialLine != "" || afterRegister.Collector.LastSize != int64(2*len(line)) || afterRegister.Events[1].Offset != int64(len(line)) || afterRegister.Events[0].Fingerprint == afterRegister.Events[1].Fingerprint {
		t.Fatal("re-register failed partial-line resume or distinct-offset HMAC identity")
	}
	compatEqual(t, compatJSON(t, "GET", "/exchange-rate", nil, nil, 200)["rate"], 1385.5)
	pricing := compatJSON(t, "GET", "/pricing", nil, nil, 200)
	if rules := compatDecode[[]pricingRule](t, pricing["rules"]); len(rules) != 1 || rules[0].Model != "compat-life" || rules[0].Version != 1 {
		t.Fatal("pricing did not survive restart")
	}
	compatCost(t, compatJSON(t, "GET", "/summary", nil, nil, 200)["estimatedCostUsd"], 80000)

	usage := pluginapi.UsageRecord{Model: "compat-life", RequestedAt: now.Add(-30 * time.Minute), Detail: pluginapi.UsageDetail{InputTokens: 20, OutputTokens: 10, TotalTokens: 30}}
	compatKeys(t, compatObject(t, compatRPC(t, "usage.handle", compatMarshal(t, usage))))
	expectedLog := line + line + string(compatMarshal(t, accessLogLine{Timestamp: usage.RequestedAt.Format(time.RFC3339), Model: "compat-life", PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30})) + "\n"
	logged, err := os.ReadFile(logPath)
	if err != nil || string(logged) != expectedLog {
		t.Fatalf("usage.handle did not append the expected JSONL: err=%v body=%s", err, logged)
	}
	cfg["retention-days"] = 90
	cfg["write-access-log"] = false
	compatConfigure(t, "plugin.reconfigure", cfg)
	third := currentService()
	if third == nil || third == second || !third.healthy() || third.cfg.RetentionDays != 90 || third.cfg.writeAccessLog() {
		t.Fatal("reconfigure did not replace/apply configuration")
	}
	if err := second.db.db.Ping(); err == nil {
		t.Fatal("reconfigure left the previous SQLite connection open")
	}
	compatWaitCollected(t, third, 3, int64(len(expectedLog)))
	afterReconfigure := compatSnapshot(t, third.db, logPath)
	compatAssertPreserved(t, afterRegister, afterReconfigure)
	if string(third.secret) != initial.Secret {
		t.Fatal("reconfigure did not load the persisted HMAC secret")
	}
	if afterReconfigure.Events[2].Offset != int64(2*len(line)) || afterReconfigure.Collector.PartialLine != "" {
		t.Fatal("reconfigure lost the append offset")
	}
	compatCost(t, compatJSON(t, "GET", "/summary", nil, nil, 200)["estimatedCostUsd"], 160000)
	compatKeys(t, compatObject(t, compatRPC(t, "usage.handle", compatMarshal(t, usage))))
	logged, err = os.ReadFile(logPath)
	if err != nil || string(logged) != expectedLog {
		t.Fatal("write-access-log=false still wrote the usage record")
	}
	cfg["enabled"] = false
	compatConfigure(t, "plugin.reconfigure", cfg)
	if currentService() != nil {
		t.Fatal("disabled reconfigure retained service")
	}
	if err := third.db.db.Ping(); err == nil {
		t.Fatal("disabled reconfigure left SQLite open")
	}
	compatKeys(t, compatJSON(t, "GET", "/summary", nil, nil, 503), "error")
	finalDB, err := openStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(finalDB.close)
	final := compatSnapshot(t, finalDB, logPath)
	compatAssertPreserved(t, afterReconfigure, final)
	if len(final.Events) != 3 || final.Collector.LastOffset != int64(len(expectedLog)) || final.Collector.LastSize != int64(len(expectedLog)) {
		t.Fatal("final SQLite state has duplicates, lost events or wrong offset")
	}
	finalDB.close()
}

func TestCompatibilityPluginStartupFailureAndRecovery(t *testing.T) {
	dir := t.TempDir()
	compatIsolateLifecycle(t)
	cfg := compatLifecycleConfig(t, dir)
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg["database-path"] = filepath.Join(blocker, "stats.db")
	compatConfigure(t, "plugin.register", cfg)
	failed := currentService()
	if failed == nil || failed.healthy() || failed.startupError == "" {
		t.Fatal("invalid fixture database path did not report a startup failure")
	}
	body := compatJSON(t, "GET", "/health", nil, nil, 200)
	compatKeys(t, body, "enabled", "healthy", "reason")
	compatEqual(t, body["enabled"], true)
	compatEqual(t, body["healthy"], false)
	compatEqual(t, body["reason"], failed.startupError)
	body = compatJSON(t, "GET", "/summary", nil, nil, 503)
	compatKeys(t, body, "error")
	compatEqual(t, body["error"], "usage statistics service failed to start: "+failed.startupError)
	compatEqual(t, compatJSON(t, "GET", "/capabilities", nil, nil, 200)["enabled"], true)
	compatManagement(t, "GET", compatResourceBase+"/usage", nil, nil, 200, "text/html; charset=utf-8")
	cfg["database-path"] = filepath.Join(dir, "recovered.db")
	compatConfigure(t, "plugin.reconfigure", cfg)
	recovered := currentService()
	if recovered == nil || recovered == failed || !recovered.healthy() {
		t.Fatal("valid reconfigure did not recover the service")
	}
	compatWaitCollected(t, recovered, 0, 0)
	compatEqual(t, compatJSON(t, "GET", "/health", nil, nil, 200)["healthy"], true)
	compatEqual(t, compatJSON(t, "GET", "/summary", nil, nil, 200)["events"], int64(0))
	compatKeys(t, compatObject(t, compatRPC(t, "plugin.shutdown", nil)))
	if currentService() != nil {
		t.Fatal("recovered service was not shut down")
	}
}

func TestCompatibilityResourceRoutingDoesNotExposeStatistics(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	const privateModel = "compat-private-statistics-sentinel"
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"`+privateModel+`","prompt_tokens":101,"completion_tokens":7,"total_tokens":108}`+"\n")
	if err := svc.collectOnce(testNow); err != nil {
		t.Fatal(err)
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("seed events = %d, want 1", got)
	}
	// This is backend routing only: no page JavaScript or browser auth tests.
	page := compatManagement(t, "GET", compatResourceBase+"/usage", nil, nil, 200, "text/html; charset=utf-8")
	if len(page.Body) == 0 || json.Valid(page.Body) || bytes.Contains(page.Body, []byte(privateModel)) {
		t.Fatal("public resource is empty, JSON, or contains private fixture data")
	}
	for _, method := range []string{"GET", "PUT", "POST"} {
		for _, suffix := range []string{"/capabilities", "/summary", "/timeseries", "/models", "/events", "/health", "/pricing", "/exchange-rate", "/cleanup", "/usage/summary", "/usage-statistics/summary"} {
			t.Run(method+suffix, func(t *testing.T) {
				resp := compatManagement(t, method, compatResourceBase+suffix, nil, nil, 404, "application/json; charset=utf-8")
				body := compatObject(t, resp.Body)
				compatKeys(t, body, "error")
				if compatDecode[string](t, body["error"]) != "plugin route not found" {
					t.Fatalf("unexpected resource API body: %s", resp.Body)
				}
			})
		}
	}
	for _, method := range []string{"PUT", "POST", "DELETE"} {
		resp := compatManagement(t, method, compatResourceBase+"/usage", nil, nil, 404, "application/json; charset=utf-8")
		compatKeys(t, compatObject(t, resp.Body), "error")
	}
	// The sentinel really is present on the management API, so absence from
	// the public response is meaningful rather than an empty-database test.
	models := compatJSON(t, "GET", "/models", nil, nil, 200)
	if !bytes.Contains(models["models"], []byte(privateModel)) {
		t.Fatal("management API did not return the seeded private model")
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("unregistered resource calls changed the database: %d", got)
	}
}
