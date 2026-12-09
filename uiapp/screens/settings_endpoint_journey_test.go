package screens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

type gatedEndpointBackend struct {
	uiapp.Backend
	submitted chan string
	release   chan struct{}
}

func (b *gatedEndpointBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	b.submitted <- settings.ForgeEndpoint
	<-b.release
	return b.Backend.SaveSettings(settings)
}

func endpointSaveJourneyChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
	const savedEndpoint = "https://forge.example/api"
	const editedEndpoint = "https://temporary.example/api"
	desktop := uiapp.NewDesktopBackend(fixture.App, nil)
	settings, err := desktop.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = savedEndpoint
	if _, err := desktop.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	gate := &gatedEndpointBackend{Backend: desktop, submitted: make(chan string, 2), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(gate.release) })
	t.Cleanup(release)
	screen, err := NewSettings(gate)
	if err != nil {
		t.Fatal(err)
	}
	completed := make(chan error, 2)
	screen.SetAsyncCompletionHookForTesting(func(err error) { completed <- err })
	tester := ui.NewTester(screen.View, 900, 700)
	editEndpoint := func(value string) {
		t.Helper()
		field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
		if !ok || field.Disabled {
			t.Fatalf("Forge endpoint field is not editable: %+v", field)
		}
		tester.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
		field, ok = tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
		if !ok || field.Value != value {
			t.Fatalf("visible endpoint = %q, want %q", field.Value, value)
		}
	}
	checkSave := func(disabled bool) {
		t.Helper()
		save, ok := tester.AccessByRole(ui.RoleButton, "Save")
		if !ok || save.Disabled != disabled {
			t.Fatalf("Save disabled = %v, want %v (present=%v)", save.Disabled, disabled, ok)
		}
	}
	submit := func(want string) {
		t.Helper()
		if err := tester.Click("Save"); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-gate.submitted:
			if got != want {
				t.Fatalf("submitted endpoint = %q, want visible value %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("endpoint was not submitted")
		}
	}
	awaitSave := func(want string) {
		t.Helper()
		select {
		case err := <-completed:
			if err != nil {
				t.Fatalf("endpoint save and appearance wrapper failed: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("endpoint save wrapper did not signal completion")
		}
		got, err := desktop.GetSettings()
		if err != nil || got.ForgeEndpoint != want {
			t.Fatalf("persisted endpoint = %q, want %q: %v", got.ForgeEndpoint, want, err)
		}
		tester.Frame()
	}

	editEndpoint(editedEndpoint)
	checkSave(false)
	editEndpoint(savedEndpoint)
	checkSave(true)

	editEndpoint(editedEndpoint)
	submit(editedEndpoint)
	editEndpoint(savedEndpoint)
	checkSave(true)
	release()
	awaitSave(editedEndpoint)
	field, ok := tester.AccessByRole(ui.RoleTextField, "Forge endpoint")
	if !ok || field.Value != savedEndpoint {
		t.Fatalf("save completion replaced the newer visible endpoint: %+v", field)
	}
	checkSave(false)
	submit(savedEndpoint)
	awaitSave(savedEndpoint)
	checkSave(true)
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
