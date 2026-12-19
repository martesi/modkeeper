//go:build e2e

package deployment

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func e2eSyncBoundary(ctx context.Context) func(string) error {
	dir := os.Getenv("MODKEEPER_E2E_SYNC_HOOK_DIR")
	if dir == "" {
		return nil
	}
	return func(boundary string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		request, err := os.ReadFile(filepath.Join(dir, "pause-at"))
		if err != nil || strings.TrimSpace(string(request)) != boundary {
			return nil
		}
		if err := os.WriteFile(filepath.Join(dir, "reached"), []byte(boundary), 0600); err != nil {
			return err
		}
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		timeout := time.NewTimer(10 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case <-ctx.Done():
				if err := os.WriteFile(filepath.Join(dir, "cancelled"), []byte(boundary), 0600); err != nil {
					return err
				}
				return ctx.Err()
			case <-timeout.C:
				return context.DeadlineExceeded
			case <-ticker.C:
			}
			if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
}
