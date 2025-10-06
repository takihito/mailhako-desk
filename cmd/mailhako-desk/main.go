package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/fetch"
	gmailconnector "github.com/takeda-akihito/mailhako-desk/internal/fetch/gmail"
	"github.com/takeda-akihito/mailhako-desk/internal/logging"
	"github.com/takeda-akihito/mailhako-desk/internal/pathutil"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"

	gmailapi "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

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
	MessageID string `name:"message-id" help:"Show a specific message by Message-ID"`
	Ago       string `help:"List messages received within the duration (e.g. 7d)"`
	Subject   string `help:"Filter listed messages by subject substring"`
	Limit     int    `help:"Maximum number of messages to display" default:"50"`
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

	credManager, err := auth.NewGoogleCredentialManager(env.cfg.Gmail)
	if err != nil {
		return newCommandError("CONFIG_ERROR", "failed to initialise credential manager", err)
	}

	oauthConfig, err := auth.GmailOAuthConfig(env.cfg.Gmail)
	if err != nil {
		return newCommandError("CONFIG_ERROR", "failed to prepare oauth configuration", err)
	}

	token, err := credManager.GetToken(ctx, interactivePrompt)
	if err != nil {
		return newCommandError("AUTHENTICATION_ERROR", "failed to obtain OAuth token", err)
	}

	httpClient := oauthConfig.Client(ctx, token)
	service, err := gmailapi.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		return newCommandError("NETWORK_ERROR", "failed to initialise Gmail API client", err)
	}

	connector := gmailconnector.NewConnector(gmailconnector.NewAPIClient(service, "me"))
	fetcher := fetch.NewFetcher(connector, processor)

	env.logger.Info("pull started", "since", since.Format(time.RFC3339))

	result, err := fetcher.FetchSince(ctx, env.cfg.Gmail.Account, since)
	if err != nil {
		if gmailconnector.IsRateLimitError(err) {
			return newCommandError("NETWORK_ERROR", "gmail API rate limit exceeded", err)
		}
		return newCommandError("INTERNAL_ERROR", "failed to fetch messages", err)
	}

	env.logger.Info("pull completed",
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

	messageID := strings.TrimSpace(v.MessageID)
	ago := strings.TrimSpace(v.Ago)
	subject := strings.TrimSpace(v.Subject)

	if messageID != "" {
		limitChanged := false
		if v.Limit != 50 {
			limitChanged = true
		}
		if ago != "" || subject != "" || limitChanged {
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
		return nil
	}

	if ago == "" {
		return newCommandError("MISSING_ARGUMENT", "--ago is required when --message-id is not set", nil)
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

	for _, email := range emails {
		fmt.Printf("%s\t%s\t%s\n", email.MessageID, email.ReceivedAt.Format(time.RFC3339), email.Subject)
	}

	return nil
}

func (v *VersionCmd) Run(*CmdContext) error {
	printVersion()
	return nil
}

func printVersion() {
	fmt.Printf("mailhako-desk %s (commit %s, built %s)\n", version, commit, date)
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
	amountStr := value[:len(value)-1]
	amount, err := time.ParseDuration(amountStr + string(unit))
	if err == nil {
		if amount <= 0 {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		return amount, nil
	}

	switch unit {
	case 'd', 'D':
		num, convErr := parsePositiveInt(amountStr)
		if convErr != nil {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		return time.Duration(num) * 24 * time.Hour, nil
	case 'h', 'H', 'm', 'M':
		duration, convErr := time.ParseDuration(strings.ToLower(value))
		if convErr != nil {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		if duration <= 0 {
			return 0, fmt.Errorf("invalid --ago value: %s", value)
		}
		return duration, nil
	default:
		return 0, fmt.Errorf("invalid --ago unit: %c", unit)
	}
}

func parsePositiveInt(value string) (int, error) {
	if value == "" {
		return 0, fmt.Errorf("not a number")
	}
	// Runes for ASCII digits. We intentionally only accept 0-9 to keep the
	// parsing logic simple and predictable.
	const zeroDigit rune = '0'
	const nineDigit rune = '9'

	num := 0
	for _, r := range value {
		// Each loop gives us a single rune from the input. If it's outside the
		// ASCII digit range we reject the input as non-numeric.
		if r < zeroDigit || r > nineDigit {
			return 0, fmt.Errorf("not a number")
		}
		// Convert the rune (eg. '7') to its numeric value (7).
		digit := int(r - zeroDigit)
		if num > (math.MaxInt-digit)/10 {
			return 0, fmt.Errorf("value out of range")
		}
		num = num*10 + digit
	}
	if num <= 0 {
		return 0, fmt.Errorf("not positive")
	}
	return num, nil
}

func interactivePrompt(authURL string) (string, error) {
	fmt.Println("Authorization required. Open the following URL in your browser:")
	fmt.Println(authURL)
	fmt.Print("Enter the authorization code: ")
	reader := bufio.NewReader(os.Stdin)
	code, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(code), nil
}
