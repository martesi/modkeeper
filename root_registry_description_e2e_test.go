//go:build e2e && !server

package main

import (
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHeadlessProductionDesktopRootRegistryRendersForgeDescriptions(t *testing.T) {
	withRegistryMatchSandbox(t, verifyRegistryDescriptions)
}

func verifyRegistryDescriptions(t *testing.T, root string) {
	const setup = "https://example.com/setup"
	const changes = "https://example.com/changes"
	const body = `<p>Explore <strong>Night Patrol</strong> &amp; keep your kit.</p><ul><li>New routes</li><li>Night signals</li></ul><p>Read the <a href="` + setup + `">setup guide</a>.</p>`
	const notes = `<p><em>Release notes</em><br>Improved tracking.</p><p><a href="` + changes + `">Full changes</a> · <a href="javascript:example">Unsafe link</a></p>`
	tester := mountRegistryDescription(t, root, 1200, 800, body, notes)
	rendered := strings.Join(tester.Texts(), "\n")
	for _, text := range []string{"Explore Night Patrol & keep your kit.", "• New routes\n• Night signals", "Release notes\nImproved tracking.", "Unsafe link"} {
		if !strings.Contains(rendered, text) {
			t.Errorf("missing formatted text %q in UI: %q", text, rendered)
		}
	}
	for _, text := range []string{"<p>", "hidden script text", "description-resource.png", "release-resource.html"} {
		if strings.Contains(rendered, text) {
			t.Errorf("HTML markup/content %q leaked into the UI", text)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleLink, "Unsafe link"); ok {
		t.Error("unsafe URL became actionable")
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("rendering automatically opened URLs: %q", urls)
	}
	writeRegistryDescriptionProof(t, tester)
	for _, item := range []struct{ label, url string }{{"setup guide", setup}, {"Full changes", changes}} {
		link, ok := tester.AccessByRole(ui.RoleLink, item.label)
		if !ok || link.Offscreen || link.Value != item.url {
			t.Fatalf("missing visible safe %q link: %+v", item.label, link)
		}
		tester.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	}
	if urls := tester.OpenedURLs(); len(urls) != 2 || urls[0] != setup || urls[1] != changes {
		t.Fatalf("deliberate activation dispatched wrong URLs: %q", urls)
	}
}

type registryDescriptionRelease struct {
	id                               int
	version, constraint, description string
}

func mountRegistryDescription(t *testing.T, root string, width, height float32, body, release string, extra ...registryDescriptionRelease) *ui.Tester {
	t.Helper()
	desktopTaskStateDir = filepath.Join(root, "task-state")
	bus := uiapp.NewEventBus()
	var appBackend uiapp.Backend
	fixture := testkit.NewFixtureAtWithAppSetup(t, filepath.Join(root, "app"), func(fixture *testkit.Fixture) func() {
		appBackend = uiapp.NewDesktopBackend(fixture.App, bus)
		return bus.Observe(func(event uiapp.Event) {
			testkit.RecordBusEvent(fixture.Events, event.Kind, event.Sequence, event.Data, func(err error) {
				t.Errorf("record production Registry description event: %v", err)
			})
		})
	})
	fixture.InstallArchives(fixture.WriteArchive("Local Patrol Mod", "entry.dll"))
	const name = "Night Patrol Fixture"
	var mu sync.Mutex
	var unexpected []string
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const metadata = `{"current_page":1,"last_page":1}`
		switch r.URL.Path {
		case "/mods":
			_, _ = w.Write([]byte(`{"data":[{"id":51,"guid":"patrol-fixture","name":"` + name + `","slug":"night-patrol"}],"meta":` + metadata + `}`))
		case "/addons":
			_, _ = w.Write([]byte(`{"data":[],"meta":` + metadata + `}`))
		case "/mod/51":
			description := body + `<img src="http://` + r.Host + `/description-resource.png">`
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"id": 51, "guid": "patrol-fixture", "name": name, "slug": "night-patrol", "description": description,
			}})
		case "/mod/51/versions":
			notes := release + `<iframe src="http://` + r.Host + `/release-resource.html"></iframe><script>hidden script text</script>`
			var versions []map[string]any
			for _, v := range append([]registryDescriptionRelease{{5101, "2.4.6", "^4.0.0", notes}}, extra...) {
				versions = append(versions, map[string]any{"id": v.id, "version": v.version, "link": "http://" + r.Host + "/archive-" + v.version + ".zip",
					"content_length": 128, "spt_version_constraint": v.constraint, "description": v.description})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": versions, "meta": json.RawMessage(metadata)})
		default:
			mu.Lock()
			unexpected = append(unexpected, r.Method+" "+r.URL.Path)
			mu.Unlock()
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(forge.Close)
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = forge.URL
	settings.Theme = config.ThemeLight
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatalf("configure synthetic Forge: %v", err)
	}
	if err := fixture.App.Library.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	var registry *screens.RegistryState
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		return desktopRootScreensWithRegistryHook(b, bus, manage, func(state *screens.RegistryState) {
			registry = state
		})
	})
	t.Cleanup(func() {
		if registry != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := registry.WaitForAsyncWorkForTesting(ctx); err != nil {
				t.Errorf("drain Registry fixture work: %v", err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if len(unexpected) != 0 {
			t.Errorf("rendering/activation requested HTML resources or other unexpected paths: %q", unexpected)
		}
	})
	tester := ui.NewTester(RootView(appBackend, bus), width, height)
	waitForDesktopRootWorkspace(t, tester, bus)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q: %v; UI=%q", label, err, tester.Texts())
		}
	}
	click("Registry")
	if !waitForDesktopRootText(t, tester, name) {
		t.Fatalf("synthetic Forge result did not load: %q", tester.Texts())
	}
	click(name)
	if !waitForDesktopRootText(t, tester, "v2.4.6") {
		t.Fatalf("synthetic Forge release did not load: %q", tester.Texts())
	}

	return tester
}

func writeRegistryDescriptionProof(t *testing.T, tester *ui.Tester) {
	t.Helper()
	out := os.Getenv("MODKEEPER_REGISTRY_DESCRIPTION_PROOF")
	if out == "" {
		return
	}
	tester.MoveTo(ui.Point{})
	tester.Frame()
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(f, tester.Image())
	closeErr := f.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
