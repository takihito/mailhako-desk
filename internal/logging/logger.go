package logging

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
)

// NewLogger builds a slog.Logger based on configuration and sets it as default.
func NewLogger(cfg config.LoggingConfig) (*slog.Logger, error) {
	handler, err := newHandler(cfg)
	if err != nil {
		return nil, err
	}

	logger := slog.New(handler)
	slog.SetDefault(logger)

	return logger, nil
}

func newHandler(cfg config.LoggingConfig) (slog.Handler, error) {
	level, err := parseLevel(cfg.Level)
	if err != nil {
		return nil, err
	}

	var levelVar slog.LevelVar
	levelVar.Set(level)
	opts := &slog.HandlerOptions{Level: &levelVar}

	output := os.Stderr
	if cfg.Path != "" {
		file, err := os.OpenFile(cfg.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open log file: %w", err)
		}
		output = file
	}

	switch strings.ToLower(cfg.Format) {
	case "", "text":
		return slog.NewTextHandler(output, opts), nil
	case "json":
		return slog.NewJSONHandler(output, opts), nil
	default:
		return nil, fmt.Errorf("unsupported log format: %s", cfg.Format)
	}
}

func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(value) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported log level: %s", value)
	}
}

// Close attempts to close the underlying file if necessary.
func Close(handler slog.Handler) error {
	if handler == nil {
		return nil
	}
	type unwrapper interface {
		Handler() slog.Handler
	}
	for {
		if uw, ok := handler.(unwrapper); ok {
			handler = uw.Handler()
			continue
		}
		break
	}
	type closer interface {
		Close() error
	}
	if c, ok := handler.(closer); ok {
		return c.Close()
	}
	return nil
}
