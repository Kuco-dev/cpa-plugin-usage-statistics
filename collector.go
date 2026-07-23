package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"time"
)

const maxLogLineBytes = 1 << 20 // reject pathological single lines > 1 MiB

// collectOnce reads new bytes from the access log, parses complete lines,
// prices and stores events, and persists collector state. Safe to call
// repeatedly; resumes from the stored offset and survives restarts, log
// rotation, and truncation.
func (svc *usageService) collectOnce(now time.Time) error {
	state, errState := svc.db.loadCollectorState(svc.cfg.resolvedLogPath)
	if errState != nil {
		return fmt.Errorf("load collector state: %w", errState)
	}

	info, errStat := os.Stat(svc.cfg.resolvedLogPath)
	if errStat != nil {
		if os.IsNotExist(errStat) {
			// Not an error: log file simply does not exist yet.
			state.LastError = ""
			state.LastSuccessAt = now.UTC().Format(time.RFC3339)
			return svc.db.saveCollectorState(state)
		}
		return fmt.Errorf("stat log file: %w", errStat)
	}

	identity := fileIdentity(info)
	size := info.Size()

	// Detect rotation (identity changed) or truncation (file shrank).
	if state.FileIdentity != "" && state.FileIdentity != identity {
		state.LastOffset = 0
		state.PartialLine = ""
	} else if size < state.LastOffset {
		state.LastOffset = 0
		state.PartialLine = ""
	}
	state.FileIdentity = identity
	state.LastSize = size

	if size == state.LastOffset {
		state.LastError = ""
		state.LastSuccessAt = now.UTC().Format(time.RFC3339)
		return svc.db.saveCollectorState(state)
	}

	file, errOpen := os.Open(svc.cfg.resolvedLogPath)
	if errOpen != nil {
		return fmt.Errorf("open log file: %w", errOpen)
	}
	defer func() { _ = file.Close() }()

	if _, errSeek := file.Seek(state.LastOffset, io.SeekStart); errSeek != nil {
		return fmt.Errorf("seek log file: %w", errSeek)
	}

	chunk, errRead := io.ReadAll(io.LimitReader(file, 64<<20))
	if errRead != nil {
		return fmt.Errorf("read log file: %w", errRead)
	}

	buf := append([]byte(state.PartialLine), chunk...)
	partialStartOffset := state.LastOffset - int64(len(state.PartialLine))

	var events []usageEvent
	var fingerprints []string
	consumed := 0
	for {
		newlineIndex := bytes.IndexByte(buf[consumed:], '\n')
		if newlineIndex < 0 {
			break
		}
		lineStart := consumed
		line := bytes.TrimRight(buf[consumed:consumed+newlineIndex], "\r")
		consumed += newlineIndex + 1

		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		lineOffset := partialStartOffset + int64(lineStart)
		if len(trimmed) > maxLogLineBytes {
			svc.db.recordParserError(svc.cfg.resolvedLogPath, lineOffset, "line exceeds maximum length")
			continue
		}
		event, errParse := parseLogLine(trimmed, svc.cfg.resolvedLogPath, lineOffset, svc.cfg.MaxTokenValue, now)
		if errParse != nil {
			svc.db.recordParserError(svc.cfg.resolvedLogPath, lineOffset, errParse.Error())
			continue
		}
		events = append(events, event)
		fingerprints = append(fingerprints, eventFingerprint(svc.secret, event, identity))
	}

	remainder := buf[consumed:]
	if len(remainder) > maxLogLineBytes {
		// Give up on a pathological unterminated line; skip it.
		svc.db.recordParserError(svc.cfg.resolvedLogPath, partialStartOffset+int64(consumed), "unterminated line exceeds maximum length; skipped")
		remainder = nil
	}

	if len(events) > 0 {
		costs, ruleIDs, ruleVersions := svc.priceEvents(events)
		if _, errInsert := svc.db.insertEvents(events, fingerprints, identity, costs, ruleIDs, ruleVersions); errInsert != nil {
			return fmt.Errorf("insert events: %w", errInsert)
		}
		state.LastEventTimestamp = events[len(events)-1].Timestamp
	}

	state.LastOffset = partialStartOffset + int64(consumed) + int64(len(remainder))
	state.PartialLine = string(remainder)
	state.LastError = ""
	state.LastSuccessAt = now.UTC().Format(time.RFC3339)
	return svc.db.saveCollectorState(state)
}

// fileIdentity builds a stable identity string for rotation detection.
// It intentionally excludes size and offset. Uses inode when available
// (see collector_unix.go / collector_windows.go).
func fileIdentity(info os.FileInfo) string {
	if id := sysFileIdentity(info); id != "" {
		return id
	}
	// Fallback: creation-independent identity from name + mod time of the
	// first observation is unreliable; use name only as last resort.
	return "name:" + info.Name()
}

// priceEvents computes estimated USD cost per event with the currently
// active pricing rules. Models without a rule are auto-registered from the
// built-in pricing table when a match exists; otherwise the event gets nil
// cost.
func (svc *usageService) priceEvents(events []usageEvent) ([]*float64, []*int64, []*int64) {
	costs := make([]*float64, len(events))
	ruleIDs := make([]*int64, len(events))
	ruleVersions := make([]*int64, len(events))

	rules, errRules := svc.db.activePricingRules()
	if errRules != nil {
		return costs, ruleIDs, ruleVersions
	}
	for i, event := range events {
		rule, ok := rules[event.Model]
		if !ok {
			// Auto-register a default price for known models so costs work
			// without manual configuration. Manual rules always win because
			// this path only runs when no active rule exists.
			builtin, found := lookupBuiltinPricing(event.Model)
			if !found {
				continue
			}
			created, errUpsert := svc.db.upsertPricingRule(event.Model, builtin.Input, builtin.Output)
			if errUpsert != nil {
				continue
			}
			rules[event.Model] = created
			rule = created
			// Also price any previously stored events of this model that
			// were collected before the default price was registered.
			_, _ = svc.fillUnpricedCosts(event.Model, created)
		}
		cost := computeCostUSD(event.InputTokens, event.OutputTokens, rule)
		costs[i] = &cost
		id := rule.ID
		version := rule.Version
		ruleIDs[i] = &id
		ruleVersions[i] = &version
	}
	return costs, ruleIDs, ruleVersions
}
