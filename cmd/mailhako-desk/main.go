package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	htmltmpl "html/template"
	"io"
	"log/slog"
	"math"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/alecthomas/kong"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/fetch"
	gmailconnector "github.com/takeda-akihito/mailhako-desk/internal/fetch/gmail"
	imapconnector "github.com/takeda-akihito/mailhako-desk/internal/fetch/imap"
	"github.com/takeda-akihito/mailhako-desk/internal/logging"
	"github.com/takeda-akihito/mailhako-desk/internal/pathutil"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

const oauthRedirectTimeout = 2 * time.Minute

func main() {
	ctx := context.Background()
	if err := run(ctx, os.Args[1:]); err != nil {
		var cliErr *commandError
		if errors.As(err, &cliErr) {
			cliErr.write()
			if cliErr.log {
				slog.Default().Error("command failed", "code", cliErr.code, "message", cliErr.message, "error", cliErr.err)
			}
			os.Exit(cliErr.exitCode)
		}
		slog.Default().Error("command failed", "error", err)
		writeJSONError("INTERNAL_ERROR", "unexpected failure")
		os.Exit(1)
	}
}

type CLI struct {
	Config      string     `help:"Path to configuration file" short:"c" name:"config"`
	Verbose     int        `help:"Increase log verbosity (-v, -vv)" short:"v" name:"verbose" type:"counter"`
	ShowVersion bool       `help:"Print version information and exit" name:"version"`
	Pull        PullCmd    `cmd:"" help:"Fetch new emails"`
	View        ViewCmd    `cmd:"" help:"View stored emails"`
	Version     VersionCmd `cmd:"" help:"Show version information"`
}

type PullCmd struct {
	Ago string `required:"" help:"Duration to look back (e.g. 30d, 12h, 45m)"`
}

type ViewCmd struct {
	ID        string `name:"id" help:"Show a specific message by numeric ID"`
	MessageID string `name:"message-id" help:"Show a specific message by Message-ID"`
	Ago       string `help:"List messages received within the duration (e.g. 7d)"`
	Subject   string `help:"Filter listed messages by subject substring"`
	Limit     int    `help:"Maximum number of messages to display" default:"50"`
	Format    string `name:"format" help:"Output format: table (default) or json" default:"table"`
	Raw       bool   `help:"Print the stored message without decoding; requires --id or --message-id"`
}

type VersionCmd struct{}

type CmdContext struct {
	Context context.Context
	Env     environment
}

func run(ctx context.Context, args []string) error {
	normalized := normalizeArgs(args)

	cli := CLI{}
	parser, err := kong.New(&cli,
		kong.Name("mailhako-desk"),
		kong.Exit(func(int) {}),
	)
	if err != nil {
		return err
	}

	kongCtx, err := parser.Parse(normalized)
	if err != nil {
		var parseErr *kong.ParseError
		if errors.As(err, &parseErr) {
			if parseErr.ExitCode() == 0 {
				return nil
			}
			return newCommandError("INVALID_ARGUMENT", parseErr.Error(), parseErr)
		}
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	if cli.ShowVersion {
		printVersion()
		return nil
	}

	cmdName := kongCtx.Command()
	if strings.TrimSpace(cmdName) == "" {
		return newCommandError("MISSING_ARGUMENT", "command is required", nil)
	}

	cfgPath := cli.Config
	if cfgPath == "" {
		var derr error
		cfgPath, derr = config.DefaultConfigPath()
		if derr != nil {
			return newCommandError("CONFIG_ERROR", "failed to determine default config path", derr)
		}
	} else {
		var derr error
		cfgPath, derr = pathutil.ExpandUser(cfgPath)
		if derr != nil {
			return newCommandError("CONFIG_ERROR", "failed to expand config path", derr)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return newCommandError("CONFIG_ERROR", "failed to load configuration", err)
	}

	switch cli.Verbose {
	case 0:
		// use config default
	case 1:
		cfg.Logging.Level = "info"
	default:
		cfg.Logging.Level = "debug"
	}

	logger, err := logging.NewLogger(cfg.Logging)
	if err != nil {
		return newCommandError("CONFIG_ERROR", "failed to configure logging", err)
	}

	env := environment{cfg: cfg, cfgPath: cfgPath, logger: logger}
	logger.Info("mailhako-desk starting",
		"version", version,
		"commit", commit,
		"date", date,
	)

	cmdCtx := &CmdContext{
		Context: ctx,
		Env:     env,
	}

	if err := kongCtx.Run(cmdCtx); err != nil {
		return err
	}

	return nil
}

func (p *PullCmd) Run(kctx *CmdContext) error {
	ctx := kctx.Context
	env := kctx.Env

	duration, err := parseAgo(p.Ago)
	if err != nil {
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	since := time.Now().Add(-duration)

	repo, err := env.openRepository(ctx)
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to open database", err)
	}
	defer repo.Close()

	store, err := env.newStore()
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to initialise storage", err)
	}

	processor := fetch.NewProcessor(repo, store)

	fetcher, provider, cleanup, err := env.createFetcher(ctx, processor)
	if err != nil {
		return err
	}
	if cleanup != nil {
		defer cleanup()
	}

	env.logger.Info("pull started", "provider", provider, "since", since.Format(time.RFC3339))

	account := env.cfg.Gmail.Account
	if provider == "imap" {
		account = env.cfg.IMAP.Username
	}

	result, err := fetcher.FetchSince(ctx, account, since)
	if err != nil {
		if gmailconnector.IsRateLimitError(err) {
			return newCommandError("NETWORK_ERROR", "gmail API rate limit exceeded", err)
		}
		return newCommandError("INTERNAL_ERROR", "failed to fetch messages", err)
	}

	env.logger.Info("pull completed",
		"provider", provider,
		"processed", result.Processed,
		"skipped", result.SkippedExisting,
		"totalIDs", result.TotalIDs,
	)

	fmt.Printf("Fetched %d new messages (skipped %d existing, examined %d ids).\n",
		result.Processed, result.SkippedExisting, result.TotalIDs)

	return nil
}

func (v *ViewCmd) Run(kctx *CmdContext) error {
	ctx := kctx.Context
	env := kctx.Env

	repo, err := env.openRepository(ctx)
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to open database", err)
	}
	defer repo.Close()

	store, err := env.newStore()
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to initialise storage", err)
	}

	idStr := strings.TrimSpace(v.ID)
	messageID := strings.TrimSpace(v.MessageID)
	ago := strings.TrimSpace(v.Ago)
	subject := strings.TrimSpace(v.Subject)
	format := strings.TrimSpace(v.Format)
	if format == "" {
		format = "table"
	}
	formatLower := strings.ToLower(format)
	hasListingOptions := ago != "" || subject != "" || v.Limit != 50 || formatLower != "table"

	if v.Raw && idStr == "" && messageID == "" {
		return newCommandError("INVALID_ARGUMENT", "--raw requires --id or --message-id", nil)
	}

	if messageID != "" {
		if idStr != "" || hasListingOptions {
			return newCommandError("INVALID_ARGUMENT", "--message-id cannot be combined with other options", nil)
		}

		email, err := repo.GetEmailByMessageID(ctx, messageID)
		if err != nil {
			if errors.Is(err, database.ErrNotFound) {
				return newCommandError("NOT_FOUND", "message not found", err)
			}
			return newCommandError("INTERNAL_ERROR", "failed to load message", err)
		}

		body, err := store.Load(email.BodyFilePath)
		if err != nil {
			return newCommandError("INTERNAL_ERROR", "failed to load message body", err)
		}

		if v.Raw {
			printEmailDetail(email, body)
		} else {
			decodedBody := decodeBody(email, body)
			printEmailDetail(email, decodedBody)
		}
		return nil
	}

	if idStr != "" {
		if messageID != "" || hasListingOptions {
			return newCommandError("INVALID_ARGUMENT", "--id cannot be combined with other options", nil)
		}
		idValue, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || idValue <= 0 {
			return newCommandError("INVALID_ARGUMENT", "--id must be a positive integer", nil)
		}

		email, err := repo.GetEmailByID(ctx, idValue)
		if err != nil {
			if errors.Is(err, database.ErrNotFound) {
				return newCommandError("NOT_FOUND", "message not found", err)
			}
			return newCommandError("INTERNAL_ERROR", "failed to load message", err)
		}

		body, err := store.Load(email.BodyFilePath)
		if err != nil {
			return newCommandError("INTERNAL_ERROR", "failed to load message body", err)
		}

		if v.Raw {
			printEmailDetail(email, body)
		} else {
			decodedBody := decodeBody(email, body)
			printEmailDetail(email, decodedBody)
		}
		return nil
	}

	if formatLower != "table" && formatLower != "json" {
		return newCommandError("INVALID_ARGUMENT", "--format must be 'table' or 'json'", nil)
	}

	if ago == "" {
		ago = "3d"
	}
	if v.Limit <= 0 {
		return newCommandError("INVALID_ARGUMENT", "--limit must be positive", nil)
	}

	duration, err := parseAgo(ago)
	if err != nil {
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	since := time.Now().Add(-duration)

	emails, err := repo.ListEmailsSince(ctx, since, subject, v.Limit)
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to query messages", err)
	}

	if len(emails) == 0 {
		fmt.Println("No emails found.")
		return nil
	}

	switch formatLower {
	case "json":
		return renderEmailsJSON(emails)
	default:
		return renderEmailsTable(emails)
	}
}

func (v *VersionCmd) Run(*CmdContext) error {
	printVersion()
	return nil
}

func printVersion() {
	fmt.Printf("mailhako-desk %s (commit %s, built %s)\n", version, commit, date)
}

func renderEmailsTable(emails []database.Email) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tMessage-ID\tFrom\tTo\tDate\tSubject")
	fmt.Fprintln(w, "--\t----------\t----\t--\t----\t-------")
	for _, email := range emails {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n",
			email.ID,
			email.MessageID,
			email.FromAddress,
			email.ToAddresses,
			email.ReceivedAt.Format("2006-01-02 15:04"),
			email.Subject,
		)
	}
	return w.Flush()
}

func renderEmailsJSON(emails []database.Email) error {
	type summary struct {
		ID        int64  `json:"id"`
		MessageID string `json:"messageId"`
		From      string `json:"from"`
		To        string `json:"to"`
		CC        string `json:"cc,omitempty"`
		BCC       string `json:"bcc,omitempty"`
		Date      string `json:"date"`
		Subject   string `json:"subject"`
		BodyFile  string `json:"bodyFilePath"`
	}

	items := make([]summary, 0, len(emails))
	for _, email := range emails {
		items = append(items, summary{
			ID:        email.ID,
			MessageID: email.MessageID,
			From:      email.FromAddress,
			To:        email.ToAddresses,
			CC:        email.CCAddresses,
			BCC:       email.BCCAddresses,
			Date:      email.ReceivedAt.Format(time.RFC3339),
			Subject:   email.Subject,
			BodyFile:  email.BodyFilePath,
		})
	}

	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func printEmailDetail(email database.Email, body []byte) {
	fmt.Printf("ID: %d\n", email.ID)
	fmt.Printf("Message-ID: %s\n", email.MessageID)
	fmt.Printf("From: %s\n", email.FromAddress)
	fmt.Printf("To: %s\n", email.ToAddresses)
	if email.CCAddresses != "" {
		fmt.Printf("Cc: %s\n", email.CCAddresses)
	}
	if email.BCCAddresses != "" {
		fmt.Printf("Bcc: %s\n", email.BCCAddresses)
	}
	fmt.Printf("Subject: %s\n", email.Subject)
	fmt.Printf("Received: %s\n", email.ReceivedAt.Format(time.RFC3339))
	fmt.Printf("Body File: %s\n\n", email.BodyFilePath)
	fmt.Print(string(body))
	if len(body) > 0 && body[len(body)-1] != '\n' {
		fmt.Println()
	}
}

func decodeBody(_ database.Email, raw []byte) []byte {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return raw
	}

	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType == "" {
		mediaType = "text/plain"
	}

	transferEncoding := strings.ToLower(strings.TrimSpace(msg.Header.Get("Content-Transfer-Encoding")))
	body, err := readBody(msg.Body, transferEncoding)
	if err != nil {
		body, _ = io.ReadAll(msg.Body)
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		mr := multipart.NewReader(bytes.NewReader(body), boundary)
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			ptType, ptParams, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
			ptTransfer := strings.ToLower(strings.TrimSpace(part.Header.Get("Content-Transfer-Encoding")))
			partBody, err := readBody(part, ptTransfer)
			if err != nil {
				partBody, _ = io.ReadAll(part)
			}
			converted := convertCharset(partBody, ptParams["charset"])
			if strings.Contains(ptType, "text/plain") {
				return converted
			}
			if strings.Contains(ptType, "text/html") {
				if text, err := renderHTMLToText(converted); err == nil {
					return []byte(text)
				}
			}
		}
		return body
	}

	converted := convertCharset(body, params["charset"])
	if strings.Contains(mediaType, "text/html") {
		if text, err := renderHTMLToText(converted); err == nil {
			return []byte(text)
		}
	}
	return converted
}

func readBody(r io.Reader, encoding string) ([]byte, error) {
	switch encoding {
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(r))
	case "base64":
		encoded, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		encodedStr := strings.TrimSpace(string(encoded))
		decoded, err := base64.StdEncoding.DecodeString(encodedStr)
		if err != nil {
			return nil, err
		}
		return decoded, nil
	default:
		return io.ReadAll(r)
	}
}

func convertCharset(data []byte, charsetName string) []byte {
	if strings.TrimSpace(charsetName) == "" {
		return data
	}
	reader, err := charset.NewReaderLabel(charsetName, bytes.NewReader(data))
	if err != nil {
		return data
	}
	converted, err := io.ReadAll(reader)
	if err != nil {
		return data
	}
	return converted
}

type environment struct {
	cfg     config.Config
	cfgPath string
	logger  *slog.Logger
}

func (e environment) openRepository(ctx context.Context) (*database.Repository, error) {
	path, err := pathutil.ExpandUser(e.cfg.Database.Path)
	if err != nil {
		return nil, err
	}
	return database.Open(ctx, path)
}

func (e environment) newStore() (*storage.FileStore, error) {
	base, err := pathutil.ExpandUser(e.cfg.Storage.BaseDir)
	if err != nil {
		return nil, err
	}
	return storage.New(base)
}

func (e environment) createFetcher(ctx context.Context, processor *fetch.Processor) (*fetch.Fetcher, string, func(), error) {
	if e.cfg.IMAP.Enabled() {
		connector := imapconnector.NewConnector(e.cfg.IMAP)
		method := "login"
		if e.cfg.IMAP.OAuth2.Enabled() {
			method = "xoauth2"
		}
		e.logger.Info("using imap connector", "server", e.cfg.IMAP.Server, "method", method)
		return fetch.NewFetcher(connector, processor), "imap", nil, nil
	}

	if strings.TrimSpace(e.cfg.Gmail.ClientID) == "" {
		return nil, "", nil, newCommandError("CONFIG_ERROR", "no mail provider configured", fmt.Errorf("missing gmail.clientId or imap.server"))
	}

	credManager, err := auth.NewGoogleCredentialManager(e.cfg.Gmail)
	if err != nil {
		e.logger.Error("failed to initialise gmail credential manager", "error", err)
		return nil, "", nil, newCommandError("CONFIG_ERROR", "failed to initialise credential manager", err)
	}

	oauthConfig, err := auth.GmailOAuthConfig(e.cfg.Gmail)
	if err != nil {
		e.logger.Error("failed to prepare gmail oauth configuration", "error", err)
		return nil, "", nil, newCommandError("CONFIG_ERROR", "failed to prepare oauth configuration", err)
	}

	token, err := credManager.GetToken(ctx, e.oauthPrompt(ctx))
	if err != nil {
		e.logger.Error("failed to obtain gmail oauth token", "error", err)
		return nil, "", nil, newCommandError("AUTHENTICATION_ERROR", "failed to obtain OAuth token", err)
	}

	httpClient := oauthConfig.Client(ctx, token)
	service, err := gmailapi.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		e.logger.Error("failed to initialise gmail api client", "error", err)
		return nil, "", nil, newCommandError("NETWORK_ERROR", "failed to initialise Gmail API client", err)
	}

	connector := gmailconnector.NewConnector(gmailconnector.NewAPIClient(service, "me"))
	e.logger.Info("gmail oauth authentication succeeded")
	return fetch.NewFetcher(connector, processor), "gmail", nil, nil
}

type commandError struct {
	code     string
	message  string
	err      error
	exitCode int
	log      bool
}

func newCommandError(code, message string, err error) *commandError {
	exitCode := 1
	log := true
	switch code {
	case "INVALID_ARGUMENT", "MISSING_ARGUMENT":
		exitCode = 2
		log = false
	case "NOT_FOUND":
		exitCode = 3
	}
	return &commandError{code: code, message: message, err: err, exitCode: exitCode, log: log}
}

func (e *commandError) Error() string {
	return fmt.Sprintf("%s: %s", e.code, e.message)
}

func (e *commandError) write() {
	writeJSONError(e.code, e.message)
}

func writeJSONError(code, message string) {
	payload := map[string]string{
		"error_code": code,
		"message":    message,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "{\"error_code\":\"INTERNAL_ERROR\",\"message\":\"failed to encode error\"}\n")
		return
	}
	fmt.Fprintf(os.Stderr, "%s\n", data)
}

func normalizeArgs(args []string) []string {
	var result []string
	for _, arg := range args {
		if arg == "--verbose" {
			result = append(result, "-v")
			continue
		}
		if strings.HasPrefix(arg, "-") && arg != "-v" && strings.TrimLeft(arg, "-") != "" {
			trimmed := strings.TrimLeft(arg, "-")
			if len(trimmed) > 0 && strings.Trim(trimmed, "v") == "" {
				for range trimmed {
					result = append(result, "-v")
				}
				continue
			}
		}
		result = append(result, arg)
	}
	return result
}

func parseAgo(value string) (time.Duration, error) {
	if len(value) < 2 {
		return 0, fmt.Errorf("invalid --ago value: %s", value)
	}
	unit := value[len(value)-1]
	amount := value[:len(value)-1]

	switch strings.ToLower(string(unit)) {
	case "d":
		num, err := parsePositiveInt(amount)
		if err != nil {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		maxDays := math.MaxInt64 / int64(24*time.Hour)
		if int64(num) > maxDays {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		d := time.Duration(num) * 24 * time.Hour
		if d <= 0 {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		return d, nil
	case "h", "m", "s":
		dur, err := time.ParseDuration(amount + strings.ToLower(string(unit)))
		if err != nil || dur <= 0 {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		return dur, nil
	default:
		return 0, fmt.Errorf("invalid --ago unit: %c", unit)
	}
}

// parsePositiveInt converts a decimal string into a positive int. We delegate
// the heavy lifting to strconv.Atoi so that invalid syntax is properly reported as an error.
func parsePositiveInt(value string) (int, error) {
	num, err := strconv.Atoi(value)
	if err != nil {
		return 0, err
	}
	if num <= 0 {
		return 0, fmt.Errorf("not positive")
	}
	return num, nil
}

func (e environment) oauthPrompt(ctx context.Context) auth.PromptFunc {
	redirectURI := strings.TrimSpace(e.cfg.Gmail.RedirectURI)
	logger := e.logger

	return func(authURL string) (string, error) {
		fmt.Println("Authorization required.")
		fmt.Println("Attempting to open the authorization URL in your browser...")
		fmt.Printf("If it does not open automatically, copy and open this URL manually:\n%s\n", authURL)

		if redirectURI != "" {
			code, opened, err := captureOAuthCode(ctx, redirectURI, authURL, logger)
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
			if !opened {
				openAuthorizationURL(authURL, logger)
			}
		} else {
			if !openAuthorizationURL(authURL, logger) {
				fmt.Println("Opening the authorization URL in your browser failed. Please open it manually.")
			}
		}

		return promptForAuthorizationCode()
	}
}

func promptForAuthorizationCode() (string, error) {
	fmt.Print("Enter the authorization code: ")
	reader := bufio.NewReader(os.Stdin)
	code, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(code), nil
}

var browserOpener = defaultBrowserOpener

func openAuthorizationURL(authURL string, logger *slog.Logger) bool {
	if err := browserOpener(authURL); err != nil {
		if logger != nil {
			logger.Warn("failed to open browser automatically", "error", err)
		}
		return false
	}
	return true
}

func defaultBrowserOpener(authURL string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", authURL).Start()
	case "darwin":
		return exec.Command("open", authURL).Start()
	default:
		return exec.Command("xdg-open", authURL).Start()
	}
}

func captureOAuthCode(ctx context.Context, redirectURI, authURL string, logger *slog.Logger) (string, bool, error) {
	waitCtx, cancel := context.WithTimeout(ctx, oauthRedirectTimeout)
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

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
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

	opened := openAuthorizationURL(authURL, logger)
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

func shutdownHTTPServer(server *http.Server, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
		if logger != nil {
			logger.Warn("failed to shutdown oauth redirect server", "error", err)
		}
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

func renderHTMLToText(data []byte) (string, error) {
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	buf := &strings.Builder{}
	extractText(doc, buf)
	return strings.TrimSpace(buf.String()), nil
}

func extractText(n *html.Node, buf *strings.Builder) {
	if n.Type == html.TextNode {
		text := strings.TrimSpace(n.Data)
		if text != "" {
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(text)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		extractText(c, buf)
	}
}
