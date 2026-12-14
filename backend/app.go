package backend

import (
	"os"

	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/library"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/store"
)

// App serves desktop and HTTP commands. Start runs recovery and loads the active library.
type App struct {
	Library    *library.Service
	Forge      *forge.Service
	ConfigPath string
	// Sink receives progress and workspace events after startup.
	Sink EventSink
	// InitErr is reported by every command when construction failed, instead of
	// panicking on a nil service.
	InitErr error
}

// EventSink is the application event bus used by long-running operations.
type EventSink interface {
	Progress(models.TaskProgressEvent) error
	Workspace(models.WorkspaceEvent) error
}

func NewApp() *App {
	path, err := store.ConfigPath(os.Getenv("MODKEEPER_DEBUG") == "1")
	if err != nil {
		return &App{InitErr: err}
	}
	return NewAppAt(path)
}

// NewAppAt builds the app against an explicit config path. Tests use it to avoid
// the user's real config directory.
func NewAppAt(path string) *App {
	service, err := library.New(path)
	if err != nil {
		return &App{ConfigPath: path, InitErr: err}
	}
	forgeService := forge.NewService(nil, service.ActiveSPTVersion)
	forgeService.Endpoint = func() string { return service.GetSettings().ForgeEndpoint }
	forgeService.Hooks = service.ForgeInstallHooks()
	return &App{Library: service, Forge: forgeService, ConfigPath: path}
}

// Start runs recovery and starts loading the active library in the background.
func (a *App) Start() error {
	if a.InitErr != nil {
		return a.InitErr
	}
	if a.Library == nil {
		return nil
	}
	if a.Sink != nil {
		a.Library.SetEventSenders(a.Sink.Progress, a.Sink.Workspace)
	}
	return a.Library.Start()
}

// TaskWaiter returns a task-drain callback when the library service exists.
// Apps that failed construction have no task registry to wait on.
func (a *App) TaskWaiter() func() {
	if a == nil || a.Library == nil {
		return nil
	}
	return a.Library.Wait
}

// ApplyWindowEffect preserves the command contract. The native window owns the backdrop.
func (a *App) ApplyWindowEffect(isDark *bool) error { return nil }
