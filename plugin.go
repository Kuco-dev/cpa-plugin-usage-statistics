// cpa-plugin-usage-statistics is a CLIProxyAPI dynamic library plugin that
// collects request usage from logs/access.log (JSON Lines), stores normalized
// events in SQLite (data/stats.db), and exposes a "Usage & Cost" management
// page plus a Management API under /v0/management/usage-statistics/.
package main

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

const (
	pluginID = "usage-statistics"

	managementBase   = "/v0/management/usage-statistics"
	resourceBasePath = "/v0/resource/plugins/" + pluginID

	contentTypeJSON = "application/json; charset=utf-8"
	contentTypeHTML = "text/html; charset=utf-8"

	// usageFeatureSchemaVersion is reported by the capabilities endpoint.
	usageFeatureSchemaVersion = 1
)

// pluginVersion is injected at build time via -ldflags "-X main.pluginVersion=...".
var pluginVersion = "0.1.0"

func main() {}

type envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *envelopeError  `json:"error,omitempty"`
}

type envelopeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type lifecycleRequest struct {
	ConfigYAML []byte `json:"config_yaml"`
}

type registration struct {
	SchemaVersion uint32                   `json:"schema_version"`
	Metadata      pluginapi.Metadata       `json:"metadata"`
	Capabilities  registrationCapabilities `json:"capabilities"`
}

type registrationCapabilities struct {
	UsagePlugin   bool `json:"usage_plugin"`
	ManagementAPI bool `json:"management_api"`
}

type managementRegistrationResponse struct {
	Routes    []pluginapi.ManagementRoute `json:"routes,omitempty"`
	Resources []pluginapi.ResourceRoute   `json:"resources,omitempty"`
}

type managementRequest struct {
	pluginapi.ManagementRequest
	HostCallbackID string `json:"host_callback_id,omitempty"`
}

var (
	serviceMu sync.Mutex
	service   *usageService
)

func handleMethod(method string, request []byte) ([]byte, error) {
	switch method {
	case pluginabi.MethodPluginRegister, pluginabi.MethodPluginReconfigure:
		if errConfigure := configure(request); errConfigure != nil {
			return nil, errConfigure
		}
		return okEnvelope(pluginRegistration())
	case pluginabi.MethodPluginShutdown:
		shutdownService()
		return okEnvelope(struct{}{})
	case pluginabi.MethodUsageHandle:
		handleUsageRecord(request)
		return okEnvelope(struct{}{})
	case pluginabi.MethodManagementRegister:
		return okEnvelope(managementRegistrationResponse{
			Routes: []pluginapi.ManagementRoute{
				{Method: http.MethodGet, Path: "/usage-statistics/capabilities"},
				{Method: http.MethodGet, Path: "/usage-statistics/summary"},
				{Method: http.MethodGet, Path: "/usage-statistics/timeseries"},
				{Method: http.MethodGet, Path: "/usage-statistics/models"},
				{Method: http.MethodGet, Path: "/usage-statistics/events"},
				{Method: http.MethodGet, Path: "/usage-statistics/health"},
				{Method: http.MethodGet, Path: "/usage-statistics/pricing"},
				{Method: http.MethodPut, Path: "/usage-statistics/pricing"},
				{Method: http.MethodGet, Path: "/usage-statistics/exchange-rate"},
				{Method: http.MethodPut, Path: "/usage-statistics/exchange-rate"},
				{Method: http.MethodPost, Path: "/usage-statistics/cleanup"},
			},
			Resources: []pluginapi.ResourceRoute{{
				Path:        "/usage",
				Menu:        "Usage & Cost",
				Description: "Token usage and estimated cost statistics collected from access.log.",
			}},
		})
	case pluginabi.MethodManagementHandle:
		return handleManagement(request)
	default:
		return errorEnvelope("unknown_method", "unknown method: "+method), nil
	}
}

func configure(raw []byte) error {
	var req lifecycleRequest
	if len(raw) > 0 {
		if errUnmarshal := json.Unmarshal(raw, &req); errUnmarshal != nil {
			return errUnmarshal
		}
	}
	cfg, errParse := parseConfig(req.ConfigYAML)
	if errParse != nil {
		return errParse
	}

	serviceMu.Lock()
	defer serviceMu.Unlock()
	if service != nil {
		service.stop()
		service = nil
	}
	if !cfg.Enabled {
		return nil
	}
	svc, errStart := startService(cfg)
	if errStart != nil {
		// Keep the plugin registered even when the service failed to start so
		// the health endpoint can report the startup error.
		svc = failedService(cfg, errStart)
	}
	service = svc
	return nil
}

func shutdownService() {
	serviceMu.Lock()
	defer serviceMu.Unlock()
	if service != nil {
		service.stop()
		service = nil
	}
}

func currentService() *usageService {
	serviceMu.Lock()
	defer serviceMu.Unlock()
	return service
}

func pluginRegistration() registration {
	return registration{
		SchemaVersion: pluginabi.SchemaVersion,
		Metadata: pluginapi.Metadata{
			Name:             "Usage Statistics",
			Version:          pluginVersion,
			Author:           "cliproxyapi-plugins",
			GitHubRepository: "https://github.com/cliproxyapi-plugins/cpa-plugin-usage-statistics",
			ConfigFields: []pluginapi.ConfigField{
				{Name: "log-path", Type: pluginapi.ConfigFieldTypeString, Description: "Access log path (JSON Lines). Relative paths resolve against the CLIProxyAPI install root. Default: logs/access.log"},
				{Name: "database-path", Type: pluginapi.ConfigFieldTypeString, Description: "SQLite database path. Relative paths resolve against the CLIProxyAPI install root. Default: data/stats.db"},
				{Name: "retention-days", Type: pluginapi.ConfigFieldTypeInteger, Description: "Detailed event retention in days. Default: 365"},
				{Name: "aggregate-retention-days", Type: pluginapi.ConfigFieldTypeInteger, Description: "Daily aggregate retention in days. 0 = same as retention-days. Default: 0"},
				{Name: "poll-interval-seconds", Type: pluginapi.ConfigFieldTypeInteger, Description: "Collector poll interval in seconds. Default: 10"},
				{Name: "write-access-log", Type: pluginapi.ConfigFieldTypeBoolean, Description: "Write usage records received from CLIProxyAPI into the access log so the collector can pick them up. Default: true"},
				{Name: "max-token-value", Type: pluginapi.ConfigFieldTypeInteger, Description: "Maximum accepted token count per field; larger values are recorded with a warning. Default: 100000000"},
			},
		},
		Capabilities: registrationCapabilities{UsagePlugin: true, ManagementAPI: true},
	}
}

func okEnvelope(v any) ([]byte, error) {
	raw, errMarshal := json.Marshal(v)
	if errMarshal != nil {
		return nil, errMarshal
	}
	return json.Marshal(envelope{OK: true, Result: raw})
}

func errorEnvelope(code, message string) []byte {
	raw, _ := json.Marshal(envelope{OK: false, Error: &envelopeError{Code: code, Message: message}})
	return raw
}

func jsonResponse(status int, body any) pluginapi.ManagementResponse {
	raw, errMarshal := json.Marshal(body)
	if errMarshal != nil {
		status = http.StatusInternalServerError
		raw = []byte(`{"error":"failed to encode response"}`)
	}
	return pluginapi.ManagementResponse{
		StatusCode: status,
		Headers:    http.Header{"Content-Type": []string{contentTypeJSON}},
		Body:       raw,
	}
}

func htmlResponse(status int, body string) pluginapi.ManagementResponse {
	return pluginapi.ManagementResponse{
		StatusCode: status,
		Headers:    http.Header{"Content-Type": []string{contentTypeHTML}},
		Body:       []byte(body),
	}
}
