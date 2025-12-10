package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"
	"gopkg.in/yaml.v3"
)

// Config represents top-level application configuration.
type Config struct {
	Logging  LoggingConfig  `yaml:"log"`
	Gmail    GmailConfig    `yaml:"gmail"`
	Outlook  OutlookConfig  `yaml:"outlook"`
	Database DatabaseConfig `yaml:"database"`
	Storage  StorageConfig  `yaml:"storage"`
	IMAP     IMAPConfig     `yaml:"imap"`
	Fetch    FetchConfig    `yaml:"fetch"`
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

	if err := cfg.applyDefaults(); err != nil {
		return cfg, fmt.Errorf("apply defaults: %w", err)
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
		Gmail: GmailConfig{
			Scopes: []string{
				"https://mail.google.com/",
				"https://www.googleapis.com/auth/gmail.readonly",
			},
		},
		Outlook: OutlookConfig{
			Scopes: []string{
				"openid",
				"offline_access",
				"https://outlook.office.com/IMAP.AccessAsUser.All",
			},
		},
		Fetch: FetchConfig{
			MarkAsRead: true,
		},
	}
}

func (c Config) validate() error {
	if err := c.Logging.validate(); err != nil {
		return err
	}
	if err := c.Gmail.validate(); err != nil {
		return err
	}
	if err := c.Database.validate(); err != nil {
		return err
	}
	if err := c.Storage.validate(); err != nil {
		return err
	}
	if err := c.IMAP.validate(); err != nil {
		return err
	}
	return c.Outlook.validate()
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

// GmailConfig contains OAuth client settings for Gmail integration.
type GmailConfig struct {
	ClientID        string   `yaml:"clientId"`
	ClientSecret    string   `yaml:"clientSecret"`
	RedirectURI     string   `yaml:"redirectUri"`
	Scopes          []string `yaml:"scopes"`
	CredentialsPath string   `yaml:"credentialsPath"`
	Account         string   `yaml:"account"`
}

func (g GmailConfig) validate() error {
	if g.ClientID == "" {
		return fmt.Errorf("gmail.clientId must not be empty")
	}
	if g.ClientSecret == "" {
		return fmt.Errorf("gmail.clientSecret must not be empty")
	}
	if g.RedirectURI == "" {
		return fmt.Errorf("gmail.redirectUri must not be empty")
	}
	for i, scope := range g.Scopes {
		if scope == "" {
			return fmt.Errorf("gmail.scopes[%d] must not be empty", i)
		}
	}
	return nil
}

// DatabaseConfig holds SQLite storage settings.
type DatabaseConfig struct {
	Path string `yaml:"path"`
}

func (d *DatabaseConfig) applyDefaults() error {
	if d.Path != "" {
		return nil
	}
	path, err := defaultDatabasePath()
	if err != nil {
		return err
	}
	d.Path = path
	return nil
}

func (d DatabaseConfig) validate() error {
	if strings.TrimSpace(d.Path) == "" {
		return fmt.Errorf("database.path must not be empty")
	}
	return nil
}

// StorageConfig describes where message bodies are stored.
type StorageConfig struct {
	BaseDir string `yaml:"baseDir"`
}

func (s *StorageConfig) applyDefaults() error {
	if s.BaseDir != "" {
		return nil
	}
	base, err := storage.DefaultBaseDir()
	if err != nil {
		return err
	}
	s.BaseDir = base
	return nil
}

func (s StorageConfig) validate() error {
	if strings.TrimSpace(s.BaseDir) == "" {
		return fmt.Errorf("storage.baseDir must not be empty")
	}
	return nil
}

func (c *Config) applyDefaults() error {
	if c.Gmail.Account == "" {
		c.Gmail.Account = "gmail"
	}
	if err := c.Fetch.applyDefaults(); err != nil {
		return fmt.Errorf("fetch: %w", err)
	}
	if err := c.Outlook.applyDefaults(); err != nil {
		return fmt.Errorf("outlook: %w", err)
	}
	if err := c.Database.applyDefaults(); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if err := c.Storage.applyDefaults(); err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	if err := c.IMAP.applyDefaults(); err != nil {
		return fmt.Errorf("imap: %w", err)
	}
	return nil
}

// FetchConfig describes general fetch behavior.
type FetchConfig struct {
	MarkAsRead bool `yaml:"markAsRead"`
}

func (f *FetchConfig) applyDefaults() error {
	if f == nil {
		return nil
	}
	// defaults are handled via defaultConfig; nothing else required for now.
	return nil
}

func defaultDatabasePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "mailhako-desk", "emails.sqlite"), nil
}

// DefaultOutlookCredentialsPath returns the default location for Outlook credentials.
func DefaultOutlookCredentialsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return filepath.Join(home, ".config", "mailhako-desk", "outlook_credentials.json"), nil
}

// OutlookConfig contains settings for Outlook integration.
type OutlookConfig struct {
	Enabled         bool     `yaml:"enabled"`
	ClientID        string   `yaml:"clientId"`
	ClientSecret    string   `yaml:"clientSecret"`
	TenantID        string   `yaml:"tenantId"`
	RedirectURI     string   `yaml:"redirectUri"`
	Scopes          []string `yaml:"scopes"`
	CredentialsPath string   `yaml:"credentialsPath"`
	Account         string   `yaml:"account"`
}

func (o *OutlookConfig) applyDefaults() error {
	if o == nil || !o.Enabled {
		return nil
	}
	if o.Account == "" {
		o.Account = "outlook"
	}
	if len(o.Scopes) == 0 {
		o.Scopes = []string{
			"openid",
			"offline_access",
			"https://outlook.office.com/IMAP.AccessAsUser.All",
		}
	}
	if strings.TrimSpace(o.CredentialsPath) == "" {
		path, err := DefaultOutlookCredentialsPath()
		if err != nil {
			return err
		}
		o.CredentialsPath = path
	}
	return nil
}

func (o OutlookConfig) validate() error {
	if !o.Enabled {
		return nil
	}
	if strings.TrimSpace(o.ClientID) == "" {
		return fmt.Errorf("outlook.clientId must not be empty")
	}
	if strings.TrimSpace(o.ClientSecret) == "" {
		return fmt.Errorf("outlook.clientSecret must not be empty")
	}
	if strings.TrimSpace(o.TenantID) == "" {
		return fmt.Errorf("outlook.tenantId must not be empty")
	}
	if strings.TrimSpace(o.RedirectURI) == "" {
		return fmt.Errorf("outlook.redirectUri must not be empty")
	}
	if len(o.Scopes) == 0 {
		return fmt.Errorf("outlook.scopes must not be empty")
	}
	for i, scope := range o.Scopes {
		if strings.TrimSpace(scope) == "" {
			return fmt.Errorf("outlook.scopes[%d] must not be empty", i)
		}
	}
	if strings.TrimSpace(o.CredentialsPath) == "" {
		return fmt.Errorf("outlook.credentialsPath must not be empty")
	}
	if strings.TrimSpace(o.Account) == "" {
		return fmt.Errorf("outlook.account must not be empty")
	}
	return nil
}

// IMAPConfig contains connection parameters for an IMAP mailbox.
type IMAPConfig struct {
	Server                string          `yaml:"server"`
	Port                  int             `yaml:"port"`
	UseTLS                bool            `yaml:"useTLS"`
	Username              string          `yaml:"username"`
	Password              string          `yaml:"password"`
	Mailbox               string          `yaml:"mailbox"`
	TLSInsecureSkipVerify bool            `yaml:"tlsInsecureSkipVerify"`
	OAuth2                IMAPOAuthConfig `yaml:"oauth2"`
}

func (i IMAPConfig) Enabled() bool {
	return strings.TrimSpace(i.Server) != ""
}

func (i *IMAPConfig) applyDefaults() error {
	if !i.Enabled() {
		return nil
	}
	if i.Mailbox == "" {
		i.Mailbox = "INBOX"
	}
	if i.Port == 0 {
		if i.UseTLS {
			i.Port = 993
		} else {
			i.Port = 143
		}
	}
	if err := i.OAuth2.applyDefaults(); err != nil {
		return err
	}
	return nil
}

func (i IMAPConfig) validate() error {
	if !i.Enabled() {
		return nil
	}
	if i.Port <= 0 || i.Port > 65535 {
		return fmt.Errorf("imap.port must be between 1 and 65535")
	}
	if strings.TrimSpace(i.Username) == "" {
		return fmt.Errorf("imap.username must not be empty")
	}
	if i.OAuth2.Enabled() {
		if err := i.OAuth2.validate(); err != nil {
			return err
		}
	} else if strings.TrimSpace(i.Password) == "" {
		return fmt.Errorf("imap.password must not be empty when oauth2 is disabled")
	}
	return nil
}

type IMAPOAuthConfig struct {
	ClientID     string `yaml:"clientId"`
	ClientSecret string `yaml:"clientSecret"`
	TokenURL     string `yaml:"tokenURL"`
	RefreshToken string `yaml:"refreshToken"`
}

func (o IMAPOAuthConfig) Enabled() bool {
	return strings.TrimSpace(o.RefreshToken) != ""
}

func (o *IMAPOAuthConfig) applyDefaults() error {
	if !o.Enabled() {
		return nil
	}
	if o.TokenURL == "" {
		o.TokenURL = "https://oauth2.googleapis.com/token"
	}
	return nil
}

func (o IMAPOAuthConfig) validate() error {
	if !o.Enabled() {
		return nil
	}
	if strings.TrimSpace(o.ClientID) == "" {
		return fmt.Errorf("imap.oauth2.clientId must not be empty")
	}
	if strings.TrimSpace(o.ClientSecret) == "" {
		return fmt.Errorf("imap.oauth2.clientSecret must not be empty")
	}
	if strings.TrimSpace(o.RefreshToken) == "" {
		return fmt.Errorf("imap.oauth2.refreshToken must not be empty")
	}
	if strings.TrimSpace(o.TokenURL) == "" {
		return fmt.Errorf("imap.oauth2.tokenURL must not be empty")
	}
	return nil
}
