package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

func setTestService(t *testing.T, svc *usageService) {
	t.Helper()
	serviceMu.Lock()
	previous := service
	service = svc
	serviceMu.Unlock()
	t.Cleanup(func() {
		serviceMu.Lock()
		service = previous
		serviceMu.Unlock()
	})
}

func callManagement(t *testing.T, method, path string, body []byte, query url.Values) pluginapi.ManagementResponse {
	t.Helper()
	req := managementRequest{ManagementRequest: pluginapi.ManagementRequest{
		Method: method,
		Path:   path,
		Query:  query,
		Body:   body,
	}}
	raw, errMarshal := json.Marshal(req)
	if errMarshal != nil {
		t.Fatalf("marshal request: %v", errMarshal)
	}
	out, errHandle := handleManagement(raw)
	if errHandle != nil {
		t.Fatalf("handleManagement() error = %v", errHandle)
	}
	var env envelope
	if errUnmarshal := json.Unmarshal(out, &env); errUnmarshal != nil {
		t.Fatalf("unmarshal envelope: %v", errUnmarshal)
	}
	if !env.OK {
		t.Fatalf("envelope not ok: %+v", env.Error)
	}
	var resp pluginapi.ManagementResponse
	if errUnmarshal := json.Unmarshal(env.Result, &resp); errUnmarshal != nil {
		t.Fatalf("unmarshal management response: %v", errUnmarshal)
	}
	return resp
}

func TestCapabilitiesEndpoint(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	resp := callManagement(t, http.MethodGet, managementBase+"/capabilities", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var caps struct {
		SchemaVersion int             `json:"schemaVersion"`
		Supported     bool            `json:"supported"`
		Enabled       bool            `json:"enabled"`
		Fields        map[string]bool `json:"fields"`
		Currencies    []string        `json:"currencies"`
	}
	if errUnmarshal := json.Unmarshal(resp.Body, &caps); errUnmarshal != nil {
		t.Fatalf("unmarshal capabilities: %v", errUnmarshal)
	}
	if !caps.Supported || !caps.Enabled {
		t.Fatalf("supported/enabled = %v/%v, want true/true", caps.Supported, caps.Enabled)
	}
	if !caps.Fields["timestamp"] || !caps.Fields["model"] || !caps.Fields["totalTokens"] {
		t.Fatal("confirmed fields must be true")
	}
	if caps.Fields["provider"] || caps.Fields["latency"] || caps.Fields["ttft"] {
		t.Fatal("absent log fields must be false")
	}
	if len(caps.Currencies) != 2 {
		t.Fatalf("currencies = %v, want [USD KRW]", caps.Currencies)
	}
}

func TestSummaryAndModelsEndpoints(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"model-a","prompt_tokens":1000,"completion_tokens":500,"total_tokens":1500}`+"\n")
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}

	resp := callManagement(t, http.MethodGet, managementBase+"/summary", nil, nil)
	var summary struct {
		Events         int64 `json:"events"`
		InputTokens    int64 `json:"inputTokens"`
		TotalTokens    int64 `json:"totalTokens"`
		UnpricedEvents int64 `json:"unpricedEvents"`
	}
	if errUnmarshal := json.Unmarshal(resp.Body, &summary); errUnmarshal != nil {
		t.Fatalf("unmarshal summary: %v", errUnmarshal)
	}
	if summary.Events != 1 || summary.InputTokens != 1000 || summary.TotalTokens != 1500 {
		t.Fatalf("summary = %+v", summary)
	}
	if summary.UnpricedEvents != 1 {
		t.Fatalf("unpriced = %d, want 1", summary.UnpricedEvents)
	}

	respModels := callManagement(t, http.MethodGet, managementBase+"/models", nil, nil)
	var models struct {
		Models []struct {
			Model      string `json:"model"`
			HasPricing bool   `json:"hasPricing"`
		} `json:"models"`
	}
	if errUnmarshal := json.Unmarshal(respModels.Body, &models); errUnmarshal != nil {
		t.Fatalf("unmarshal models: %v", errUnmarshal)
	}
	if len(models.Models) != 1 || models.Models[0].Model != "model-a" || models.Models[0].HasPricing {
		t.Fatalf("models = %+v", models.Models)
	}
}

func TestPricingEndpointValidation(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	resp := callManagement(t, http.MethodPut, managementBase+"/pricing", []byte(`{"model":""}`), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty model status = %d, want 400", resp.StatusCode)
	}

	resp = callManagement(t, http.MethodPut, managementBase+"/pricing", []byte(`{"model":"m","inputPricePerMillion":-1,"outputPricePerMillion":1}`), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("negative price status = %d, want 400", resp.StatusCode)
	}

	resp = callManagement(t, http.MethodPut, managementBase+"/pricing", []byte(`{"model":"m","inputPricePerMillion":3,"outputPricePerMillion":15}`), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid price status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}
}

func TestExchangeRateEndpoint(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	resp := callManagement(t, http.MethodGet, managementBase+"/exchange-rate", nil, nil)
	if !strings.Contains(string(resp.Body), `"rate":null`) {
		t.Fatalf("default rate must be null: %s", resp.Body)
	}

	resp = callManagement(t, http.MethodPut, managementBase+"/exchange-rate", []byte(`{"rate":0}`), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("zero rate status = %d, want 400", resp.StatusCode)
	}

	resp = callManagement(t, http.MethodPut, managementBase+"/exchange-rate", []byte(`{"rate":1380,"sourceName":"manual"}`), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid rate status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}
}

func TestCleanupEndpoint(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)
	writeLog(t, svc, `{"timestamp":"2024-01-01T00:00:00Z","model":"m-old","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`+"\n")
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}

	resp := callManagement(t, http.MethodPost, managementBase+"/cleanup", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cleanup status = %d: %s", resp.StatusCode, resp.Body)
	}
	var result cleanupResult
	if errUnmarshal := json.Unmarshal(resp.Body, &result); errUnmarshal != nil {
		t.Fatalf("unmarshal cleanup: %v", errUnmarshal)
	}
	if result.DeletedEvents != 1 {
		t.Fatalf("deleted = %d, want 1", result.DeletedEvents)
	}
}

func TestResourcePageServed(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	resp := callManagement(t, http.MethodGet, resourceBasePath+"/usage", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resource status = %d, want 200", resp.StatusCode)
	}
	html := string(resp.Body)
	if !strings.Contains(html, "Usage") || !strings.Contains(html, "환율 미설정") {
		t.Fatal("resource page missing expected content")
	}
}

func TestDisabledServiceReturns503(t *testing.T) {
	setTestService(t, nil)
	resp := callManagement(t, http.MethodGet, managementBase+"/summary", nil, nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("disabled status = %d, want 503", resp.StatusCode)
	}
	// capabilities/health must still respond.
	resp = callManagement(t, http.MethodGet, managementBase+"/capabilities", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("capabilities while disabled = %d, want 200", resp.StatusCode)
	}
	resp = callManagement(t, http.MethodGet, managementBase+"/health", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health while disabled = %d, want 200", resp.StatusCode)
	}
}

func TestPluginRegisterMethod(t *testing.T) {
	raw, errHandle := handleMethod("plugin.register", []byte(`{"config_yaml":"ZW5hYmxlZDogZmFsc2U="}`))
	if errHandle != nil {
		t.Fatalf("plugin.register error = %v", errHandle)
	}
	var env envelope
	if errUnmarshal := json.Unmarshal(raw, &env); errUnmarshal != nil || !env.OK {
		t.Fatalf("register envelope = %s", raw)
	}
	var reg registration
	if errUnmarshal := json.Unmarshal(env.Result, &reg); errUnmarshal != nil {
		t.Fatalf("unmarshal registration: %v", errUnmarshal)
	}
	if !reg.Capabilities.UsagePlugin || !reg.Capabilities.ManagementAPI {
		t.Fatalf("capabilities = %+v", reg.Capabilities)
	}
	if reg.Metadata.Name == "" {
		t.Fatal("metadata name missing")
	}
}

func TestUsageHandleWritesAccessLog(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	record := pluginapi.UsageRecord{
		Model: "model-x",
		Detail: pluginapi.UsageDetail{
			InputTokens:  100,
			OutputTokens: 50,
			TotalTokens:  150,
		},
	}
	raw, _ := json.Marshal(record)
	handleUsageRecord(raw)

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	var count int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events WHERE model = 'model-x'`).Scan(&count)
	if count != 1 {
		t.Fatalf("usage.handle events = %d, want 1", count)
	}
}

func TestUsageHandleSkipsFailedRecords(t *testing.T) {
	svc := newTestService(t)
	setTestService(t, svc)

	record := pluginapi.UsageRecord{Model: "model-x", Failed: true, Detail: pluginapi.UsageDetail{InputTokens: 1, OutputTokens: 1}}
	raw, _ := json.Marshal(record)
	handleUsageRecord(raw)

	if _, errStat := svcLogSize(svc); errStat == nil {
		t.Fatal("failed record must not create the access log")
	}
}

func svcLogSize(svc *usageService) (int64, error) {
	info, errStat := os.Stat(svc.cfg.resolvedLogPath)
	if errStat != nil {
		return 0, errStat
	}
	return info.Size(), nil
}
