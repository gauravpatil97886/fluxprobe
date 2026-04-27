// Package logging configures the application-wide structured logger.
//
// FluxProbe runs a TUI on stdout/stderr most of the time, so logs are written
// to a file by default ($XDG_STATE_HOME/fluxprobe/fluxprobe.log, falling back
// to $HOME/.fluxprobe/fluxprobe.log, then the system temp dir). Operators can
// override the path with FLUXPROBE_LOG and the level with FLUXPROBE_LOG_LEVEL
// (debug|info|warn|error).
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	mu     sync.Mutex
	sink   io.WriteCloser
	logger = slog.New(slog.NewTextHandler(io.Discard, nil))
)

// Init opens the log file and installs the logger as the slog default.
// Returns the resolved log path (for diagnostics) or an error if the sink
// could not be created.
func Init() (string, error) {
	mu.Lock()
	defer mu.Unlock()

	path, err := resolvePath()
	if err != nil {
		return "", fmt.Errorf("resolve log path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create log dir %q: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", fmt.Errorf("open log file %q: %w", path, err)
	}

	level := parseLevel(os.Getenv("FLUXPROBE_LOG_LEVEL"))
	handler := slog.NewTextHandler(f, &slog.HandlerOptions{
		Level:     level,
		AddSource: level == slog.LevelDebug,
	})
	sink = f
	logger = slog.New(handler).With("app", "fluxprobe")
	slog.SetDefault(logger)
	logger.Info("logger initialized", "path", path, "level", level.String())
	return path, nil
}

// Close flushes the underlying sink. Safe to call multiple times.
func Close() {
	mu.Lock()
	defer mu.Unlock()
	if sink != nil {
		_ = sink.Close()
		sink = nil
	}
}

// L returns the package logger. Always non-nil; before Init it is a no-op.
func L() *slog.Logger { return logger }

// With returns a child logger with the given attrs. Convenience around L().With.
func With(args ...any) *slog.Logger { return logger.With(args...) }

func resolvePath() (string, error) {
	if p := os.Getenv("FLUXPROBE_LOG"); p != "" {
		return p, nil
	}
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "fluxprobe", "fluxprobe.log"), nil
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".fluxprobe", "fluxprobe.log"), nil
	}
	return filepath.Join(os.TempDir(), "fluxprobe.log"), nil
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error", "err":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
