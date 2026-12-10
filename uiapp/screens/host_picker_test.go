package screens

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type fixtureHostPicker struct {
	submitted chan models.InstallModArchivesInput
	list      func(context.Context, string) (uiapp.HostImportDirectory, error)
}

func (b fixtureHostPicker) ListHostImportDirectory(ctx context.Context, path string) (uiapp.HostImportDirectory, error) {
	if b.list != nil {
		return b.list(ctx, path)
	}
	if path == "" {
		path = "home"
	}
	return uiapp.HostImportDirectory{
		Available: true, Root: "/", Path: path,
		Entries: []uiapp.DirectoryEntry{{Name: "mods", IsDir: true}, {Name: "extra.zip"}},
	}, nil
}

func (b fixtureHostPicker) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.submitted <- input
	return &models.OperationAccepted{
		Accepted:        true,
		ClientAttemptID: input.ClientAttemptID, ExecutionID: "fixture-execution",
	}, nil
}

func TestHostPickerSubmitsFoldersAndArchivesAsPaths(t *testing.T) {
	backend := fixtureHostPicker{submitted: make(chan models.InstallModArchivesInput, 1)}
	picker := &HostPicker{Backend: backend, State: uiapp.NewEventBus().SessionState()}
	tester := ui.NewTester(func(c *ui.Context) {
		if ui.Button(c, "Add Mod").Clicked() {
			picker.Open("fixture-library", c.Invalidate)
		}
		picker.View(c, uiapp.Light())
	}, 1000, 800)
	click := func(label string) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			tester.Frame()
			if button, ok := tester.AccessByRole(ui.RoleButton, label); ok && !button.Disabled {
				if err := tester.Click(label); err == nil {
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("missing %q in %q", label, tester.Texts())
			}
			runtime.Gosched()
		}
	}
	click("Add Mod")
	click("Parent folder")
	click("Add mods")
	click("Add extra.zip")
	click("Add 2 mods")
	select {
	case got := <-backend.submitted:
		if got.LibraryID != "fixture-library" || !reflect.DeepEqual(got.ArchivePaths, []string{"mods", "extra.zip"}) {
			t.Fatalf("submitted paths = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("picker did not submit host paths")
	}
}

func TestHostPickerDialogKeepsActionsVisible(t *testing.T) {
	for _, size := range []struct{ width, height int }{{1280, 1024}, {560, 480}} {
		picker := &HostPicker{
			open: true, root: "/", directory: "home",
			selected: []string{"home/extra.zip"},
			entries:  []uiapp.DirectoryEntry{{Name: "extra.zip"}, {Name: "mods", IsDir: true}},
		}
		tester := ui.NewTester(func(c *ui.Context) { picker.View(c, uiapp.Light()) }, size.width, size.height)
		panel, found := tester.AccessByRole(ui.RoleDialog, "Add Mod")
		if !found || panel.Bounds.W != float32(min(640, size.width-48)) ||
			panel.Bounds.Y < 16 || panel.Bounds.Y+panel.Bounds.H > float32(size.height-16) {
			t.Fatalf("%+v: Add Mod panel bounds = %+v (found=%t)", size, panel.Bounds, found)
		}
		for _, label := range []string{"Close Add Mod", "Cancel", "Add 1 mod"} {
			action, ok := tester.AccessByRole(ui.RoleButton, label)
			if !ok || action.Offscreen || action.Bounds.W <= 0 || action.Bounds.H != 32 ||
				action.Bounds.X < panel.Bounds.X || action.Bounds.X+action.Bounds.W > panel.Bounds.X+panel.Bounds.W ||
				action.Bounds.Y < panel.Bounds.Y || action.Bounds.Y+action.Bounds.H > panel.Bounds.Y+panel.Bounds.H {
				t.Errorf("%+v: %s must stay inside the dialog; bounds=%+v (found=%t)", size, label, action.Bounds, ok)
			}
		}
	}
}

func TestHostPickerDisplayPath(t *testing.T) {
	for _, tc := range []struct{ root, relative, want string }{
		{"/", ".", "/"},
		{"/", "home/archive.zip", "/home/archive.zip"},
		{`C:\`, ".", `C:\`},
		{`C:\`, "mods/archive.zip", `C:\mods\archive.zip`},
	} {
		if got := hostPickerDisplayPath(tc.root, tc.relative); got != tc.want {
			t.Errorf("display path (%q, %q) = %q, want %q", tc.root, tc.relative, got, tc.want)
		}
	}
}

func TestHostPickerTypedPathsKeepQueueAndRejectObsoleteListings(t *testing.T) {
	oldStarted := make(chan context.Context, 1)
	releaseOld, oldFinished := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-releaseOld:
		default:
			close(releaseOld)
		}
	}()
	backend := fixtureHostPicker{
		submitted: make(chan models.InstallModArchivesInput, 1),
		list: func(ctx context.Context, directory string) (uiapp.HostImportDirectory, error) {
			switch directory {
			case "":
				return uiapp.HostImportDirectory{Available: true, Root: "/", Path: "home", Entries: []uiapp.DirectoryEntry{{Name: "mods", IsDir: true}, {Name: "extra.zip"}}}, nil
			case "home/old":
				oldStarted <- ctx
				<-releaseOld
				close(oldFinished)
				return uiapp.HostImportDirectory{Available: true, Root: "/", Path: directory, Entries: []uiapp.DirectoryEntry{{Name: "obsolete.zip"}}}, nil
			case "home/mods":
				return uiapp.HostImportDirectory{Available: true, Root: "/", Path: directory, Entries: []uiapp.DirectoryEntry{{Name: "unpacked", IsDir: true}}}, nil
			default:
				return uiapp.HostImportDirectory{}, errors.New("missing fixture directory")
			}
		},
	}
	picker := &HostPicker{Backend: backend, State: uiapp.NewEventBus().SessionState()}
	picker.Open("fixture-library", func() {})
	tester := ui.NewTester(func(c *ui.Context) { picker.View(c, uiapp.Light()) }, 1000, 800)
	waitText := func(text string) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			tester.Frame()
			if tester.HasText(text) {
				return
			}
			runtime.Gosched()
		}
		t.Fatalf("missing %q in %q", text, tester.Texts())
	}
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	typePath := func(value string) {
		t.Helper()
		click("Current path")
		tester.Key(ui.Cmd, ui.KeyA)
		tester.Type(value)
	}
	waitText("extra.zip")
	click("Add extra.zip")
	typePath("/home/old")
	tester.Key(0, ui.KeyEnter)
	var oldCtx context.Context
	select {
	case oldCtx = <-oldStarted:
	case <-time.After(time.Second):
		t.Fatal("old listing did not start")
	}
	if deadline, ok := oldCtx.Deadline(); !ok || time.Until(deadline) > webPickerReadTimeout {
		t.Fatal("Add Mod listing has no bounded deadline")
	}
	typePath("/home/mods")
	select {
	case <-oldCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("typing did not cancel the old Add Mod request")
	}
	tester.Key(0, ui.KeyEnter)
	waitText("Open folder unpacked")
	close(releaseOld)
	select {
	case <-oldFinished:
	case <-time.After(time.Second):
		t.Fatal("old listing did not finish")
	}
	typePath("missing")
	tester.Key(0, ui.KeyEnter)
	waitText("Cannot open the host import folder")
	if !tester.HasText("Open folder unpacked") {
		t.Fatal("an obsolete or invalid listing replaced the current entries")
	}
	if queued, found := tester.AccessByRole(ui.RoleButton, "Add 1 mod"); !found || queued.Disabled {
		t.Fatal("navigation changed the existing queue")
	}
	click("Add unpacked")
	click("Add 2 mods")
	select {
	case submitted := <-backend.submitted:
		want := []string{"home/extra.zip", "home/mods/unpacked"}
		if !reflect.DeepEqual(submitted.ArchivePaths, want) {
			t.Fatalf("submitted %v, want %v", submitted.ArchivePaths, want)
		}
	case <-time.After(time.Second):
		t.Fatal("the explicit final Add action did not submit the two paths")
	}
}

func TestHostPickerDirectoryUsesCurrentFolderAndHostVolume(t *testing.T) {
	for _, tc := range []struct{ root, cwd, input, want string }{
		{"/", "home/me", "/home/me/mods/", "home/me/mods"},
		{"/", "home/me", "mods", "home/me/mods"},
		{"/", "home/me", "/", "."},
		{"/", "home/me", "../mods", ""},
		{"/", "home/me", "mods\\nested", ""},
		{"C:/", "Users/me", "c:\\Users\\me\\mods", "Users/me/mods"},
		{"C:/", "Users/me", "mods\\nested", "Users/me/mods/nested"},
		{"C:/", "Users/me", "C:\\", "."},
		{"C:/", "Users/me", "D:\\mods", ""},
		{"C:/", "Users/me", "C:mods", ""},
		{"C:/", "Users/me", "/mods", ""},
	} {
		if got, ok := hostPickerDirectory(tc.root, tc.cwd, tc.input); got != tc.want || ok != (tc.want != "") {
			t.Errorf("host %q, current %q, typed %q: path=%q valid=%t; want %q", tc.root, tc.cwd, tc.input, got, ok, tc.want)
		}
	}
}

func TestHostPickerDiagnosticsExcludeExpectedFailuresAndSensitiveText(t *testing.T) {
	var logged bytes.Buffer
	original := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(original) })
	const private = "/private/testing/secret"
	for _, expected := range []error{context.Canceled, context.DeadlineExceeded, models.Fail(models.ParseError, private), models.Fail(models.IOError, private)} {
		msg := hostBrowseError(expected)
		if strings.Contains(msg, private) || !strings.Contains(msg, "try again") {
			t.Fatalf("folder error did not stay safe and actionable: %q", msg)
		}
	}
	if logged.Len() != 0 {
		t.Fatalf("expected folder failure logged: %q", logged.String())
	}
	hostBrowseError(&url.Error{Op: "POST", URL: "http://test.invalid" + private, Err: fmt.Errorf("failed at %s", private)})
	hostBrowseError(models.Fail(models.Unexpected, private))
	logHostPickerFailure("start import", errors.New("broken "+private))
	got := logged.String()
	if !strings.Contains(got, "list import folder failed (*errors.errorString)") ||
		!strings.Contains(got, "list import folder failed (Unexpected)") ||
		!strings.Contains(got, "start import failed") || strings.Contains(got, private) {
		t.Fatalf("unexpected failure lost its safe diagnostic or leaked details: %q", got)
	}
}

func TestHostPickerCloseCancelsInitialRead(t *testing.T) {
	started := make(chan context.Context, 1)
	backend := fixtureHostPicker{list: func(ctx context.Context, _ string) (uiapp.HostImportDirectory, error) {
		started <- ctx
		<-ctx.Done()
		return uiapp.HostImportDirectory{}, ctx.Err()
	}}
	picker := &HostPicker{Backend: backend}
	picker.Open("fixture-library", func() {})
	tester := ui.NewTester(func(c *ui.Context) { picker.View(c, uiapp.Light()) }, 1000, 800)
	select {
	case ctx := <-started:
		tester.Key(0, ui.KeyEscape)
		select {
		case <-ctx.Done():
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("close ended the request with %v", ctx.Err())
			}
		case <-time.After(time.Second):
			t.Fatal("closing Add Mod did not cancel the initial listing")
		}
	case <-time.After(time.Second):
		t.Fatal("initial listing did not start")
	}
}
