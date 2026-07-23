package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultLogPath          = "logs/access.log"
	defaultDatabasePath     = "data/stats.db"
	defaultRetentionDays    = 365
	defaultPollIntervalSecs = 10
	defaultMaxTokenValue    = 100_000_000
)

// pluginConfig mirrors plugins.configs.usage-statistics in config.yaml.
type pluginConfig struct {
	Enabled                bool   `yaml:"enabled"`
	Priority               int    `yaml:"priority"`
	LogPath                string `yaml:"log-path"`
	DatabasePath           string `yaml:"database-path"`
	RetentionDays          int    `yaml:"retention-days"`
	AggregateRetentionDays int    `yaml:"aggregate-retention-days"`
	PollIntervalSeconds    int    `yaml:"poll-interval-seconds"`
	WriteAccessLog         *bool  `yaml:"write-access-log"`
	MaxTokenValue          int64  `yaml:"max-token-value"`

	// resolved absolute paths (not from YAML)
	resolvedLogPath string `yaml:"-"`
	resolvedDBPath  string `yaml:"-"`
	installRoot     string `yaml:"-"`
}

func (c pluginConfig) writeAccessLog() bool {
	if c.WriteAccessLog == nil {
		return true
	}
	return *c.WriteAccessLog
}

func (c pluginConfig) aggregateRetentionDays() int {
	if c.AggregateRetentionDays <= 0 {
		return c.RetentionDays
	}
	return c.AggregateRetentionDays
}

func parseConfig(raw []byte) (pluginConfig, error) {
	cfg := pluginConfig{
		LogPath:             defaultLogPath,
		DatabasePath:        defaultDatabasePath,
		RetentionDays:       defaultRetentionDays,
		PollIntervalSeconds: defaultPollIntervalSecs,
		MaxTokenValue:       defaultMaxTokenValue,
	}
	if len(raw) > 0 {
		if errUnmarshal := yaml.Unmarshal(raw, &cfg); errUnmarshal != nil {
			return pluginConfig{}, fmt.Errorf("parse plugin config: %w", errUnmarshal)
		}
	}
	cfg.LogPath = strings.TrimSpace(cfg.LogPath)
	if cfg.LogPath == "" {
		cfg.LogPath = defaultLogPath
	}
	cfg.DatabasePath = strings.TrimSpace(cfg.DatabasePath)
	if cfg.DatabasePath == "" {
		cfg.DatabasePath = defaultDatabasePath
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = defaultRetentionDays
	}
	if cfg.PollIntervalSeconds <= 0 {
		cfg.PollIntervalSeconds = defaultPollIntervalSecs
	}
	if cfg.MaxTokenValue <= 0 {
		cfg.MaxTokenValue = defaultMaxTokenValue
	}

	root := installRoot()
	cfg.installRoot = root
	var errResolve error
	cfg.resolvedLogPath, errResolve = resolveUnderRoot(root, cfg.LogPath)
	if errResolve != nil {
		return pluginConfig{}, fmt.Errorf("log-path: %w", errResolve)
	}
	cfg.resolvedDBPath, errResolve = resolveUnderRoot(root, cfg.DatabasePath)
	if errResolve != nil {
		return pluginConfig{}, fmt.Errorf("database-path: %w", errResolve)
	}
	return cfg, nil
}

// installRoot resolves the CLIProxyAPI install root: the directory of the
// running executable. In Docker this is /CLIProxyAPI. Falls back to the
// current working directory. The result never depends on transient CWD when
// the executable path is available.
func installRoot() string {
	if exe, errExe := os.Executable(); errExe == nil {
		if resolved, errSymlink := filepath.EvalSymlinks(exe); errSymlink == nil {
			exe = resolved
		}
		return filepath.Dir(exe)
	}
	if wd, errWd := os.Getwd(); errWd == nil {
		return wd
	}
	return "."
}

// resolveUnderRoot resolves path relative to root. Absolute paths are used
// as-is. Relative paths must stay inside root (no traversal escape).
func resolveUnderRoot(root, path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	joined := filepath.Clean(filepath.Join(root, path))
	cleanRoot := filepath.Clean(root)
	rel, errRel := filepath.Rel(cleanRoot, joined)
	if errRel != nil {
		return "", errRel
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the install root", path)
	}
	return joined, nil
}

// ensureParentDir creates the parent directory of path with 0o755 and checks
// it is writable.
func ensureParentDir(path string) error {
	dir := filepath.Dir(path)
	if errMkdir := os.MkdirAll(dir, 0o755); errMkdir != nil {
		return fmt.Errorf("create directory %s: %w", dir, errMkdir)
	}
	probe, errProbe := os.CreateTemp(dir, ".usage-statistics-probe-*")
	if errProbe != nil {
		return fmt.Errorf("directory %s is not writable: %w", dir, errProbe)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}
