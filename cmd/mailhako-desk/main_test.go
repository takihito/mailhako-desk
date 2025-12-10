package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
)

func TestParseAgo(t *testing.T) {
	maxDays := math.MaxInt64 / int64(24*time.Hour)
	overflowDays := strconv.FormatInt(maxDays+1, 10) + "d"

	tests := []struct {
		name    string
		input   string
		expect  time.Duration
		wantErr bool
	}{
		{"days", "3d", 72 * time.Hour, false},
		{"leading plus", "+3d", 72 * time.Hour, false},
		{"hours", "12h", 12 * time.Hour, false},
		{"minutes", "45m", 45 * time.Minute, false},
		{"uppercase", "2D", 48 * time.Hour, false},
		{"invalid unit", "10x", 0, true},
		{"invalid format", "d", 0, true},
		{"negative", "-1h", 0, true},
		{"overflow", "9223372036854775808d", 0, true},
		{"days overflow", overflowDays, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dur, err := parseAgo(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for input %q", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAgo(%q) returned error: %v", tt.input, err)
			}
			if dur != tt.expect {
				t.Fatalf("parseAgo(%q) = %v, want %v", tt.input, dur, tt.expect)
			}
		})
	}
}

func TestNormalizeArgs(t *testing.T) {
	args := []string{"--verbose", "pull", "-vv", "--config", "path"}
	expected := []string{"-v", "pull", "-v", "-v", "--config", "path"}

	got := normalizeArgs(args)
	if len(got) != len(expected) {
		t.Fatalf("normalized args length mismatch: got %v want %v", got, expected)
	}
	for i := range expected {
		if got[i] != expected[i] {
			t.Fatalf("normalized args[%d] = %q, want %q", i, got[i], expected[i])
		}
	}
}

func TestDecodeBodyPlain(t *testing.T) {
	raw := []byte("Content-Type: text/plain; charset=\"UTF-8\"\r\n\r\nこんにちは")
	got := decodeBody(database.Email{}, raw)
	if string(got) != "こんにちは" {
		t.Fatalf("decodeBody plain = %q", string(got))
	}
}

func TestDecodeBodyQuotedPrintableISO2022JP(t *testing.T) {
	raw := []byte("Content-Type: text/plain; charset=\"ISO-2022-JP\"\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n=1B$B$3$s$K$A$O=1B(B")
	got := decodeBody(database.Email{}, raw)
	if string(got) != "こんにちは" {
		t.Fatalf("decodeBody quoted-printable iso-2022-jp = %q", string(got))
	}
}

func TestDecodeBodyBase64(t *testing.T) {
	raw := []byte("Content-Type: text/plain; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n44GT44KT44Gr44Gh44Gv")
	got := decodeBody(database.Email{}, raw)
	if string(got) != "こんにちは" {
		t.Fatalf("decodeBody base64 = %q", string(got))
	}
}

func TestDecodeBodyBase64WithNewlines(t *testing.T) {
	raw := []byte("Content-Type: text/plain; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n44GT44KT\r\n44Gr44Gh44Gv\r\n")
	got := decodeBody(database.Email{}, raw)
	if string(got) != "こんにちは" {
		t.Fatalf("decodeBody base64 with newlines = %q", string(got))
	}
}

func TestDecodeBodyHTML(t *testing.T) {
	raw := []byte("Content-Type: text/html; charset=\"UTF-8\"\r\n\r\n<html><body><p>Hello<br>世界</p></body></html>")
	got := decodeBody(database.Email{}, raw)
	if string(got) != "Hello\n世界" {
		t.Fatalf("decodeBody html = %q", string(got))
	}
}

func TestViewCmdRawRequiresIdentifier(t *testing.T) {
	t.Helper()

	env := environment{
		cfg: config.Config{
			Database: config.DatabaseConfig{Path: ":memory:"},
			Storage:  config.StorageConfig{BaseDir: t.TempDir()},
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	cmd := ViewCmd{Raw: true}
	err := cmd.Run(&CmdContext{Context: context.Background(), Env: env})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	var cmdErr *commandError
	if !errors.As(err, &cmdErr) {
		t.Fatalf("expected commandError, got %v", err)
	}
	if cmdErr.code != "INVALID_ARGUMENT" {
		t.Fatalf("expected INVALID_ARGUMENT, got %s", cmdErr.code)
	}
}

func TestLogoutCmdRemovesCredentialsFile(t *testing.T) {
	t.Helper()

	tempDir := t.TempDir()
	credPath := filepath.Join(tempDir, "credentials.json")
	if err := os.WriteFile(credPath, []byte("token"), 0o600); err != nil {
		t.Fatalf("failed to create credentials file: %v", err)
	}

	env := environment{
		cfg: config.Config{
			Database: config.DatabaseConfig{Path: ":memory:"},
			Storage:  config.StorageConfig{BaseDir: t.TempDir()},
			Gmail: config.GmailConfig{
				ClientID:        "id",
				ClientSecret:    "secret",
				RedirectURI:     "http://127.0.0.1:8888/",
				Scopes:          []string{"scope"},
				CredentialsPath: credPath,
			},
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	cmd := LogoutCmd{}
	if err := cmd.Run(&CmdContext{Context: context.Background(), Env: env}); err != nil {
		t.Fatalf("LogoutCmd.Run returned error: %v", err)
	}

	if _, err := os.Stat(credPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected credentials file to be removed, stat error = %v", err)
	}
}

func TestEnsureCredentialsPresentError(t *testing.T) {
	t.Helper()

	baseDir := t.TempDir()
	env := environment{
		cfg: config.Config{
			Database: config.DatabaseConfig{Path: ":memory:"},
			Storage:  config.StorageConfig{BaseDir: t.TempDir()},
			Gmail: config.GmailConfig{
				ClientID:        "id",
				ClientSecret:    "secret",
				RedirectURI:     "http://127.0.0.1:8888/",
				Scopes:          []string{"scope"},
				CredentialsPath: filepath.Join(baseDir, "creds.json"),
			},
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	err := env.ensureCredentialsPresent()
	if err == nil {
		t.Fatal("expected error when credentials file is missing")
	}

	cmdErr, ok := err.(*commandError)
	if !ok {
		t.Fatalf("expected commandError, got %T", err)
	}
	if cmdErr.code != "AUTHENTICATION_ERROR" {
		t.Fatalf("unexpected error code: %s", cmdErr.code)
	}
}

func TestPullCmdProviderHints(t *testing.T) {
	t.Helper()
	env := testEnvironment(t)

	t.Run("default auto", func(t *testing.T) {
		cmd := PullCmd{Ago: "1d"}
		providers, err := cmd.providerHints(env)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(providers) != 1 || providers[0] != "" {
			t.Fatalf("unexpected providers: %v", providers)
		}
	})

	t.Run("explicit gmail", func(t *testing.T) {
		cmd := PullCmd{Ago: "1d", Provider: "gmail"}
		providers, err := cmd.providerHints(env)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(providers) != 1 || providers[0] != "gmail" {
			t.Fatalf("unexpected providers: %v", providers)
		}
	})

	t.Run("invalid provider", func(t *testing.T) {
		cmd := PullCmd{Ago: "1d", Provider: "unknown"}
		_, err := cmd.providerHints(env)
		if err == nil {
			t.Fatal("expected error")
		}
		var cmdErr *commandError
		if !errors.As(err, &cmdErr) {
			t.Fatalf("expected commandError, got %T", err)
		}
		if cmdErr.code != "INVALID_ARGUMENT" {
			t.Fatalf("unexpected error code: %s", cmdErr.code)
		}
	})

	t.Run("all conflicts with provider", func(t *testing.T) {
		cmd := PullCmd{Ago: "1d", Provider: "gmail", All: true}
		_, err := cmd.providerHints(env)
		if err == nil {
			t.Fatal("expected error")
		}
		var cmdErr *commandError
		if !errors.As(err, &cmdErr) {
			t.Fatalf("expected commandError, got %T", err)
		}
		if cmdErr.code != "INVALID_ARGUMENT" {
			t.Fatalf("unexpected error code: %s", cmdErr.code)
		}
	})

	t.Run("all requires outlook", func(t *testing.T) {
		noOutlook := testEnvironment(t)
		noOutlook.cfg.Outlook.Enabled = false
		cmd := PullCmd{Ago: "1d", All: true}
		_, err := cmd.providerHints(noOutlook)
		if err == nil {
			t.Fatal("expected error")
		}
		var cmdErr *commandError
		if !errors.As(err, &cmdErr) {
			t.Fatalf("expected commandError, got %T", err)
		}
		if cmdErr.code != "CONFIG_ERROR" {
			t.Fatalf("unexpected error code: %s", cmdErr.code)
		}
	})
}

func TestPullCmdMarkAsReadPreference(t *testing.T) {
	t.Helper()
	env := testEnvironment(t)

	cmd := PullCmd{}
	value, err := cmd.markAsReadPreference(env)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !value {
		t.Fatalf("expected default preference to be true")
	}

	cmd.Read = true
	value, err = cmd.markAsReadPreference(env)
	if err != nil {
		t.Fatalf("unexpected error for --read: %v", err)
	}
	if !value {
		t.Fatalf("expected markAsRead when --read supplied")
	}

	cmd = PullCmd{Unread: true}
	value, err = cmd.markAsReadPreference(env)
	if err != nil {
		t.Fatalf("unexpected error for --unread: %v", err)
	}
	if value {
		t.Fatalf("expected unread preference when --unread supplied")
	}

	cmd = PullCmd{Read: true, Unread: true}
	if _, err := cmd.markAsReadPreference(env); err == nil {
		t.Fatalf("expected error when both --read and --unread supplied")
	}
}

func testEnvironment(t *testing.T) environment {
	t.Helper()
	baseDir := t.TempDir()
	return environment{
		cfg: config.Config{
			Fetch:    config.FetchConfig{MarkAsRead: true},
			Database: config.DatabaseConfig{Path: ":memory:"},
			Storage:  config.StorageConfig{BaseDir: baseDir},
			Gmail: config.GmailConfig{
				ClientID:        "gid",
				ClientSecret:    "gsecret",
				RedirectURI:     "http://127.0.0.1:8888/",
				Scopes:          []string{"scope"},
				CredentialsPath: filepath.Join(baseDir, "gmail_credentials.json"),
				Account:         "gmail",
			},
			Outlook: config.OutlookConfig{
				Enabled:         true,
				ClientID:        "oid",
				ClientSecret:    "osecret",
				TenantID:        "tenant",
				RedirectURI:     "http://127.0.0.1:8889/",
				Scopes:          []string{"scope"},
				CredentialsPath: filepath.Join(baseDir, "outlook_credentials.json"),
				Account:         "outlook",
			},
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestRenderEmailsJSONIncludesMessageID(t *testing.T) {
	t.Helper()
	email := database.Email{
		ID:           1,
		MessageID:    "msg-1",
		FromAddress:  "from@example.com",
		ToAddresses:  "to@example.com",
		Subject:      "subject",
		ReceivedAt:   time.Now().UTC(),
		BodyFilePath: "/tmp/msg1",
		Provider:     "gmail",
	}
	output := captureOutput(t, func() {
		if err := renderEmailsJSON([]database.Email{email}); err != nil {
			t.Fatalf("renderEmailsJSON error: %v", err)
		}
	})
	if !strings.Contains(output, `"messageId": "msg-1"`) {
		t.Fatalf("messageId missing in output: %s", output)
	}
	if !strings.Contains(output, `"provider": "gmail"`) {
		t.Fatalf("provider missing in output: %s", output)
	}
}

func TestRenderEmailsTableIncludesProviderAndMessageID(t *testing.T) {
	t.Helper()
	email := database.Email{
		ID:           2,
		MessageID:    "msg-2",
		FromAddress:  "from@example.com",
		ToAddresses:  "to@example.com",
		Subject:      "subject",
		ReceivedAt:   time.Now().UTC(),
		BodyFilePath: "/tmp/msg2",
		Provider:     "outlook",
	}
	output := captureOutput(t, func() {
		if err := renderEmailsTable([]database.Email{email}); err != nil {
			t.Fatalf("renderEmailsTable error: %v", err)
		}
	})
	if !strings.Contains(output, "Message-ID") {
		t.Fatalf("table header missing Message-ID: %s", output)
	}
	if !strings.Contains(output, "outlook") {
		t.Fatalf("table missing provider value: %s", output)
	}
	if !strings.Contains(output, "msg-2") {
		t.Fatalf("table missing message id value: %s", output)
	}
}

func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	data, readErr := io.ReadAll(r)
	if readErr != nil {
		t.Fatalf("failed to read pipe: %v", readErr)
	}
	return string(data)
}
