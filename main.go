package main

import (
	"log"
	"log/slog"
	"os"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/logging"
)

func main() {
	appBackend := backend.NewApp()
	if serverBuild {
		runPlatform(appBackend)
		return
	}
	logger, closeLog := logging.New(appBackend.ConfigPath, os.Stderr)
	defer closeLog()
	if logger != nil {
		slog.SetDefault(logger)
	}
	if appBackend.InitErr != nil {
		log.Printf("modkeeper: config/library initialization failed: %v", appBackend.InitErr)
	}
	runPlatform(appBackend)
}
