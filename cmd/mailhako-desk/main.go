package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/logging"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	configPath := flag.String("config", "", "path to configuration file (default: ~/.config/mailhako-desk/config.yaml)")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultConfigPath()
		if err != nil {
			log.Fatalf("failed to determine default config path: %v", err)
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	logger, err := logging.NewLogger(cfg.Logging)
	if err != nil {
		log.Fatalf("failed to initialize logger: %v", err)
	}

	credentialsPath := cfg.Gmail.CredentialsPath
	if credentialsPath == "" {
		credentialsPath, err = auth.DefaultCredentialsPath()
		if err != nil {
			log.Fatalf("failed to determine credentials path: %v", err)
		}
	}

	credManager, err := auth.NewGoogleCredentialManager(cfg.Gmail)
	if err != nil {
		log.Fatalf("failed to initialise credential manager: %v", err)
	}

	logger.Info("mailhako-desk initialised",
		"version", version,
		"commit", commit,
		"date", date,
		"configPath", cfgPath,
		"credentialsPath", credentialsPath,
		"credentialsConfigured", credManager != nil,
	)

	fmt.Println("mailhako-desk skeleton ready")
	os.Exit(0)
}
