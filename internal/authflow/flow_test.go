package authflow

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPromptCapturesCodeAutomatically(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	port := freeLocalPort(t)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	flow := NewFlow(logger, redirectURI)
	flow.Timeout = 5 * time.Second

	var opened int
	flow.BrowserOpener = func(string) error {
		opened++
		return nil
	}

	prompt := flow.Prompt(context.Background())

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

	code, err := prompt("http://example.com")
	if err != nil {
		t.Fatalf("prompt returned error: %v", err)
	}
	if code != "test-code" {
		t.Fatalf("prompt returned code %q, want %q", code, "test-code")
	}
	if opened == 0 {
		t.Fatalf("expected browser opener to be invoked at least once")
	}

	if sendErr := <-sendErrCh; sendErr != nil {
		t.Fatalf("sender goroutine error: %v", sendErr)
	}
}

func TestPromptRejectsUnsafeCode(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	port := freeLocalPort(t)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	flow := NewFlow(logger, redirectURI)
	flow.Timeout = 200 * time.Millisecond
	flow.BrowserOpener = func(string) error { return nil }
	flow.Input = strings.NewReader("manual-code\n")

	prompt := flow.Prompt(context.Background())

	sendErrCh := make(chan error, 1)
	go func() {
		v := url.Values{}
		v.Set("code", "<invalid>")
		reqURL := fmt.Sprintf("http://127.0.0.1:%d/callback?%s", port, v.Encode())

		deadline := time.Now().Add(1 * time.Second)
		for {
			if time.Now().After(deadline) {
				sendErrCh <- fmt.Errorf("timed out sending oauth redirect")
				return
			}
			resp, err := http.Get(reqURL)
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

	code, err := prompt("http://example.com")
	t.Logf("prompt returned code %q, ", code)
	if err != nil {
		t.Fatalf("prompt returned error: %v", err)
	}
	if code != "manual-code" {
		t.Fatalf("prompt returned code %q, want %q", code, "manual-code")
	}

	if sendErr := <-sendErrCh; sendErr != nil {
		t.Fatalf("sender goroutine error: %v", sendErr)
	}
}

func TestPromptManualOnlyMode(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	flow := NewFlow(logger, "")
	flow.BrowserOpener = func(string) error { return nil }
	flow.Input = strings.NewReader("manual-entry\n")

	prompt := flow.Prompt(context.Background())

	code, err := prompt("http://example.com")
	if err != nil {
		t.Fatalf("prompt returned error: %v", err)
	}
	if code != "manual-entry" {
		t.Fatalf("prompt returned code %q, want %q", code, "manual-entry")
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
