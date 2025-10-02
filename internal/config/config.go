package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config represents top-level application configuration.
type Config struct {
	Logging LoggingConfig `yaml:"log"`
}

// LoggingConfig contains logger settings.
type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
	Path   string `yaml:"path"`
}

// DefaultConfigPath returns the default config location.
func DefaultConfigPath() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get user home dir: %w", err)
	}
	return filepath.Join(homeDir, ".config", "mailhako-desk", "config.yaml"), nil
}

// Load reads configuration from the given path.
func Load(path string) (Config, error) {
	cfg := defaultConfig()

	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, fmt.Errorf("config file not found: %w", err)
		}
		return cfg, fmt.Errorf("open config file: %w", err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)

	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("decode config: %w", err)
	}

	if err := cfg.validate(); err != nil {
		return cfg, fmt.Errorf("validate config: %w", err)
	}

	return cfg, nil
}

func defaultConfig() Config {
	return Config{
		Logging: LoggingConfig{
			Level:  "warn",
			Format: "text",
		},
	}
}

func (c Config) validate() error {
	return c.Logging.validate()
}

func (l LoggingConfig) validate() error {
	switch l.Level {
	case "debug", "info", "warn", "error", "":
		// ok
	default:
		return fmt.Errorf("unknown log level: %s", l.Level)
	}

	switch l.Format {
	case "text", "json", "":
	default:
		return fmt.Errorf("unknown log format: %s", l.Format)
	}

	return nil
}
