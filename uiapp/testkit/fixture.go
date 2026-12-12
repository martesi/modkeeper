//go:build !js

package testkit

import (
	"archive/zip"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

type Fixture struct {
	App         *backend.App
	Env         *testenv.Env
	ConfigPath  string
	Events      *Recorder
	sequence    uint64
	t           testing.TB
	apps        []*backend.App
	setup       func(*Fixture) func()
	observers   []func()
	eventCursor int
}

func NewFixture(t testing.TB) *Fixture {
	t.Helper()
	return NewFixtureAt(t, t.TempDir())
}

// NewFixtureWithAppSetup lets a test configure each application before Start
// binds its event sink and loads the active library. setup runs again after
// Reload. It may return a cleanup for a passive observer; the fixture closes it
// after draining app tasks and before opening the replacement app.
func NewFixtureWithAppSetup(t testing.TB, setup func(*Fixture) func()) *Fixture {
	t.Helper()
	return newFixtureAtWithLibrary(t, t.TempDir(), setup, true)
}

// NewFixtureAtWithAppSetup creates a real backend fixture beneath a
// caller-owned root and configures each app before Start. Use it when a parent
// process must retain fixture data until a child process has exited.
func NewFixtureAtWithAppSetup(t testing.TB, root string, setup func(*Fixture) func()) *Fixture {
	t.Helper()
	return newFixtureAtWithLibrary(t, root, setup, true)
}

// NewFixtureAt creates a real backend fixture under a caller-owned root. Use it
// when a subprocess must leave persistent test data for a later process.
func NewFixtureAt(t testing.TB, root string) *Fixture {
	t.Helper()
	return newFixtureAtWithLibrary(t, root, nil, true)
}

// NewEmptyFixtureAt starts one real app from an empty config and leaves it
// without a registered library. Callers can prove the initial workspace before
// creating fixture data through that app.
func NewEmptyFixtureAt(t testing.TB, root string) *Fixture {
	t.Helper()
	return NewEmptyFixtureAtWithAppSetup(t, root, nil)
}

// NewEmptyFixtureAtWithAppSetup creates an empty real backend fixture and
// configures its app before Start binds event senders and loads the workspace.
func NewEmptyFixtureAtWithAppSetup(t testing.TB, root string, setup func(*Fixture) func()) *Fixture {
	t.Helper()
	return newFixtureAtWithLibrary(t, root, setup, false)
}

func newFixtureAtWithLibrary(t testing.TB, root string, setup func(*Fixture) func(), createLibrary bool) *Fixture {
	t.Helper()
	env := testenv.NewAt(t, root)
	configPath := filepath.Join(env.Root, "config", "config.toml")
	if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !createLibrary {
		contents, err := os.ReadFile(configPath)
		if err != nil || len(contents) != 0 {
			t.Fatalf("empty fixture config before backend start = %q, %v", contents, err)
		}
	}
	f := &Fixture{Env: env, ConfigPath: configPath, Events: NewRecorder(), t: t, setup: setup}
	// Register before Start so even a startup or fixture-initialization failure
	// drains any goroutine the app has already started.
	t.Cleanup(f.waitApps)
	f.open(t)
	if err := f.App.Start(); err != nil {
		t.Fatal(err)
	}
	if !createLibrary {
		return f
	}
	libraryRoot := filepath.Join(env.Root, "library")
	if _, err := f.App.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &libraryRoot}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *Fixture) open(t testing.TB) {
	t.Helper()
	f.App = backend.NewAppAt(f.ConfigPath)
	if f.App.InitErr != nil {
		t.Fatal(f.App.InitErr)
	}
	f.apps = append(f.apps, f.App)
	if f.setup == nil {
		f.App.Sink = f.Events
		return
	}
	if cleanup := f.setup(f); cleanup != nil {
		f.observers = append(f.observers, cleanup)
	}
	if f.App.Sink == nil {
		f.App.Sink = f.Events
	}
}

func (f *Fixture) WriteArchive(name, file string) string {
	f.t.Helper()
	archivePath, err := f.TryWriteArchive(name, file)
	if err != nil {
		f.t.Fatal(err)
	}
	return archivePath
}

// TryWriteArchive creates an archive only when its name stays under the fixture root.
func (f *Fixture) TryWriteArchive(name, file string) (string, error) {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || path.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return "", fmt.Errorf("archive name must be a single path component: %q", name)
	}
	archivePath := filepath.Join(f.Env.Root, name+".zip")
	rootAbs, err := filepath.Abs(f.Env.Root)
	if err != nil {
		return "", err
	}
	archiveAbs, err := filepath.Abs(archivePath)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootAbs, archiveAbs)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive path escapes fixture root: %q", archivePath)
	}
	if info, err := os.Lstat(archivePath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("archive path is a symlink: %q", archivePath)
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	out, err := os.OpenFile(archivePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	w := zip.NewWriter(out)
	entry, err := w.Create("SPT/user/mods/" + name + "/" + filepath.Base(file))
	if err != nil {
		_ = out.Close()
		return "", err
	}
	if _, err := entry.Write([]byte("test archive")); err != nil {
		_ = w.Close()
		_ = out.Close()
		return "", err
	}
	if err := w.Close(); err != nil {
		_ = out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return archivePath, nil
}

func (f *Fixture) InstallArchives(paths ...string) models.WorkspaceEvent {
	t := f.t
	t.Helper()
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	f.sequence++
	taskID := fmt.Sprintf("test-install-%03d", f.sequence)
	cursor := f.Events.Cursor()
	if _, err := f.App.InstallModArchives(models.InstallModArchivesInput{TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths}); err != nil {
		t.Fatal(err)
	}
	f.App.Library.Wait()
	return f.WaitForWorkspaceEventAfter(cursor, models.WorkspaceEventModInstallCompleted, taskID, *workspace.ActiveLibraryID)
}

func (f *Fixture) Reload() {
	t := f.t
	t.Helper()
	f.waitApps()
	f.open(t)
	if err := f.App.Start(); err != nil {
		t.Fatal(err)
	}
}

func (f *Fixture) Workspace() *models.LibraryWorkspace {
	t := f.t
	t.Helper()
	workspace, err := f.App.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func (f *Fixture) WaitForWorkspaceEvent(eventType string) models.WorkspaceEvent {
	return f.WaitForWorkspaceEventAfter(f.eventCursor, eventType, "", "")
}

func (f *Fixture) WaitForWorkspaceEventAfter(cursor int, eventType, taskID, libraryID string) models.WorkspaceEvent {
	t := f.t
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		event, next, changed := f.Events.matching(cursor, eventType, taskID, libraryID)
		cursor = next
		if event != nil {
			f.eventCursor = next
			return event.Workspace
		}
		select {
		case <-changed:
		case <-deadline.C:
			t.Fatalf("timed out waiting for workspace event %q task=%q library=%q", eventType, taskID, libraryID)
			return models.WorkspaceEvent{}
		}
	}
}

func (f *Fixture) waitApps() {
	// Join only work owned by fixture app instances. EventBus observer removal is
	// not a callback barrier for unrelated publishers; callers must stop and join
	// those producers separately before fixture cleanup.
	for _, app := range f.apps {
		if app == nil || app.Library == nil {
			continue
		}
		if err := app.Library.WaitForInitialLoad(); err != nil {
			f.t.Errorf("wait for app initial load: %v", err)
		}
		app.Library.Wait()
	}
	for i := len(f.observers) - 1; i >= 0; i-- {
		f.observers[i]()
	}
	f.observers = nil
}
