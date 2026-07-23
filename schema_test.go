package main

import (
	"testing"
	"time"
)

var testNow = time.Date(2026, 7, 23, 12, 0, 0, 0, time.UTC)

func TestParseLogLineValid(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:00:00Z","model":"model-a","prompt_tokens":1000,"completion_tokens":500,"total_tokens":1500}`)
	event, errParse := parseLogLine(line, "logs/access.log", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	if event.InputTokens != 1000 || event.OutputTokens != 500 {
		t.Fatalf("tokens = %d/%d, want 1000/500", event.InputTokens, event.OutputTokens)
	}
	if event.ReportedTotalTokens == nil || *event.ReportedTotalTokens != 1500 {
		t.Fatalf("reported total = %v, want 1500", event.ReportedTotalTokens)
	}
	if event.CalculatedTotalTokens != 1500 || event.TotalTokensMismatch {
		t.Fatalf("calculated = %d mismatch = %v, want 1500/false", event.CalculatedTotalTokens, event.TotalTokensMismatch)
	}
}

func TestParseLogLineStringNumbers(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:01:00Z","model":"model-a","prompt_tokens":"2000","completion_tokens":"700","total_tokens":"2700"}`)
	event, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	if event.InputTokens != 2000 || event.OutputTokens != 700 {
		t.Fatalf("tokens = %d/%d, want 2000/700", event.InputTokens, event.OutputTokens)
	}
	if len(event.ParseWarnings) == 0 {
		t.Fatal("expected string-encoded warnings")
	}
}

func TestParseLogLineTotalMismatch(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:02:00Z","model":"model-b","prompt_tokens":300,"completion_tokens":100,"total_tokens":450}`)
	event, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	if event.ReportedTotalTokens == nil || *event.ReportedTotalTokens != 450 {
		t.Fatalf("reported = %v, want 450", event.ReportedTotalTokens)
	}
	if event.CalculatedTotalTokens != 400 {
		t.Fatalf("calculated = %d, want 400", event.CalculatedTotalTokens)
	}
	if !event.TotalTokensMismatch {
		t.Fatal("expected mismatch = true")
	}
}

func TestParseLogLineInvalidTimestamp(t *testing.T) {
	line := []byte(`{"timestamp":"invalid-date","model":"model-a","prompt_tokens":100,"completion_tokens":50,"total_tokens":150}`)
	if _, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow); errParse == nil {
		t.Fatal("expected error for invalid timestamp")
	}
}

func TestParseLogLineEmptyModel(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:05:00Z","model":"","prompt_tokens":100,"completion_tokens":50,"total_tokens":150}`)
	event, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	if event.Model != "(unknown)" {
		t.Fatalf("model = %q, want (unknown)", event.Model)
	}
	if len(event.ParseWarnings) == 0 {
		t.Fatal("expected empty-model warning")
	}
}

func TestParseLogLineNegativeTokens(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:06:00Z","model":"model-a","prompt_tokens":-1,"completion_tokens":50,"total_tokens":49}`)
	if _, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow); errParse == nil {
		t.Fatal("expected error for negative tokens")
	}
}

func TestParseLogLineInvalidJSON(t *testing.T) {
	if _, errParse := parseLogLine([]byte(`{"timestamp":`), "f", 0, defaultMaxTokenValue, testNow); errParse == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestParseLogLineNaNRejected(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":"NaN","completion_tokens":50,"total_tokens":50}`)
	if _, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow); errParse == nil {
		t.Fatal("expected error for NaN")
	}
}

func TestParseLogLineMissingTotalUsesCalculated(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5}`)
	event, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	if event.ReportedTotalTokens != nil {
		t.Fatal("expected nil reported total")
	}
	if event.CalculatedTotalTokens != 15 {
		t.Fatalf("calculated = %d, want 15", event.CalculatedTotalTokens)
	}
}

func TestParseLogLineHugeTokenWarning(t *testing.T) {
	line := []byte(`{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":999999999999,"completion_tokens":5,"total_tokens":999999999999}`)
	event, errParse := parseLogLine(line, "f", 0, defaultMaxTokenValue, testNow)
	if errParse != nil {
		t.Fatalf("parseLogLine() error = %v", errParse)
	}
	found := false
	for _, w := range event.ParseWarnings {
		if len(w) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("expected max-token-value warning")
	}
}

func TestFingerprintDistinguishesOffset(t *testing.T) {
	secret := []byte("test-secret")
	base := usageEvent{Timestamp: "2026-07-23T01:00:00Z", Model: "m", InputTokens: 1, OutputTokens: 2}
	a := base
	a.SourceOffset = 0
	b := base
	b.SourceOffset = 100
	if eventFingerprint(secret, a, "id1") == eventFingerprint(secret, b, "id1") {
		t.Fatal("fingerprints must differ for different offsets")
	}
	if eventFingerprint(secret, a, "id1") != eventFingerprint(secret, a, "id1") {
		t.Fatal("fingerprint must be deterministic")
	}
	if eventFingerprint(secret, a, "id1") == eventFingerprint(secret, a, "id2") {
		t.Fatal("fingerprints must differ for different file identities")
	}
}
