package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
)

func TestNewLogger_Text(t *testing.T) {
	cfg := config.LoggingConfig{Level: "info", Format: "text"}
	logger, err := NewLogger(cfg)
	if err != nil {
		t.Fatalf("NewLogger returned error: %v", err)
	}
	if logger == nil {
		t.Fatal("expected logger but got nil")
	}
}

func TestNewLogger_JSONFile(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "app.log")

	cfg := config.LoggingConfig{Level: "debug", Format: "json", Path: logPath}
	logger, err := NewLogger(cfg)
	if err != nil {
		t.Fatalf("NewLogger returned error: %v", err)
	}
	if logger == nil {
		t.Fatal("expected logger but got nil")
	}

	logger.Info("test message")

	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("expected log file to exist: %v", err)
	}
}

func TestNewLogger_InvalidLevel(t *testing.T) {
	cfg := config.LoggingConfig{Level: "verbose"}
	if _, err := NewLogger(cfg); err == nil {
		t.Fatal("expected error for invalid level")
	}
}

func TestCloseNilHandler(t *testing.T) {
	if err := Close(nil); err != nil {
		t.Fatalf("expected no error but got %v", err)
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"":      slog.LevelInfo,
		"info":  slog.LevelInfo,
		"debug": slog.LevelDebug,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}

	for input, expected := range cases {
		level, err := parseLevel(input)
		if err != nil {
			t.Fatalf("parseLevel(%q) returned error: %v", input, err)
		}
		if level != expected {
			t.Fatalf("parseLevel(%q) = %v, want %v", input, level, expected)
		}
	}

	if _, err := parseLevel("verbose"); err == nil {
		t.Fatal("expected error for invalid level")
	}
}
