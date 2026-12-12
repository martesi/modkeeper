package main

import (
	"log"
	"log/slog"
	"os"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/logging"
)

func main() {
	if handled, err := runNativeTestNetworkProbe(); handled {
		if err != nil {
			log.Printf("modkeeper: native E2E network policy probe failed: %v", err)
			os.Exit(1)
		}
		log.Print("modkeeper: native E2E network policy probe passed")
		return
	}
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
