//go:build !js

package uiapp_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const settingsJourneyRootEnv = "MODKEEPER_NATIVE_SETTINGS_ROOT"
const settingsJourneyNonceEnv = "MODKEEPER_NATIVE_SETTINGS_NONCE"

func TestNativeHeadlessSettingsPersistsThemeThroughRealBackend(t *testing.T) {
	root := os.Getenv(settingsJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createSettingsSandboxMarker(t, root)
		runSettingsSaveChild(t, root, nonce)
		verifySettingsAfterChildExit(t, root)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("settings child root must be absolute, got %q", root)
	}
	validateSettingsSandbox(t, root, os.Getenv(settingsJourneyNonceEnv))
	settingsSaveJourneyChild(t, root)
}

func createSettingsSandboxMarker(t *testing.T, root string) string {
	t.Helper()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-settings-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	return nonce
}

func validateSettingsSandbox(t *testing.T, root, nonce string) {
	t.Helper()
	marker, err := os.ReadFile(filepath.Join(root, ".native-settings-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("settings child marker has no parent-created fixture proof at %q: %v", root, err)
	}
}

func runSettingsSaveChild(t *testing.T, root, nonce string) {
	runSettingsChild(t, root, nonce, "TestNativeHeadlessSettingsPersistsThemeThroughRealBackend")
}

func runSettingsChild(t *testing.T, root, nonce, testName string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+testName+"$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != settingsJourneyRootEnv && key != settingsJourneyNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, settingsJourneyRootEnv+"="+root, settingsJourneyNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded settings-save process exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("settings-save subprocess failed: %v\n%s", err, output)
	}
}

func settingsSaveJourneyChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
	screen, err := screens.NewSettings(uiapp.NewDesktopBackend(fixture.App, nil))
	if err != nil {
		t.Fatal(err)
	}
	var callbackCalled atomic.Bool
	screen.OnSettingsChanged = func(config.AppSettings) { callbackCalled.Store(true) }
	completed := make(chan error, 1)
	screen.SetAsyncCompletionHookForTesting(func(err error) {
		if !callbackCalled.Load() {
			t.Error("settings completion fired before appearance callback")
		}
		completed <- err
	})
	view := testkit.NewView(t, screen.View, 1000, 800)
	view.RequireText(t, "App Theme")
	view.ClickWhenVisible(t, "Dark")
	select {
	case err := <-completed:
		if err != nil {
			t.Fatalf("settings save and appearance wrapper failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("settings save wrapper did not signal completion")
	}
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Theme != config.ThemeDark {
		t.Fatalf("theme did not persist through real backend: %+v", settings)
	}
}

func verifySettingsAfterChildExit(t *testing.T, root string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open settings fixture in fresh process: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start reopened settings fixture: %v", err)
	}
	defer app.Library.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Library.Registry.WaitForStartupLoad(ctx); err != nil {
		t.Fatalf("wait for reopened settings backend: %v", err)
	}
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Theme != config.ThemeDark {
		t.Fatalf("theme after child exit = %q, want dark", settings.Theme)
	}
	reopened, err := screens.NewSettings(uiapp.NewDesktopBackend(app, nil))
	if err != nil {
		t.Fatal(err)
	}
	reopenedTester := ui.NewTester(reopened.View, 1000, 800)
	selected, found := reopenedTester.AccessByRole(ui.RoleRadio, "Dark")
	if !found || !selected.Checked || !reopenedTester.HasText("App Theme") {
		t.Fatalf("fresh-process Settings screen did not render Dark selected: access=%+v found=%v texts=%q", selected, found, reopenedTester.Texts())
	}
}
