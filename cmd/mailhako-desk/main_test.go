package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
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

func TestCaptureOAuthCodeSuccess(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	port := freeLocalPort(t)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	originalOpener := browserOpener
	defer func() { browserOpener = originalOpener }()

	var openedCalls int
	browserOpener = func(string) error {
		openedCalls++
		return nil
	}

	sendErrCh := make(chan error, 1)
	go func() {
		url := fmt.Sprintf("http://127.0.0.1:%d/callback?code=test-code", port)
		deadline := time.Now().Add(2 * time.Second)
		for {
			if time.Now().After(deadline) {
				sendErrCh <- fmt.Errorf("timed out sending oauth redirect")
				return
			}
			resp, err := http.Get(url)
			if err != nil {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			sendErrCh <- nil
			return
		}
	}()

	code, opened, err := captureOAuthCode(context.Background(), redirectURI, "http://example.com", logger)
	if err != nil {
		t.Fatalf("captureOAuthCode returned error: %v", err)
	}
	if code != "test-code" {
		t.Fatalf("captureOAuthCode returned code %q, want %q", code, "test-code")
	}
	if !opened {
		t.Fatalf("captureOAuthCode expected opened browser flag to be true")
	}
	if openedCalls == 0 {
		t.Fatalf("expected browser opener to be invoked at least once")
	}

	if sendErr := <-sendErrCh; sendErr != nil {
		t.Fatalf("sender goroutine error: %v", sendErr)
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

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to acquire local port: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	return addr.Port
}
