package auth

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestCredentialManagerReturnsCachedToken(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	now := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	cached := &oauth2.Token{
		AccessToken: "cached",
		Expiry:      now.Add(2 * time.Hour),
	}
	if err := store.Save(cached); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	manager := NewCredentialManager(&stubOAuthClient{}, store)
	manager.now = func() time.Time { return now }
	manager.leeway = 30 * time.Second

	token, err := manager.GetToken(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetToken returned error: %v", err)
	}
	if token.AccessToken != "cached" {
		t.Fatalf("unexpected access token: %s", token.AccessToken)
	}
}

func TestCredentialManagerRefreshesExpiredToken(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	now := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	expired := &oauth2.Token{
		AccessToken:  "old",
		RefreshToken: "refresh",
		Expiry:       now.Add(-time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	refreshed := &oauth2.Token{
		AccessToken:  "new",
		RefreshToken: "refresh",
		Expiry:       now.Add(4 * time.Hour),
	}

	stub := &stubOAuthClient{refreshResult: refreshed}

	manager := NewCredentialManager(stub, store)
	manager.now = func() time.Time { return now }
	manager.leeway = 30 * time.Second

	token, err := manager.GetToken(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetToken returned error: %v", err)
	}
	if token.AccessToken != "new" {
		t.Fatalf("unexpected access token: %s", token.AccessToken)
	}
	if stub.refreshCalls != 1 {
		t.Fatalf("expected 1 refresh call, got %d", stub.refreshCalls)
	}
	if stub.lastRefreshToken != "refresh" {
		t.Fatalf("unexpected refresh token passed to client: %s", stub.lastRefreshToken)
	}

	stored, err := store.Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if stored.AccessToken != "new" {
		t.Fatalf("store was not updated, got %s", stored.AccessToken)
	}
}

func TestCredentialManagerHandlesInvalidGrantAndPrompts(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	now := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	expired := &oauth2.Token{
		AccessToken:  "old",
		RefreshToken: "refresh",
		Expiry:       now.Add(-time.Hour),
	}
	if err := store.Save(expired); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	stub := &stubOAuthClient{
		refreshErr:     ErrInvalidGrant,
		exchangeResult: &oauth2.Token{AccessToken: "new", RefreshToken: "new-refresh", Expiry: now.Add(4 * time.Hour)},
	}

	manager := NewCredentialManager(stub, store)
	manager.now = func() time.Time { return now }
	manager.leeway = 30 * time.Second
	manager.state = func() (string, error) { return "state", nil }

	promptCalled := 0
	prompt := func(url string) (string, error) {
		promptCalled++
		if url == "" {
			t.Fatal("expected non-empty authorization URL")
		}
		if stub.lastState != "state" {
			t.Fatalf("unexpected state value passed: %s", stub.lastState)
		}
		return "auth-code", nil
	}

	token, err := manager.GetToken(context.Background(), prompt)
	if err != nil {
		t.Fatalf("GetToken returned error: %v", err)
	}
	if token.AccessToken != "new" {
		t.Fatalf("unexpected access token: %s", token.AccessToken)
	}
	if promptCalled != 1 {
		t.Fatalf("expected prompt to be called once, got %d", promptCalled)
	}
	if stub.exchangeCalls != 1 {
		t.Fatalf("expected exchange to be called once, got %d", stub.exchangeCalls)
	}

	stored, err := store.Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if stored.RefreshToken != "new-refresh" {
		t.Fatalf("expected store to contain new refresh token, got %s", stored.RefreshToken)
	}
}

func TestCredentialManagerRequiresPromptWhenNoToken(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	manager := NewCredentialManager(&stubOAuthClient{}, store)

	_, err := manager.GetToken(context.Background(), nil)
	if !errors.Is(err, ErrInteractiveLoginRequired) {
		t.Fatalf("expected ErrInteractiveLoginRequired, got %v", err)
	}
}

func TestCredentialManagerRejectsEmptyCode(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	manager := NewCredentialManager(&stubOAuthClient{}, store)
	manager.state = func() (string, error) { return "state", nil }

	prompt := func(string) (string, error) { return " \t", nil }

	if _, err := manager.GetToken(context.Background(), prompt); err == nil {
		t.Fatal("expected error for empty code")
	}
}

type stubOAuthClient struct {
	authURL          string
	refreshResult    *oauth2.Token
	refreshErr       error
	refreshCalls     int
	lastRefreshToken string
	exchangeResult   *oauth2.Token
	exchangeErr      error
	exchangeCalls    int
	lastState        string
}

func (s *stubOAuthClient) AuthorizationURL(state string) string {
	s.lastState = state
	if s.authURL != "" {
		return s.authURL
	}
	return fmt.Sprintf("https://example.com/auth?state=%s", state)
}

func (s *stubOAuthClient) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	s.exchangeCalls++
	if s.exchangeErr != nil {
		return nil, s.exchangeErr
	}
	if s.exchangeResult == nil {
		return nil, errors.New("no exchange result configured")
	}
	return s.exchangeResult, nil
}

func (s *stubOAuthClient) RefreshToken(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
	s.refreshCalls++
	s.lastRefreshToken = refreshToken
	if s.refreshErr != nil {
		return nil, s.refreshErr
	}
	if s.refreshResult == nil {
		return nil, errors.New("no refresh result configured")
	}
	return s.refreshResult, nil
}
