//go:build !js

package screens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const endpointJourneyRootEnv = "MODKEEPER_NATIVE_ENDPOINT_ROOT"
const endpointJourneyNonceEnv = "MODKEEPER_NATIVE_ENDPOINT_NONCE"

func TestSettingsSaveAndDraft(t *testing.T) {
	root := os.Getenv(endpointJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createEndpointSandboxMarker(t, root)
		runEndpointSaveChild(t, root, nonce)
		verifyEndpointAfterChildExit(t, root)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("endpoint child root must be absolute, got %q", root)
	}
	validateEndpointSandbox(t, root, os.Getenv(endpointJourneyNonceEnv))
	endpointSaveJourneyChild(t, root)
}

func createEndpointSandboxMarker(t *testing.T, root string) string {
	t.Helper()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-endpoint-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	return nonce
}

func validateEndpointSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	marker, err := os.ReadFile(filepath.Join(root, ".native-endpoint-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("endpoint child marker has no parent-owned fixture proof at %q: %v", root, err)
	}
}

func runEndpointSaveChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSettingsSaveAndDraft$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != endpointJourneyRootEnv && key != endpointJourneyNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, endpointJourneyRootEnv+"="+root, endpointJourneyNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded endpoint-save process exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("endpoint-save subprocess failed: %v\n%s", err, output)
	}
}

func endpointSaveJourneyChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
	screen, err := NewSettings(uiapp.NewDesktopBackend(fixture.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	completed := make(chan error, 1)
	screen.SetAsyncCompletionHookForTesting(func(err error) { completed <- err })
	tester := ui.NewTester(screen.View, 900, 700)
	field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok {
		t.Fatal("Forge endpoint field is not accessible")
	}
	tester.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tester.Type("https://forge.example/api")
	if err := tester.Click("Save"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-completed:
		if err != nil {
			t.Fatalf("endpoint save and appearance wrapper failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("endpoint save wrapper did not signal completion")
	}
	saved, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	screen.mu.Lock()
	endpoint, draft, dirty := screen.endpoint, screen.endpointDraft, screen.endpointDirty
	screen.mu.Unlock()
	if saved.ForgeEndpoint != "https://forge.example/api" || dirty || draft != "" || endpoint != saved.ForgeEndpoint {
		t.Fatalf("endpoint save state: backend=%q endpoint=%q draft=%q dirty=%v", saved.ForgeEndpoint, endpoint, draft, dirty)
	}
}

func verifyEndpointAfterChildExit(t *testing.T, root string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open endpoint fixture in fresh process: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start reopened endpoint fixture: %v", err)
	}
	defer app.Library.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Library.Registry.WaitForStartupLoad(ctx); err != nil {
		t.Fatalf("wait for reopened endpoint backend: %v", err)
	}
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.ForgeEndpoint != "https://forge.example/api" {
		t.Fatalf("endpoint after child exit = %q", settings.ForgeEndpoint)
	}
	if settings.Theme == config.ThemeDark {
		t.Fatal("endpoint journey unexpectedly changed the theme")
	}
}
