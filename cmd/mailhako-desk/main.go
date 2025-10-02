package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/logging"
)

var (
	version   = "dev"
	buildTime = ""
	gitCommit = ""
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

	logger.Info("mailhako-desk initialised",
		"version", version,
		"buildTime", buildTime,
		"gitCommit", gitCommit,
		"configPath", cfgPath,
	)

	fmt.Println("mailhako-desk skeleton ready")
	os.Exit(0)
}
