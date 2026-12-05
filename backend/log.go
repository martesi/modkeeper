package backend

import (
	"log/slog"
)

// Log writes a frontend diagnostic through the process logger. The slog logger
// is always available, so this returns nil after the diagnostic is emitted.
func (a *App) Log(message string) error {
	slog.Info(message, "source", "frontend")
	return nil
}
