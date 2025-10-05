package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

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

func run(ctx context.Context, args []string) error {
	normalized := normalizeArgs(args)

	rootFlags := flag.NewFlagSet("mailhako-desk", flag.ContinueOnError)
	rootFlags.SetOutput(io.Discard)

	var cfgPathFlag string
	var verbosity verbosityFlag
	showVersion := rootFlags.Bool("version", false, "print version information and exit")

	rootFlags.StringVar(&cfgPathFlag, "config", "", "path to configuration file")
	rootFlags.Var(&verbosity, "v", "increase log verbosity")
	rootFlags.Var(&verbosity, "verbose", "increase log verbosity")

	if err := rootFlags.Parse(normalized); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printRootUsage()
			return nil
		}
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	if *showVersion {
		fmt.Printf("mailhako-desk %s (commit %s, built %s)\n", version, commit, date)
		return nil
	}

	remaining := rootFlags.Args()
	if len(remaining) == 0 {
		return newCommandError("MISSING_ARGUMENT", "command is required", nil)
	}

	cfgPath := cfgPathFlag
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultConfigPath()
		if err != nil {
			return newCommandError("CONFIG_ERROR", "failed to determine default config path", err)
		}
	} else {
		var err error
		cfgPath, err = pathutil.ExpandUser(cfgPath)
		if err != nil {
			return newCommandError("CONFIG_ERROR", "failed to expand config path", err)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return newCommandError("CONFIG_ERROR", "failed to load configuration", err)
	}

	switch verbosity.count {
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

	cmd, cmdArgs := remaining[0], remaining[1:]

	switch cmd {
	case "pull":
		return runPull(ctx, env, cmdArgs)
	case "view":
		return runView(ctx, env, cmdArgs)
	case "version":
		fmt.Printf("mailhako-desk %s (commit %s, built %s)\n", version, commit, date)
		return nil
	default:
		return newCommandError("INVALID_ARGUMENT", fmt.Sprintf("unknown command %q", cmd), nil)
	}
}

func runPull(ctx context.Context, env environment, args []string) error {
	flags := flag.NewFlagSet("pull", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	var agoStr string
	flags.StringVar(&agoStr, "ago", "", "duration (e.g. 30d, 12h, 5m)")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printPullUsage()
			return nil
		}
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	if strings.TrimSpace(agoStr) == "" {
		return newCommandError("MISSING_ARGUMENT", "--ago is required", nil)
	}

	duration, err := parseAgo(agoStr)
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

func runView(ctx context.Context, env environment, args []string) error {
	flags := flag.NewFlagSet("view", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	var messageID string
	var agoStr string
	var subject string
	var limit int

	flags.StringVar(&messageID, "message-id", "", "show a specific message")
	flags.StringVar(&agoStr, "ago", "", "list messages received within the duration (e.g. 7d)")
	flags.StringVar(&subject, "subject", "", "filter listed messages by subject substring")
	flags.IntVar(&limit, "limit", 50, "maximum number of messages to display")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printViewUsage()
			return nil
		}
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	repo, err := env.openRepository(ctx)
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to open database", err)
	}
	defer repo.Close()

	store, err := env.newStore()
	if err != nil {
		return newCommandError("INTERNAL_ERROR", "failed to initialise storage", err)
	}

	if strings.TrimSpace(messageID) != "" {
		limitChanged := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "limit" {
				limitChanged = true
			}
		})
		if strings.TrimSpace(agoStr) != "" || strings.TrimSpace(subject) != "" || limitChanged {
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

	if strings.TrimSpace(agoStr) == "" {
		return newCommandError("MISSING_ARGUMENT", "--ago is required when --message-id is not set", nil)
	}
	if limit <= 0 {
		return newCommandError("INVALID_ARGUMENT", "--limit must be positive", nil)
	}

	duration, err := parseAgo(agoStr)
	if err != nil {
		return newCommandError("INVALID_ARGUMENT", err.Error(), err)
	}

	since := time.Now().Add(-duration)

	emails, err := repo.ListEmailsSince(ctx, since, subject, limit)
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

type verbosityFlag struct {
	count int
}

func (v *verbosityFlag) String() string {
	return fmt.Sprint(v.count)
}

func (v *verbosityFlag) Set(_ string) error {
	v.count++
	return nil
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
	num := 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number")
		}
		num = num*10 + int(r-'0')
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

func printRootUsage() {
	fmt.Println("Usage: mailhako-desk [global options] <command> [command options]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  pull       Fetch new emails")
	fmt.Println("  view       View stored emails")
	fmt.Println("  version    Show version information")
	fmt.Println()
	fmt.Println("Global options:")
	fmt.Println("  --config <path>   Specify configuration file path")
	fmt.Println("  -v, -vv, --verbose  Increase log verbosity")
	fmt.Println("  --version        Print version and exit")
}

func printPullUsage() {
	fmt.Println("Usage: mailhako-desk pull --ago <duration>")
	fmt.Println("  --ago <duration>   Duration such as 30d, 12h, 45m")
}

func printViewUsage() {
	fmt.Println("Usage: mailhako-desk view [options]")
	fmt.Println("  --message-id <id>   Show a specific message")
	fmt.Println("  --ago <duration>    List messages within the duration")
	fmt.Println("  --subject <text>    Filter listed messages by subject")
	fmt.Println("  --limit <number>    Maximum messages to display (default 50)")
}
