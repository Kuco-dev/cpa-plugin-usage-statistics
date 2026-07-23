package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v7/sdk/pluginapi"
)

// usageService owns the SQLite store, the incremental collector loop, the
// daily retention job, and the access-log writer fed by usage.handle.
type usageService struct {
	cfg    pluginConfig
	db     *store
	secret []byte

	startupError string

	logWriteMu sync.Mutex

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

func startService(cfg pluginConfig) (*usageService, error) {
	db, errOpen := openStore(cfg.resolvedDBPath)
	if errOpen != nil {
		return nil, fmt.Errorf("open stats database: %w", errOpen)
	}
	secret, errSecret := db.collectorSecret()
	if errSecret != nil {
		db.close()
		return nil, fmt.Errorf("load collector secret: %w", errSecret)
	}

	svc := &usageService{
		cfg:    cfg,
		db:     db,
		secret: secret,
		stopCh: make(chan struct{}),
	}

	svc.wg.Add(1)
	go svc.run()
	return svc, nil
}

// failedService keeps a service placeholder that only reports the startup
// error through the health endpoint.
func failedService(cfg pluginConfig, errStart error) *usageService {
	return &usageService{cfg: cfg, startupError: errStart.Error(), stopCh: make(chan struct{})}
}

func (svc *usageService) healthy() bool {
	return svc != nil && svc.db != nil && svc.startupError == ""
}

func (svc *usageService) stop() {
	if svc == nil {
		return
	}
	svc.stopOnce.Do(func() { close(svc.stopCh) })
	svc.wg.Wait()
	if svc.db != nil {
		svc.db.close()
	}
}

func (svc *usageService) run() {
	defer svc.wg.Done()

	// Initial collection and retention check on startup.
	svc.safeCollect()
	svc.maybeCleanup(time.Now())

	interval := time.Duration(svc.cfg.PollIntervalSeconds) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	cleanupTicker := time.NewTicker(1 * time.Hour)
	defer cleanupTicker.Stop()

	for {
		select {
		case <-svc.stopCh:
			return
		case <-ticker.C:
			svc.safeCollect()
		case <-cleanupTicker.C:
			svc.maybeCleanup(time.Now())
		}
	}
}

func (svc *usageService) safeCollect() {
	if errCollect := svc.collectOnce(time.Now()); errCollect != nil {
		state, errState := svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
		if errState == nil {
			state.LastError = errCollect.Error()
			_ = svc.db.saveCollectorState(state)
		}
	}
}

// maybeCleanup runs the retention job at most once per 24 hours. Retention
// changes never delete data immediately; deletion happens only here.
func (svc *usageService) maybeCleanup(now time.Time) {
	lastAt, _ := svc.db.lastCleanup()
	if lastAt != "" {
		if parsed, errParse := time.Parse(time.RFC3339, lastAt); errParse == nil {
			if now.UTC().Sub(parsed) < 24*time.Hour {
				return
			}
		}
	}
	_, _ = svc.db.runCleanup(svc.cfg.RetentionDays, svc.cfg.aggregateRetentionDays(), now)
}

// ---- usage.handle → access.log writer ----

// accessLogLine is the exact confirmed 5-field access.log schema.
type accessLogLine struct {
	Timestamp        string `json:"timestamp"`
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
}

// handleUsageRecord receives a pluginapi.UsageRecord from the host and, when
// write-access-log is enabled, appends one JSONL line to the access log. The
// collector then ingests it through the single normal path, so there is no
// double counting and no second write path into SQLite.
func handleUsageRecord(raw []byte) {
	svc := currentService()
	if svc == nil || !svc.healthy() || !svc.cfg.writeAccessLog() {
		return
	}
	var record pluginapi.UsageRecord
	if errUnmarshal := json.Unmarshal(raw, &record); errUnmarshal != nil {
		return
	}
	if record.Failed || record.Model == "" {
		return
	}
	if record.Detail.InputTokens == 0 && record.Detail.OutputTokens == 0 && record.Detail.TotalTokens == 0 {
		return
	}
	requestedAt := record.RequestedAt
	if requestedAt.IsZero() {
		requestedAt = time.Now()
	}
	total := record.Detail.TotalTokens
	if total == 0 {
		total = record.Detail.InputTokens + record.Detail.OutputTokens
	}
	line := accessLogLine{
		Timestamp:        requestedAt.UTC().Format(time.RFC3339),
		Model:            record.Model,
		PromptTokens:     record.Detail.InputTokens,
		CompletionTokens: record.Detail.OutputTokens,
		TotalTokens:      total,
	}
	svc.appendAccessLog(line)
}

func (svc *usageService) appendAccessLog(line accessLogLine) {
	raw, errMarshal := json.Marshal(line)
	if errMarshal != nil {
		return
	}
	svc.logWriteMu.Lock()
	defer svc.logWriteMu.Unlock()
	if errDir := ensureParentDir(svc.cfg.resolvedLogPath); errDir != nil {
		return
	}
	file, errOpen := os.OpenFile(svc.cfg.resolvedLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if errOpen != nil {
		return
	}
	defer func() { _ = file.Close() }()
	_, _ = file.Write(append(raw, '\n'))
}
