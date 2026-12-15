package uiapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

// RootScreens are supplied by each entrypoint so the portable uiapp package
// does not import its screens subpackage (which itself uses uiapp contracts).
type RootScreens struct {
	Library                func(Theme)
	ImportArchives         func()
	Registry               func(Theme, ShellContentOrigin)
	Settings               func(Theme)
	ManageLibrary          func(Theme)
	ManageActivationStatus func()
	OnManageOpen           func()
	OnManageClose          func()
	TaskCenter             func()
	SetSearchQuery         func(string)
	SetRegistrySearchQuery func(string)
	SubmitRegistrySearch   func(string)
	LibrarySearchQuery     func() string
	LocateMod              func(string)
	RegisterTask           func(string, string, models.TaskOperation)
	SetSettingsChanged     func(func(config.AppSettings))
	SetWindowEffects       func(WindowEffects)
	HandleFileDrop         func([]string) error
	SyncSessionState       func(*SessionState)
}

type RootScreensFactory func(Backend, *EventBus, func()) RootScreens

// ArchiveUploader is implemented by browser-capable backends. Screen adapters
// receive the root wrapper, so it forwards this capability to the backend.
type ArchiveUploader interface {
	UploadArchive(context.Context, string, io.Reader) (string, error)
}

func (b *rootScreenBackend) UploadArchive(ctx context.Context, filename string, archive io.Reader) (string, error) {
	uploader, ok := b.Backend.(ArchiveUploader)
	if !ok {
		return "", errors.New("archive upload is not available in this entrypoint")
	}
	return uploader.UploadArchive(ctx, filename, archive)
}

// LibraryIdle reports only session-authoritative task state. Unknown outcomes
// remain busy until a recovery or terminal event resolves them.
func (b *rootScreenBackend) ListHostImportDirectory(ctx context.Context, path string) (HostImportDirectory, error) {
	importer, ok := b.Backend.(HostImportBackend)
	if !ok {
		return HostImportDirectory{}, nil
	}
	return importer.ListHostImportDirectory(ctx, path)
}

func (b *rootScreenBackend) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	importer, ok := b.Backend.(HostImportBackend)
	if !ok {
		return nil, models.Fail(models.ParseError, "host import is not configured")
	}
	return importer.InstallHostModPaths(input)
}

func (b *rootScreenBackend) LibraryIdle(libraryID string) bool {
	for _, attempt := range b.state.TaskAttempts() {
		if attempt.LibraryID == libraryID && !attempt.Completed {
			return false
		}
	}
	return true
}

var rootScreensFactory RootScreensFactory

type fileDropHandler struct {
	handle func([]string) error
	report func(error)
}

var fileDropHandlers sync.Map // map[*SessionState]fileDropHandler

// DispatchDroppedArchives routes a desktop file drop through the active root
// screen adapter. It validates every path before allowing any command to run.
func DispatchDroppedArchives(state *SessionState, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	for _, path := range paths {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".zip", ".7z", ".rar":
		default:
			err := fmt.Errorf("unsupported archive file %q (supported: .zip, .7z, .rar)", filepath.Base(path))
			if handler, ok := fileDropHandlers.Load(state); ok {
				handler.(fileDropHandler).report(err)
			}
			return err
		}
	}
	handler, ok := fileDropHandlers.Load(state)
	if !ok {
		return errors.New("archive drop is not available while the library is starting")
	}
	entry := handler.(fileDropHandler)
	err := entry.handle(paths)
	entry.report(err)
	return err
}

// RegisterRootScreens installs the screens adapter before a window is created.
func RegisterRootScreens(factory RootScreensFactory) { rootScreensFactory = factory }

// rootModel owns values that must survive MyGo frames.
type rootModel struct {
	mu                  sync.RWMutex
	backend             Backend
	bus                 *EventBus
	destination         *ui.Signal[MKDestination]
	theme               Theme
	settings            config.AppSettings
	state               *SessionState
	ready               bool
	loadError           string
	configWarning       string
	invalidate          func()
	revision            *ui.Signal[uint64]
	screens             RootScreens
	screenBackend       *rootScreenBackend
	navigationCollapsed bool
	showBackdrop        func() bool
	windowEffects       WindowEffects
	showManage          *ui.Signal[bool]
	manageRoot          string
	manageGame          string
	manageError         string
	searchQuery         string
	registrySearchQuery string
	dropError           string
}

// NewRootView creates the persistent root view shared by desktop and web.
func NewRootView(b Backend, bus *EventBus) func() {
	return newRootView(b, bus, nil, nil)
}

// NewDesktopRootView connects the shared shell to the desktop window.
func NewDesktopRootView(b Backend, bus *EventBus, window func() *mygo.Window) func() {
	return newRootView(b, bus, nil, window)
}

// NewRootViewWithSystemPreference creates the same root with an explicit
// platform appearance value. Entry points should use NewRootView.
func NewRootViewWithSystemPreference(b Backend, bus *EventBus, systemDark bool) func() {
	return newRootView(b, bus, func() bool { return systemDark }, nil)
}

func newRootView(b Backend, bus *EventBus, systemDark func() bool, window func() *mygo.Window) func() {
	model := &rootModel{
		backend: b, bus: bus, destination: ui.NewSignal(MKLibrary), showManage: ui.NewSignal(false),
		revision: ui.NewSignal(uint64(0)), theme: Light(), navigationCollapsed: true,
	}
	if bus != nil {
		model.state = bus.SessionState()
		bus.Observe(func(Event) {
			model.mu.RLock()
			invalidate := model.invalidate
			model.mu.RUnlock()
			if invalidate != nil {
				invalidate()
			}
		})
	} else {
		model.state = NewSessionState()
	}
	// Backend initialization runs off the UI goroutine. MyGo's WASM HTTP
	// transport needs the frame loop to keep running while fetch completes.
	go model.initialize(rootScreensFactory)
	return func() {
		c := ui.Current()
		model.mu.Lock()
		model.invalidate = func() {
			c.Post(func() { model.revision.Set(model.revision.Peek() + 1) })
		}
		model.mu.Unlock()
		ui.OnCleanup(func() {
			model.mu.Lock()
			model.invalidate = nil
			model.mu.Unlock()
		})
		// Seed only; the desktop app follows subsequent theme updates below.
		darkPreference := ui.NewSignal(ui.Untrack(func() bool { return c.Theme().Dark }))
		switch {
		case systemDark != nil:
			darkPreference = ui.NewSignal(systemDark())
		case mygo.App.IsReady():
			darkPreference = ui.NewSignal(mygo.Theme.IsDark())
			ui.OnCleanup(mygo.Theme.OnUpdated(func() {
				c.Post(func() { darkPreference.Set(mygo.Theme.IsDark()) })
			}))
		}
		var desktopWindow *mygo.Window
		if window != nil {
			desktopWindow = window()
			if desktopWindow != nil && runtime.GOOS == "windows" {
				model.bindWindowBackdrop(c, desktopWindow.SetVibrancy, mygo.Theme.SetSource)
			}
		}
		type shellState struct {
			ready     bool
			loadError string
			theme     Theme
		}
		ui.DynamicOn(func() shellState {
			_ = model.revision.Get()
			model.mu.RLock()
			defer model.mu.RUnlock()
			dark := darkPreference.Get()
			mode, accent := string(model.settings.Theme), model.settings.AccentColor
			if !model.ready || model.loadError != "" {
				mode, accent = "", ""
			}
			return shellState{
				ready: model.ready, loadError: model.loadError, theme: MKResolveTheme(mode, dark, accent),
			}
		}, func(state shellState) {
			model.theme = state.theme
			if state.ready && state.loadError == "" {
				model.view(desktopWindow)
				return
			}
			status := locales.CommonConnecting()
			if state.loadError != "" {
				status = locales.CommonConnectFailed(state.loadError)
			}
			if desktopWindow == nil {
				ui.Text(status)
				return
			}
			c.SetTheme(MKMyGoTheme(state.theme))
			ui.Column().Style(s.Grow(1), s.Background(color(state.theme.Background))).Children(func() {
				shellTitleBar(MKShellOptions{Theme: state.theme, Window: desktopWindow}, color(state.theme.Surface))
				ui.Text(status)
			})
		})
	}
}

func (m *rootModel) initialize(factory RootScreensFactory) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	type settingsResult struct {
		settings config.AppSettings
		err      error
	}
	settingsCh := make(chan settingsResult, 1)
	go func() { settings, err := m.backend.GetSettings(); settingsCh <- settingsResult{settings, err} }()
	var settings config.AppSettings
	var settingsErr error
	select {
	case result := <-settingsCh:
		settings, settingsErr = result.settings, result.err
	case <-ctx.Done():
		m.finishInitialization(settings, fmt.Errorf("browser startup timed out: %w", ctx.Err()))
		return
	}
	var workspaceErr error
	if startup, ok := m.backend.(interface{ WaitForStartupCheckpoint() error }); ok {
		// The browser poller owns the initial checkpoint generation. Waiting here
		// avoids racing a second BeginRecovery against its in-flight response.
		finished := make(chan error, 1)
		go func() { finished <- startup.WaitForStartupCheckpoint() }()
		select {
		case workspaceErr = <-finished:
		case <-ctx.Done():
			workspaceErr = fmt.Errorf("browser startup timed out: %w", ctx.Err())
		}
	} else {
		generation := m.state.BeginRecovery()
		checkpoint, err := m.backend.GetCheckpoint()
		workspaceErr = err
		if workspaceErr == nil {
			if checkpoint == nil || checkpoint.Epoch == "" || checkpoint.VersionedWorkspace.ServerEpoch != checkpoint.Epoch || checkpoint.VersionedWorkspace.WorkspaceRevision == 0 {
				workspaceErr = fmt.Errorf("backend returned an invalid library checkpoint")
			} else {
				result := m.state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
				if result != SnapshotApplied && result != SnapshotDuplicate && m.state.Workspace() == nil {
					workspaceErr = fmt.Errorf("library checkpoint was not current: %s", result)
				}
			}
		}
	}
	if workspaceErr == nil {
		// This command delivers the startup warning through the server's
		// per-browser-session one-shot channel. The checkpoint endpoint does not.
		workspaceResult := make(chan struct {
			workspace *models.LibraryWorkspace
			err       error
		}, 1)
		go func() {
			workspace, err := m.backend.GetLibraryWorkspace()
			workspaceResult <- struct {
				workspace *models.LibraryWorkspace
				err       error
			}{workspace, err}
		}()
		var workspace *models.LibraryWorkspace
		var err error
		select {
		case result := <-workspaceResult:
			workspace, err = result.workspace, result.err
		case <-ctx.Done():
			workspaceErr = fmt.Errorf("browser startup timed out: %w", ctx.Err())
		}
		if workspaceErr != nil {
			m.finishInitialization(settings, workspaceErr)
			return
		}
		if err != nil {
			log.Printf("modkeeper: load startup warning: %v", err)
		} else if workspace != nil && workspace.ConfigWarning != nil {
			m.configWarning = *workspace.ConfigWarning
		}
	}
	if settingsErr == nil {
		appearanceDone := make(chan struct{}, 1)
		go func() {
			if settings.Theme == config.ThemeSystem {
				_ = m.backend.ApplyWindowEffect(nil)
			} else {
				dark := settings.Theme == config.ThemeDark
				_ = m.backend.ApplyWindowEffect(&dark)
			}
			appearanceDone <- struct{}{}
		}()
		select {
		case <-appearanceDone:
		case <-ctx.Done():
			m.finishInitialization(settings, fmt.Errorf("browser startup timed out: %w", ctx.Err()))
			return
		}
	}
	if settingsErr != nil {
		m.finishInitialization(settings, settingsErr)
		return
	}
	if workspaceErr != nil {
		m.finishInitialization(settings, workspaceErr)
		return
	}
	if factory != nil {
		cached := &rootScreenBackend{Backend: m.backend, state: m.state, bus: m.bus}
		m.mu.Lock()
		m.screenBackend = cached
		m.mu.Unlock()
		m.screens = factory(cached, m.bus, m.openManageLibrary)
		if m.screens.HandleFileDrop != nil && m.state != nil {
			fileDropHandlers.Store(m.state, fileDropHandler{
				handle: m.screens.HandleFileDrop,
				report: func(err error) {
					m.mu.Lock()
					m.dropError = ""
					if err != nil {
						m.dropError = err.Error()
					}
					invalidate := m.invalidate
					m.mu.Unlock()
					if invalidate != nil {
						invalidate()
					}
				},
			})
		}
		if m.screens.SetSettingsChanged != nil {
			m.screens.SetSettingsChanged(func(settings config.AppSettings) {
				m.mu.Lock()
				m.settings = settings
				invalidate := m.invalidate
				m.mu.Unlock()
				if invalidate != nil {
					invalidate()
				}
			})
		}
	}
	m.finishInitialization(settings, nil)
}

func (m *rootModel) finishInitialization(settings config.AppSettings, err error) {
	m.mu.Lock()
	m.settings = settings
	if err != nil {
		m.loadError = err.Error()
	}
	m.ready = true
	invalidate := m.invalidate
	m.mu.Unlock()
	if invalidate != nil {
		invalidate()
	}
}

func (m *rootModel) importArchives() {
	if m.screens.ImportArchives != nil {
		m.screens.ImportArchives()
		return
	}
	log.Printf("modkeeper: archive selection is not available in this entrypoint")
}

func (m *rootModel) sync() {
	go func() {
		workspace := m.state.Workspace()
		if workspace == nil || workspace.ActiveLibraryID == nil {
			return
		}
		id := make([]byte, 12)
		if _, err := rand.Read(id); err != nil {
			log.Printf("modkeeper: create sync task ID: %v", err)
			return
		}
		taskID := "sync-" + hex.EncodeToString(id)
		if m.screens.RegisterTask != nil {
			m.screens.RegisterTask(taskID, *workspace.ActiveLibraryID, models.TaskOperationSync)
		}
		if _, err := m.commandBackend().SyncMods(models.SyncModsInput{LibraryID: *workspace.ActiveLibraryID, TaskID: taskID}); err != nil {
			log.Printf("modkeeper: sync library: %v", err)
		}
	}()
}

func (m *rootModel) refreshAsync() {
	go func() {
		generation := m.state.BeginRecovery()
		checkpoint, err := m.backend.GetCheckpoint()
		if err != nil || !validSessionCheckpoint(checkpoint) {
			m.state.ResolveRecovery(generation)
			if err == nil {
				err = fmt.Errorf("backend returned an invalid library checkpoint")
			}
			log.Printf("modkeeper: refresh library workspace: %v", err)
			return
		}
		result := m.state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
		if result != SnapshotApplied && result != SnapshotDuplicate {
			m.state.ResolveRecovery(generation)
			log.Printf("modkeeper: refresh library workspace was not accepted: %s", result)
			return
		}
		m.mu.Lock()
		invalidate := m.invalidate
		m.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (m *rootModel) openManageLibrary() {
	if !m.showManage.Peek() && m.screens.OnManageOpen != nil {
		m.screens.OnManageOpen()
	}
	m.showManage.Set(true)
}

func (m *rootModel) manageDialog() {
	ui.DialogBase(m.showManage, func(backdrop, panel ui.Element) {
		MKLibraryModalPanel(backdrop, panel, m.theme, locales.LibraryManageDialogA11y()).Children(func() {
			m.mu.RLock()
			manageError := m.manageError
			m.mu.RUnlock()
			if manageError != "" {
				ui.Text(manageError).Style(s.Width(s.Fill), s.Padding(8, 20), s.TextColor(color(m.theme.Danger)))
			}
			if m.screens.ManageLibrary != nil {
				m.screens.ManageLibrary(m.theme)
			}
			close := MKLibraryModalClose(locales.LibraryManageCloseDialog(), false)
			JourneyTraceElement("manage.close", close)
			close.OnClick(func() {
				m.showManage.Set(false)
			})
		})
	})
	ui.Watch(m.showManage.Get, func(open, wasOpen bool) {
		if !open && wasOpen && m.screens.OnManageClose != nil {
			m.screens.OnManageClose()
		}
	})
}

func (m *rootModel) commandBackend() Backend {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.screenBackend != nil {
		return m.screenBackend
	}
	return m.backend
}
