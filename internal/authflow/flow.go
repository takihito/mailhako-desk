package authflow

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	htmltmpl "html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
)

const (
	DefaultTimeout      = 2 * time.Minute
	serverShutdownGrace = 2 * time.Second
)

type BrowserOpener func(string) error

type Flow struct {
	Logger        *slog.Logger
	RedirectURI   string
	Timeout       time.Duration
	BrowserOpener BrowserOpener
	Input         io.Reader
}

func NewFlow(logger *slog.Logger, redirectURI string) *Flow {
	return &Flow{
		Logger:        logger,
		RedirectURI:   strings.TrimSpace(redirectURI),
		Timeout:       DefaultTimeout,
		BrowserOpener: defaultBrowserOpener,
		Input:         os.Stdin,
	}
}

// Prompt returns an auth.PromptFunc that runs the OAuth browser flow and captures the resulting code.
func (f *Flow) Prompt(ctx context.Context) auth.PromptFunc {
	redirect := strings.TrimSpace(f.RedirectURI)
	logger := f.logger()
	timeout := f.timeout()
	opener := f.browserOpener()
	input := f.input()

	return func(authURL string) (string, error) {
		fmt.Println("Authorization required.")
		fmt.Println("Attempting to open the authorization URL in your browser...")
		fmt.Printf("If it does not open automatically, copy and open this URL manually:\n%s\n", authURL)

		if redirect != "" {
			code, opened, err := captureOAuthCode(ctx, redirect, authURL, opener, logger, timeout)
			if err == nil && code != "" {
				fmt.Println("Authorization completed in the browser.")
				return strings.TrimSpace(code), nil
			}

			if err != nil {
				if errors.Is(err, context.Canceled) {
					return "", err
				}
				if errors.Is(err, context.DeadlineExceeded) {
					fmt.Println("Timed out waiting for the browser to complete authentication. Please paste the code manually.")
				} else {
					logger.Warn("automatic oauth redirect capture failed", "error", err)
					if !opened {
						fmt.Println("Failed to open the authorization URL automatically. Please use the URL above.")
					} else {
						fmt.Println("Unable to capture the authorization code automatically. Please paste it manually.")
					}
				}
			}
		}
		if !openAuthorizationURL(authURL, opener, logger) {
			fmt.Println("Opening the authorization URL in your browser failed. Please open it manually.")
		}

		return promptForAuthorizationCode(input)
	}
}

func (f *Flow) logger() *slog.Logger {
	if f != nil && f.Logger != nil {
		return f.Logger
	}
	return slog.Default()
}

func (f *Flow) browserOpener() BrowserOpener {
	if f != nil && f.BrowserOpener != nil {
		return f.BrowserOpener
	}
	return defaultBrowserOpener
}

func (f *Flow) timeout() time.Duration {
	if f == nil || f.Timeout <= 0 {
		return DefaultTimeout
	}
	return f.Timeout
}

func (f *Flow) input() io.Reader {
	if f != nil && f.Input != nil {
		return f.Input
	}
	return os.Stdin
}

func promptForAuthorizationCode(r io.Reader) (string, error) {
	if r == nil {
		r = os.Stdin
	}
	fmt.Print("Enter the authorization code: ")
	reader := bufio.NewReader(r)
	code, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(code), nil
}

func captureOAuthCode(ctx context.Context, redirectURI, authURL string, opener BrowserOpener, logger *slog.Logger, timeout time.Duration) (string, bool, error) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	parsed, err := url.Parse(redirectURI)
	if err != nil {
		return "", false, fmt.Errorf("parse redirect URI: %w", err)
	}
	if !strings.EqualFold(parsed.Scheme, "http") {
		return "", false, fmt.Errorf("redirect URI must use http scheme: %s", redirectURI)
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", false, fmt.Errorf("redirect URI must include host and port: %s", redirectURI)
	}

	path := parsed.Path
	if path == "" {
		path = "/"
	}

	listener, err := net.Listen("tcp", parsed.Host)
	if err != nil {
		return "", false, fmt.Errorf("listen on %s: %w", parsed.Host, err)
	}
	defer listener.Close()

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)

	mux := http.NewServeMux()
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		query := r.URL.Query()
		if errParam := query.Get("error"); errParam != "" {
			message := fmt.Sprintf("authorization error: %s", errParam)
			if desc := query.Get("error_description"); desc != "" {
				message = fmt.Sprintf("%s (%s)", message, desc)
			}
			http.Error(w, message, http.StatusBadRequest)
			select {
			case errCh <- errors.New(message):
			default:
			}
			return
		}

		code := strings.TrimSpace(query.Get("code"))
		if code == "" {
			http.Error(w, "authorization code missing", http.StatusBadRequest)
			return
		}
		var disallowed = ` "<>#%{}|\^[]` + "\n\r\t"
		if strings.ContainsAny(code, disallowed) {
			logger.Warn("authorization code may be invalid.", "code", code)
			http.Error(w, "authorization code may be invalid.", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// TODO html/template.Template.Execute()
		fmt.Fprintf(w, oauthSuccessPage, htmltmpl.HTMLEscapeString(code))

		select {
		case codeCh <- code:
		default:
		}
	})

	if path != "/" {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		})
	}

	server := &http.Server{Handler: mux}
	defer shutdownHTTPServer(server, logger)

	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case errCh <- err:
			default:
			}
		}
	}()

	opened := openAuthorizationURL(authURL, opener, logger)
	fmt.Printf("Waiting for the authorization response on %s ...\n", redirectURI)

	select {
	case code := <-codeCh:
		return strings.TrimSpace(code), opened, nil
	case err := <-errCh:
		return "", opened, err
	case <-waitCtx.Done():
		return "", opened, waitCtx.Err()
	}
}

func openAuthorizationURL(authURL string, opener BrowserOpener, logger *slog.Logger) bool {
	if opener == nil {
		opener = defaultBrowserOpener
	}
	if err := opener(authURL); err != nil {
		if logger != nil {
			logger.Warn("failed to open browser automatically", "error", err)
		}
		return false
	}
	return true
}

func shutdownHTTPServer(server *http.Server, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), serverShutdownGrace)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
		if logger != nil {
			logger.Warn("failed to shutdown oauth redirect server", "error", err)
		}
	}
}

func defaultBrowserOpener(authURL string) error {
	parsed, err := url.Parse(authURL)
	if err != nil || !parsed.IsAbs() {
		return fmt.Errorf("invalid authorization URL: %q", authURL)
	}

	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", authURL).Start()
	case "darwin":
		return exec.Command("open", authURL).Start()
	default:
		return exec.Command("xdg-open", authURL).Start()
	}
}

const oauthSuccessPage = `<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <title>Authentication Complete</title>
    <style>
      body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 3rem; color: #1f2933; }
      code { background: #f1f5f9; padding: 0.25rem 0.5rem; border-radius: 4px; display: inline-block; }
    </style>
  </head>
  <body>
    <h1>Authentication Complete</h1>
    <p>You can close this window and return to the terminal.</p>
    <p>If you need to copy the authorization code manually, use the value below:</p>
    <p><code>%s</code></p>
  </body>
</html>`
