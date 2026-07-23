package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// usageEvent is the normalized event model produced from one access.log line.
type usageEvent struct {
	SchemaVersion     int
	SourceFile        string
	SourceOffset      int64
	SourceFingerprint string

	Timestamp string
	Model     string

	InputTokens         int64
	OutputTokens        int64
	ReportedTotalTokens *int64

	CalculatedTotalTokens int64
	TotalTokensMismatch   bool

	ParseWarnings []string
	CollectedAt   string
}

// rawLogLine matches the confirmed access.log JSONL schema. Token fields are
// json.RawMessage so string-encoded numbers can be accepted explicitly.
type rawLogLine struct {
	Timestamp        string          `json:"timestamp"`
	Model            string          `json:"model"`
	PromptTokens     json.RawMessage `json:"prompt_tokens"`
	CompletionTokens json.RawMessage `json:"completion_tokens"`
	TotalTokens      json.RawMessage `json:"total_tokens"`
}

type parseError struct {
	Reason string
	Line   string
}

func (e parseError) Error() string { return e.Reason }

// parseLogLine normalizes one JSONL line. A non-nil error means the record is
// rejected and must be recorded in parser_errors; warnings keep the record.
func parseLogLine(line []byte, sourceFile string, sourceOffset int64, maxTokenValue int64, now time.Time) (usageEvent, error) {
	var raw rawLogLine
	if errUnmarshal := json.Unmarshal(line, &raw); errUnmarshal != nil {
		return usageEvent{}, parseError{Reason: "invalid JSON: " + errUnmarshal.Error()}
	}

	warnings := make([]string, 0, 2)

	timestamp := strings.TrimSpace(raw.Timestamp)
	parsedTime, errTime := parseTimestamp(timestamp)
	if errTime != nil {
		return usageEvent{}, parseError{Reason: "invalid timestamp: " + timestamp}
	}

	model := strings.TrimSpace(raw.Model)
	if model == "" {
		model = "(unknown)"
		warnings = append(warnings, "empty model name")
	}

	inputTokens, warnIn, errIn := parseTokenValue("prompt_tokens", raw.PromptTokens, maxTokenValue, true)
	if errIn != nil {
		return usageEvent{}, errIn
	}
	warnings = append(warnings, warnIn...)

	outputTokens, warnOut, errOut := parseTokenValue("completion_tokens", raw.CompletionTokens, maxTokenValue, true)
	if errOut != nil {
		return usageEvent{}, errOut
	}
	warnings = append(warnings, warnOut...)

	var reportedTotal *int64
	if len(raw.TotalTokens) > 0 && string(raw.TotalTokens) != "null" {
		totalValue, warnTotal, errTotal := parseTokenValue("total_tokens", raw.TotalTokens, maxTokenValue, false)
		if errTotal != nil {
			warnings = append(warnings, "unparseable total_tokens: "+errTotal.Error())
		} else {
			reportedTotal = &totalValue
			warnings = append(warnings, warnTotal...)
		}
	}

	calculated := inputTokens + outputTokens
	mismatch := reportedTotal != nil && *reportedTotal != calculated

	return usageEvent{
		SchemaVersion:         usageFeatureSchemaVersion,
		SourceFile:            sourceFile,
		SourceOffset:          sourceOffset,
		Timestamp:             parsedTime.UTC().Format(time.RFC3339),
		Model:                 model,
		InputTokens:           inputTokens,
		OutputTokens:          outputTokens,
		ReportedTotalTokens:   reportedTotal,
		CalculatedTotalTokens: calculated,
		TotalTokensMismatch:   mismatch,
		ParseWarnings:         warnings,
		CollectedAt:           now.UTC().Format(time.RFC3339),
	}, nil
}

func parseTimestamp(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if parsed, errParse := time.Parse(layout, value); errParse == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp format")
}

// parseTokenValue accepts JSON numbers and string-encoded integers. Negative
// values, NaN/Infinity, and non-numeric values are rejected when required;
// values above maxTokenValue produce a warning but are kept.
func parseTokenValue(field string, raw json.RawMessage, maxTokenValue int64, required bool) (int64, []string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		if required {
			return 0, nil, parseError{Reason: field + " is missing"}
		}
		return 0, nil, fmt.Errorf("%s is missing", field)
	}

	text := strings.TrimSpace(string(raw))
	var warnings []string

	// Strip quotes for string-encoded numbers.
	if strings.HasPrefix(text, `"`) && strings.HasSuffix(text, `"`) && len(text) >= 2 {
		var unquoted string
		if errUnquote := json.Unmarshal(raw, &unquoted); errUnquote != nil {
			return 0, nil, parseError{Reason: field + " has invalid string value"}
		}
		text = strings.TrimSpace(unquoted)
		warnings = append(warnings, field+" was string-encoded")
	}

	if text == "" {
		return 0, nil, parseError{Reason: field + " is empty"}
	}
	lower := strings.ToLower(text)
	if lower == "nan" || strings.Contains(lower, "inf") {
		return 0, nil, parseError{Reason: field + " is not a finite number"}
	}

	value, errInt := strconv.ParseInt(text, 10, 64)
	if errInt != nil {
		// Accept integral floats like 1500.0.
		floatValue, errFloat := strconv.ParseFloat(text, 64)
		if errFloat != nil || math.IsNaN(floatValue) || math.IsInf(floatValue, 0) {
			return 0, nil, parseError{Reason: field + " is not an integer"}
		}
		if floatValue != math.Trunc(floatValue) {
			return 0, nil, parseError{Reason: field + " is not an integer"}
		}
		value = int64(floatValue)
	}
	if value < 0 {
		return 0, nil, parseError{Reason: field + " is negative"}
	}
	if value > maxTokenValue {
		warnings = append(warnings, fmt.Sprintf("%s exceeds max-token-value (%d > %d)", field, value, maxTokenValue))
	}
	return value, warnings, nil
}

// eventFingerprint builds an HMAC-SHA256 fingerprint from normalized fields
// plus source identity and offset, so identical-looking distinct requests are
// not deduplicated and raw log lines are never persisted.
func eventFingerprint(secret []byte, event usageEvent, fileIdentity string) string {
	mac := hmac.New(sha256.New, secret)
	total := int64(-1)
	if event.ReportedTotalTokens != nil {
		total = *event.ReportedTotalTokens
	}
	fmt.Fprintf(mac, "%s|%s|%d|%d|%d|%s|%d",
		event.Timestamp, event.Model,
		event.InputTokens, event.OutputTokens, total,
		fileIdentity, event.SourceOffset)
	return hex.EncodeToString(mac.Sum(nil))
}

// newCollectorSecret creates a random per-database HMAC secret.
func newCollectorSecret() (string, error) {
	buf := make([]byte, 32)
	if _, errRead := rand.Read(buf); errRead != nil {
		return "", errRead
	}
	return hex.EncodeToString(buf), nil
}
