package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestService(t *testing.T) *usageService {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "access.log")
	dbPath := filepath.Join(dir, "stats.db")

	db, errOpen := openStore(dbPath)
	if errOpen != nil {
		t.Fatalf("openStore() error = %v", errOpen)
	}
	t.Cleanup(db.close)

	secret, errSecret := db.collectorSecret()
	if errSecret != nil {
		t.Fatalf("collectorSecret() error = %v", errSecret)
	}
	cfg := pluginConfig{
		Enabled:             true,
		LogPath:             "logs/access.log",
		DatabasePath:        "data/stats.db",
		RetentionDays:       365,
		PollIntervalSeconds: 10,
		MaxTokenValue:       defaultMaxTokenValue,
		resolvedLogPath:     logPath,
		resolvedDBPath:      dbPath,
	}
	return &usageService{cfg: cfg, db: db, secret: secret, stopCh: make(chan struct{})}
}

func writeLog(t *testing.T, svc *usageService, content string) {
	t.Helper()
	file, errOpen := os.OpenFile(svc.cfg.resolvedLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if errOpen != nil {
		t.Fatalf("open log: %v", errOpen)
	}
	defer func() { _ = file.Close() }()
	if _, errWrite := file.WriteString(content); errWrite != nil {
		t.Fatalf("write log: %v", errWrite)
	}
}

func countEvents(t *testing.T, svc *usageService) int64 {
	t.Helper()
	var count int64
	if errScan := svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events`).Scan(&count); errScan != nil {
		t.Fatalf("count events: %v", errScan)
	}
	return count
}

func TestCollectFixture(t *testing.T) {
	svc := newTestService(t)
	fixture, errRead := os.ReadFile(filepath.Join("testdata", "access_fixture.jsonl"))
	if errRead != nil {
		t.Fatalf("read fixture: %v", errRead)
	}
	writeLog(t, svc, string(fixture))

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}

	// 7 lines: 5 valid (incl. empty model), 2 rejected (invalid timestamp, negative tokens).
	if got := countEvents(t, svc); got != 5 {
		t.Fatalf("events = %d, want 5", got)
	}

	var parserErrors int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM parser_errors`).Scan(&parserErrors)
	if parserErrors != 2 {
		t.Fatalf("parser errors = %d, want 2", parserErrors)
	}

	var mismatches int64
	_ = svc.db.db.QueryRow(`SELECT COUNT(*) FROM usage_events WHERE total_tokens_mismatch = 1`).Scan(&mismatches)
	if mismatches != 1 {
		t.Fatalf("mismatches = %d, want 1 (450 vs 400)", mismatches)
	}
}

func TestCollectIncrementalNoDuplicates(t *testing.T) {
	svc := newTestService(t)
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`+"\n")

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("events = %d, want 1", got)
	}

	// Re-collect without new data: no duplicates.
	if errCollect := svc.collectOnce(testNow.Add(time.Minute)); errCollect != nil {
		t.Fatalf("collectOnce() second error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("events after re-collect = %d, want 1", got)
	}

	// Append one more line: only the new line is ingested.
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:01:00Z","model":"m","prompt_tokens":20,"completion_tokens":5,"total_tokens":25}`+"\n")
	if errCollect := svc.collectOnce(testNow.Add(2 * time.Minute)); errCollect != nil {
		t.Fatalf("collectOnce() third error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 2 {
		t.Fatalf("events after append = %d, want 2", got)
	}
}

func TestCollectIdenticalLinesAreDistinct(t *testing.T) {
	svc := newTestService(t)
	line := `{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}` + "\n"
	writeLog(t, svc, line+line)

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	// Two identical requests at different offsets must both be kept.
	if got := countEvents(t, svc); got != 2 {
		t.Fatalf("events = %d, want 2 (offset distinguishes)", got)
	}
}

func TestCollectPartialLineHeld(t *testing.T) {
	svc := newTestService(t)
	full := `{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`
	// Write a complete line and a truncated (no newline) second line.
	writeLog(t, svc, full+"\n"+full[:40])

	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 1 {
		t.Fatalf("events = %d, want 1 (partial line held)", got)
	}

	// Complete the second line; it must be ingested on the next run.
	writeLog(t, svc, full[40:]+"\n")
	if errCollect := svc.collectOnce(testNow.Add(time.Minute)); errCollect != nil {
		t.Fatalf("collectOnce() second error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 2 {
		t.Fatalf("events = %d, want 2 after completing partial line", got)
	}
}

func TestCollectTruncationResets(t *testing.T) {
	svc := newTestService(t)
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`+"\n")
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}

	// Truncate (rotation-like) and write a different line.
	if errTruncate := os.WriteFile(svc.cfg.resolvedLogPath, []byte(`{"timestamp":"2026-07-23T02:00:00Z","model":"m2","prompt_tokens":1,"completion_tokens":1,"total_tokens":2}`+"\n"), 0o644); errTruncate != nil {
		t.Fatalf("truncate: %v", errTruncate)
	}
	if errCollect := svc.collectOnce(testNow.Add(time.Hour)); errCollect != nil {
		t.Fatalf("collectOnce() after truncate error = %v", errCollect)
	}
	if got := countEvents(t, svc); got != 2 {
		t.Fatalf("events = %d, want 2 after truncation restart", got)
	}
}

func TestCollectMissingFileIsNotError(t *testing.T) {
	svc := newTestService(t)
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() with missing file error = %v", errCollect)
	}
}

func TestCollectorStatePersistsAcrossReopen(t *testing.T) {
	svc := newTestService(t)
	writeLog(t, svc, `{"timestamp":"2026-07-23T01:00:00Z","model":"m","prompt_tokens":10,"completion_tokens":5,"total_tokens":15}`+"\n")
	if errCollect := svc.collectOnce(testNow); errCollect != nil {
		t.Fatalf("collectOnce() error = %v", errCollect)
	}
	dbPath := svc.cfg.resolvedDBPath
	svc.db.close()

	// Simulate restart: reopen the same database.
	db2, errOpen := openStore(dbPath)
	if errOpen != nil {
		t.Fatalf("reopen store: %v", errOpen)
	}
	defer db2.close()
	secret2, _ := db2.collectorSecret()
	svc2 := &usageService{cfg: svc.cfg, db: db2, secret: secret2, stopCh: make(chan struct{})}

	if errCollect := svc2.collectOnce(testNow.Add(time.Minute)); errCollect != nil {
		t.Fatalf("collectOnce() after reopen error = %v", errCollect)
	}
	var count int64
	_ = db2.db.QueryRow(`SELECT COUNT(*) FROM usage_events`).Scan(&count)
	if count != 1 {
		t.Fatalf("events after restart = %d, want 1 (no re-ingest)", count)
	}
}
