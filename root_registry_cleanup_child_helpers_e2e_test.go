//go:build e2e && !server

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cancelAndReapRegistryCleanupChild(cancel context.CancelFunc, waitDone <-chan error) error {
	cancel()
	return <-waitDone
}

func validateRegistryCleanupChild(root, nonce string) error {
	if !filepath.IsAbs(root) {
		return fmt.Errorf("cleanup child root must be absolute, got %q", root)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("cleanup child root must be a real directory at %q: %v", root, err)
	}
	proof, err := os.ReadFile(filepath.Join(root, registryCleanupChildMarker))
	if err != nil || nonce == "" || string(proof) != nonce {
		return fmt.Errorf("cleanup child has no matching parent-owned sandbox proof at %q: %v", root, err)
	}
	return nil
}

func registryCleanupAppendMarker(root, marker string) error {
	file, err := os.OpenFile(filepath.Join(root, "cleanup-phases"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(file, marker); err != nil {
		return errors.Join(err, file.Close())
	}
	return file.Close()
}

func waitForRegistryCleanupMarker(t *testing.T, root, nonce, marker string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		proof, err := os.ReadFile(filepath.Join(root, registryCleanupChildMarker))
		if err != nil || string(proof) != nonce {
			t.Fatalf("controlled child sandbox proof changed while waiting: %v", err)
		}
		markers := registryCleanupReadMarkers(t, root)
		for _, current := range markers {
			if current == marker {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("controlled child did not record phase %q before %s", marker, timeout)
}

func registryCleanupReadMarkers(t *testing.T, root string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "cleanup-phases"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("read controlled child cleanup phases: %v", err)
	}
	var markers []string
	for _, marker := range strings.Fields(string(data)) {
		markers = append(markers, marker)
	}
	return markers
}

func registryCleanupMarkersEqual(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func assertRegistryCleanupProbeServes(t *testing.T, serverURL string) {
	t.Helper()
	client := http.Client{Timeout: time.Second}
	response, err := client.Get(serverURL + "/probe")
	if err != nil {
		t.Fatalf("Forge fixture stopped serving while Registry drain was held: %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil || response.StatusCode != http.StatusOK || string(body) != "serving" {
		t.Fatalf("Forge probe during held Registry drain: status=%d body=%q read=%v close=%v", response.StatusCode, body, readErr, closeErr)
	}
}
