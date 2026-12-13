//go:build e2e && !server

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopRootRegistryMatchRejectsProviderSwitchDuringDispatch(t *testing.T) {
	withRegistryMatchSandbox(t, registryMatchProviderJourney)
}

type registryMatchProvider struct {
	server                                            *httptest.Server
	requests, archiveReads, detailReads, versionReads atomic.Int32
}

func newRegistryMatchProvider(t *testing.T, name, guid string) *registryMatchProvider {
	t.Helper()
	p := new(registryMatchProvider)
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			if r.URL.Query().Get("query") != "provider collision exact" {
				fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
				return
			}
			fmt.Fprintf(w, `{"data":[{"id":51,"guid":%q,"name":%q,"slug":"provider-collision"}],"meta":{"current_page":1,"last_page":1}}`, guid, name)
		case "/addons":
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/51":
			p.detailReads.Add(1)
			fmt.Fprintf(w, `{"data":{"id":51,"guid":%q,"name":%q,"slug":"provider-collision","description":%q}}`, guid, name, "Synthetic release at "+name)
		case "/mod/51/versions":
			p.versionReads.Add(1)
			fmt.Fprintf(w, `{"data":[{"id":5101,"version":"2.4.6","link":%q,"content_length":128,"spt_version_constraint":"^4.0.0"}],"meta":{"current_page":1,"last_page":1}}`, "http://"+r.Host+"/archive.zip")
		case "/archive.zip":
			p.archiveReads.Add(1)
			http.Error(w, "Match must not download an archive", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(p.server.Close)
	return p
}

func registryMatchProviderJourney(t *testing.T, root string) {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(f *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(f.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(f.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Forge provider event: %v", err)
			})
		})
	})
	archive := fixture.WriteArchive("local-forge-match", "payload.txt")
	fixture.InstallArchives(archive)
	workspace := fixture.Workspace()
	library := *workspace.ActiveLibraryID
	local := workspace.ModsByLibraryID[library][0]
	manifestPath := filepath.Join(fixture.Env.Root, "library", "manifest.toml")
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	initialManifest, initialArchive := read(manifestPath), read(archive)
	payload := filepath.Join(*local.InstalledPath, "SPT", "user", "mods", "local-forge-match", "payload.txt")
	initialPayload := read(payload)

	const nameA, nameB = "Provider A Atlas", "Provider B Orbit"
	const guidA, guidB = "fixture-provider-a-atlas", "fixture-provider-b-orbit"
	a, b := newRegistryMatchProvider(t, nameA, guidA), newRegistryMatchProvider(t, nameB, guidB)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	setProvider := func(endpoint string) {
		t.Helper()
		settings.ForgeEndpoint = endpoint
		if _, err := fixture.App.SaveSettings(settings); err != nil {
			t.Fatal(err)
		}
	}
	setProvider(a.server.URL)
	assertLibrary := fixture.App.Forge.Hooks.AssertLibrary
	entered, released := make(chan struct{}), make(chan struct{})
	releaseMatch := sync.OnceFunc(func() { close(released) })
	defer releaseMatch()
	var hooked atomic.Bool
	fixture.App.Forge.Hooks.AssertLibrary = func(libraryID string) error {
		err := assertLibrary(libraryID)
		if err == nil && !hooked.Swap(true) {
			close(entered)
			<-released
		}
		return err
	}

	var state *screens.RegistryState
	results := make(chan error, 1)
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(s *screens.RegistryState) {
			state = s
			s.SetMatchCompletionHookForTesting(func(err error) { results <- err })
		})
	})
	defer func() {
		releaseMatch()
		if state != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
				t.Errorf("Registry still running before fixture cleanup: %v", err)
			}
		}
	}()
	open := func(name string) *ui.Tester {
		t.Helper()
		tester := ui.NewTester(RootView(appBackend, bus), 1200, 800)
		waitForDesktopRootWorkspace(t, tester, bus)
		if err := tester.Click("Registry"); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click("Search Forge"); err != nil {
			t.Fatal(err)
		}
		tester.Type("provider collision exact")
		if !waitForDesktopRootText(t, tester, name) {
			t.Fatalf("provider %q result not rendered: %q", name, tester.Texts())
		}
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
		if !waitForDesktopRootText(t, tester, "Synthetic release at "+name) || !waitForDesktopRootText(t, tester, "v2.4.6") {
			t.Fatalf("provider %q version not rendered: %q", name, tester.Texts())
		}
		return tester
	}
	click := func(tester *ui.Tester, label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; %q", label, err, tester.Texts())
		}
	}
	stage := func(tester *ui.Tester) {
		t.Helper()
		click(tester, locales.RegistryDetailMatchVersion("2.4.6"))
		picker, ok := tester.AccessByRole(ui.RolePopUpButton, locales.RegistryDetailMatchExistingInstallLabel())
		if !ok || picker.Offscreen {
			t.Fatal("local mod selector unavailable")
		}
		tester.ClickAt(ui.Point{X: picker.Bounds.X + picker.Bounds.W/2, Y: picker.Bounds.Y + picker.Bounds.H/2})
		click(tester, local.Name)
	}
	await := func() error {
		t.Helper()
		select {
		case err := <-results:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("Match did not complete through production root")
			return nil
		}
	}
	tester := open(nameA)
	stage(tester)
	writeRegistryMatchProviderProof(t, tester, "provider-a-selected.png")
	click(tester, locales.RegistryDetailMatchConfirm())
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Match never reached the real backend admission boundary")
	}
	// The click was already admitted by the rendered A scope; only now does
	// persisted configuration move to B, which has the very same numeric IDs.
	setProvider(b.server.URL)
	releaseMatch()
	err = await()
	matched := registryMatchMod(t, fixture.Workspace(), library, local.ID)
	if err == nil {
		if matched.ForgeGUID == nil || *matched.ForgeGUID != guidB {
			t.Fatalf("unexpected result after provider replaced: %+v", matched)
		}
		proof := open(nameB)
		if !waitForRegistryMatchRendered(t, proof, "v2.4.6", locales.RegistryDetailMatchedVersion("2.4.6")) {
			t.Fatalf("could not render B's incorrect Matched state: %q", proof.Texts())
		}
		writeRegistryMatchProviderProof(t, proof, "provider-race-before.png")
		t.Fatalf("stale Match on A linked B instead: GUID=%q, B detail/versions=%d/%d", *matched.ForgeGUID, b.detailReads.Load(), b.versionReads.Load())
	}
	assertBlocked := func(err error) {
		t.Helper()
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != models.ForgeMatchProviderChanged {
			t.Fatalf("wrong stale-binding error: %v", err)
		}
		if b.requests.Load() != 0 {
			t.Fatalf("stale request contacted B: total=%d detail=%d versions=%d", b.requests.Load(), b.detailReads.Load(), b.versionReads.Load())
		}
		local := registryMatchMod(t, fixture.Workspace(), library, local.ID)
		if local.ForgeGUID != nil || local.ForgeID != nil || local.ForgeVersionID != nil ||
			local.Source == nil || *local.Source != models.ModSourceLocal ||
			!bytes.Equal(initialManifest, read(manifestPath)) || !bytes.Equal(initialArchive, read(archive)) || !bytes.Equal(initialPayload, read(payload)) {
			t.Fatalf("stale Match changed local metadata or files: %+v", local)
		}
	}
	assertBlocked(err)
	if !waitForDesktopRootText(t, tester, "Forge provider changed") {
		t.Fatalf("blocked Match error not visible in Registry: %q", tester.Texts())
	}
	// Still on the original cached A detail, another explicit confirmation
	// must not retry against B or quietly bind B's reused numeric IDs.
	stage(tester)
	click(tester, locales.RegistryDetailMatchConfirm())
	assertBlocked(await())
	writeRegistryMatchProviderProof(t, tester, "provider-race-blocked.png")
	fresh := open(nameB)
	button, ok := fresh.AccessByRole(ui.RoleButton, locales.RegistryDetailMatchVersion("2.4.6"))
	if !ok || button.Disabled {
		t.Fatalf("B incorrectly appears matched after rejection: %+v", button)
	}
	writeRegistryMatchProviderProof(t, fresh, "provider-race-after.png")
	stage(fresh)
	click(fresh, locales.RegistryDetailMatchConfirm())
	if err := await(); err != nil {
		t.Fatalf("fresh B Match failed: %v", err)
	}
	if !waitForRegistryMatchRendered(t, fresh, "v2.4.6", locales.RegistryDetailMatchedVersion("2.4.6")) {
		t.Fatalf("fresh B did not render Matched: %q", fresh.Texts())
	}
	writeRegistryMatchProviderProof(t, fresh, "provider-race-fresh-confirmed.png")
	now := registryMatchMod(t, fixture.Workspace(), library, local.ID)
	if now.ForgeGUID == nil || *now.ForgeGUID != guidB || now.ForgeID == nil || *now.ForgeID != 51 ||
		now.ForgeVersionID == nil || *now.ForgeVersionID != 5101 || bytes.Equal(initialManifest, read(manifestPath)) ||
		a.archiveReads.Load() != 0 || b.archiveReads.Load() != 0 ||
		!bytes.Equal(initialArchive, read(archive)) || !bytes.Equal(initialPayload, read(payload)) {
		t.Fatalf("fresh B Match violated identity, metadata-only, or archive boundaries: %+v", now)
	}
}

func writeRegistryMatchProviderProof(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MODKEEPER_MATCH_PROVIDER_PROOF_DIR")
	if dir == "" {
		return
	}
	tester.MoveTo(ui.Point{})
	tester.Frame()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tester.Image()); err != nil {
		t.Fatal(err)
	}
}
