//go:build linux

package native

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/store"
	"github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp/testkit"
)

// Exercise the built GTK window, not a Tester. The source-build/network
// probe, Xvfb identity and window PID guards are the same as for Sync.
func TestNativeRegistryDrawer(t *testing.T) {
	cli := requiredEnv(t, "MYGO_AUTOMATION_BINARY")
	t.Setenv(testnetwork.PolicyEnv, testnetwork.PolicyLoopback)
	binary := trustedNativeE2EBinary(t)
	xserver := requireIsolatedXvfb(t)
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err != nil || real != root {
		t.Fatalf("expected a real temporary root: %q (%v)", real, err)
	}
	for _, name := range []string{"config", "data", "cache", "state", "runtime", "tmp", "hook"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	item := `{"id":51,"name":"Night Flight","guid":"night-flight","slug":"night-flight","description":"` + strings.Repeat("<p>Follow the marked route and return to the main checkpoint.</p>", 35) + `"}`
	const meta = `"meta":{"current_page":1,"last_page":1}`
	var unexpected atomic.Int32
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[`+item+`],`+meta+`}`)
		case "/addons":
			fmt.Fprint(w, `{"data":[],`+meta+`}`)
		case "/mod/51":
			fmt.Fprint(w, `{"data":`+item+`}`)
		case "/mod/51/versions":
			fmt.Fprintf(w, `{"data":[{"id":5101,"version":"1.0.1","link":"http://%s/archive.zip","content_length":128,"spt_version_constraint":"^4.0.0"}],`+meta+`}`, r.Host)
		default:
			unexpected.Add(1)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(forge.Close)
	fixture := testkit.NewFixtureAt(t, filepath.Join(root, "fixture"))
	fixture.InstallArchives(fixture.WriteArchive("Local Pilot", "entry.dll"))
	config, err := store.LoadFrom(fixture.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	config.Settings.ForgeEndpoint = forge.URL
	if err := store.SaveTo(filepath.Join(root, "config", "Modkeeper", "config.toml"), config); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "automation.sock")
	if len(socket) >= 108 {
		t.Fatalf("automation socket exceeds Unix path limit: %q", socket)
	}
	app, done, output := startContainedSyncApp(t, binary, root, socket, filepath.Join(root, "hook"))
	openContainedSyncSocket(t, cli, root, socket, done, output)
	const (
		nav         = `[button] "Registry"`
		trigger     = `[button] "Night Flight"`
		results     = `[scroll] "Registry results"`
		dialog      = `[dialog] "Registry details"`
		choose      = `[button] "Choose version"`
		install     = `[button] "Install 1.0.1"`
		closeButton = `[button] "Close details"`
	)
	tree := waitManageRouteTree(t, cli, root, "fixture library", func(tree string) bool { return strings.Contains(tree, nav) && strings.Contains(tree, "Local Pilot") })
	window := xdotoolWindow(t, xserver, app.Process.Pid)
	assertWindowSize(t, window, 1200, 800)
	click := func(selector string) { clickSemantic(t, xserver, app.Process.Pid, window, tree, selector) }
	click(nav)
	tree = waitManageRouteTree(t, cli, root, "synthetic Forge results", func(tree string) bool { return strings.Count(tree, trigger) == 1 && strings.Count(tree, results) == 1 })
	grid := semanticBounds(t, tree, results)
	click(trigger)
	waitPanel := func(want semanticRect) string {
		t.Helper()
		return waitManageRouteTree(t, cli, root, "settled Registry drawer", func(tree string) bool {
			if strings.Count(tree, dialog) != 1 || strings.Count(tree, closeButton) != 1 || !semanticFocused(tree, closeButton) || !strings.Contains(tree, choose) || strings.Contains(tree, install) {
				return false
			}
			// A native snapshot can precede layout or still show the
			// transition. Poll for final geometry rather than failing on
			// the first transient accessibility node.
			for _, line := range strings.Split(tree, "\n") {
				if strings.Contains(line, dialog) {
					_, raw, _ := strings.Cut(line, "bounds=")
					var got semanticRect
					n, err := fmt.Sscanf(raw, "%f,%f,%fx%f", &got.x, &got.y, &got.width, &got.height)
					return err == nil && n == 4 && got == want
				}
			}
			return false
		})
	}
	tree = waitPanel(semanticRect{740, 44, 460, 756})
	// Version actions stay out of the reading surface until requested.
	for _, step := range []struct {
		action, next string
		width        float64
	}{
		{`[button] "Expand"`, `[button] "Collapse"`, 1152},
		{`[button] "Collapse"`, `[button] "Expand"`, 460},
	} {
		click(step.action)
		tree = waitManageRouteTree(t, cli, root, step.next, func(tree string) bool {
			return strings.Contains(tree, step.next) && semanticBounds(t, tree, dialog).width == step.width
		})
		if semanticBounds(t, tree, results) != grid {
			t.Fatal("expanding drawer resized results")
		}
	}
	click(choose)
	tree = waitManageRouteTree(t, cli, root, "release sheet", func(tree string) bool {
		return strings.Contains(tree, install) && strings.Contains(tree, `[button] "Match version 1.0.1"`)
	})
	xdotoolInput(t, xserver, app.Process.Pid, window, "key", "Escape")
	tree = waitManageRouteTree(t, cli, root, "close sheet", func(tree string) bool { return semanticFocused(tree, choose) && !strings.Contains(tree, install) })
	click(closeButton)
	tree = waitManageRouteTree(t, cli, root, "return to results", func(tree string) bool { return !strings.Contains(tree, dialog) && semanticFocused(tree, trigger) })
	click(trigger)
	tree = waitPanel(semanticRect{740, 44, 460, 756})
	const (
		detailScroll = `[scroll] "Registry detail content"`
		sheetScroll  = `[scroll] "Select a release"`
	)
	detailInset := func(tree string) float64 {
		return semanticBounds(t, tree, `[text] "Follow the marked route`).x - semanticBounds(t, tree, detailScroll).x
	}
	assertInset := func(label string, got, want float64) {
		t.Helper()
		if got != want {
			t.Errorf("%s: inset = %v, want %v", label, got, want)
		}
	}
	assertInset("wide detail", detailInset(tree), 20)
	if got := semanticBounds(t, tree, results); got != grid {
		t.Fatalf("opening resized the grid: %+v -> %+v", grid, got)
	}
	xdotoolInput(t, xserver, app.Process.Pid, window, "windowsize", window, "440", "800")
	assertWindowSize(t, window, 440, 800)
	narrow := semanticRect{48, 44, 392, 756}
	tree = waitPanel(narrow)
	assertInset("narrow detail after resize", detailInset(tree), 12)
	click(choose)
	const releaseTitle = `[text] "Select a release"`
	waitSheet := func(want semanticRect) string {
		t.Helper()
		return waitManageRouteTree(t, cli, root, "resized Registry release sheet", func(tree string) bool {
			return strings.Contains(tree, sheetScroll) && strings.Contains(tree, releaseTitle) && strings.Contains(tree, install) &&
				semanticBounds(t, tree, dialog) == want
		})
	}
	assertSheetInset := func(label, tree string, pad float64) {
		t.Helper()
		assertInset(label, semanticBounds(t, tree, releaseTitle).x-semanticBounds(t, tree, sheetScroll).x, pad)
	}
	tree = waitSheet(narrow)
	assertSheetInset("release sheet at 440", tree, 20)
	xdotoolInput(t, xserver, app.Process.Pid, window, "windowsize", window, "1200", "800")
	assertWindowSize(t, window, 1200, 800)
	wide := semanticRect{740, 44, 460, 756}
	tree = waitSheet(wide)
	assertSheetInset("same release sheet at 1200", tree, 20)
	xdotoolInput(t, xserver, app.Process.Pid, window, "windowsize", window, "440", "800")
	assertWindowSize(t, window, 440, 800)
	tree = waitSheet(narrow)
	assertSheetInset("same release sheet back at 440", tree, 20)
	xdotoolInput(t, xserver, app.Process.Pid, window, "key", "Escape")
	tree = waitManageRouteTree(t, cli, root, "close sheet after resize", func(tree string) bool {
		return semanticFocused(tree, choose) && !strings.Contains(tree, install)
	})
	assertInset("detail after closing resized sheet", detailInset(tree), 12)

	xdotoolInput(t, xserver, app.Process.Pid, window, "key", "Escape")
	restored := func(tree string) bool { return !strings.Contains(tree, dialog) && semanticFocused(tree, trigger) }
	tree = waitManageRouteTree(t, cli, root, "Escape restores trigger", restored)
	click(trigger)
	tree = waitPanel(narrow)
	click(closeButton)
	waitManageRouteTree(t, cli, root, "Close restores trigger", restored)
	requestNativeWindowClose(t, xserver, app.Process.Pid, window)
	select {
	case <-done:
		if app.ProcessState.ExitCode() != 0 {
			t.Fatalf("native Registry exited unsuccessfully: %s", output.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("native Registry did not exit")
	}
	if n := unexpected.Load(); n != 0 {
		t.Fatalf("unexpected Forge requests (including downloads): %d", n)
	}
}
