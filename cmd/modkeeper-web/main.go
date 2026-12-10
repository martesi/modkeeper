//go:build js && wasm

package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"syscall/js"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
)

func init() { uiapp.RegisterRootScreens(webRootScreens) }

var RootView = uiapp.NewRootView

func webRootScreens(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
	tasks, tasksErr := screens.NewTaskCenter(bus, screens.NewWebTaskHistoryStore(), b)
	registry := &screens.RegistryState{Backend: b, ShellLayout: true, TitlebarSearch: true}
	registry.OnManageLibraries = manage
	var registryMu sync.Mutex
	libraryState := screens.NewLibraryState()
	libraryState.TitlebarSearch = true
	var invalidateMu sync.Mutex
	var invalidate func()
	manageState := screens.NewManageLibraryState()
	manageState.SupportsOpenPath = false
	libraryState.ManageState = manageState
	settings, settingsErr := screens.NewSettings(b)
	importer, _ := b.(uiapp.HostImportBackend)
	picker := &screens.HostPicker{Backend: importer, State: bus.SessionState()}
	return uiapp.RootScreens{
		Library: func(c *ui.Context, theme uiapp.Theme) {
			invalidateMu.Lock()
			invalidate = c.Invalidate
			invalidateMu.Unlock()
			var openPicker func()
			if importer != nil {
				openPicker = func() { picker.Open(libraryState.LibraryID, c.Invalidate) }
			}
			screens.LibraryViewWithActions(c, b, theme, libraryState, manage, openPicker, func() { go syncWebLibrary(b, tasks) })
			picker.View(c, theme)
		},
		Registry: func(c *ui.Context, theme uiapp.Theme) {
			invalidateMu.Lock()
			invalidate = c.Invalidate
			invalidateMu.Unlock()
			registryMu.Lock()
			defer registryMu.Unlock()
			registry.Theme = theme
			screens.RegistryView(c, registry)
		},
		SetSearchQuery: func(query string) {
			libraryState.Search = query
		},
		SetRegistrySearchQuery: func(query string) {
			registryMu.Lock()
			registry.SetQuery(query)
			registryMu.Unlock()
			if setter, ok := b.(interface{ SetRegistryQuery(string) }); ok {
				setter.SetRegistryQuery(query)
			}
			if invalidate != nil {
				invalidate()
			}
		},
		SubmitRegistrySearch: func(c *ui.Context, query string) {
			registryMu.Lock()
			defer registryMu.Unlock()
			registry.SubmitSearch(c, query)
		},
		LibrarySearchQuery: func() string { return libraryState.Search },
		LocateMod: func(id string) {
			libraryState.LocateModID = id
		},
		Settings: func(c *ui.Context, theme uiapp.Theme) {
			if settingsErr == nil {
				settings.ViewWithTheme(c, theme)
			} else {
				ui.Text(c, locales.SettingsUnavailableDetail(settingsErr.Error()))
			}
		},
		SetSettingsChanged: func(changed func(config.AppSettings)) {
			if settings != nil {
				settings.OnSettingsChanged = changed
			}
		},
		OnManageOpen: manageState.Open,
		OnManageClose: func() {
			invalidateMu.Lock()
			refresh := invalidate
			invalidateMu.Unlock()
			manageState.Close(b, func(err error) {
				libraryState.SetError(fmt.Errorf("Switch library: %w", err))
				if refresh != nil {
					refresh()
				}
			})
		},
		ManageLibrary: func(c *ui.Context, theme uiapp.Theme) { screens.ManageLibraryViewWithState(c, b, theme, manageState) },
		TaskCenter: func(c *ui.Context) {
			if tasksErr != nil {
				ui.Text(c, locales.TasksUnavailableDetail(tasksErr.Error()))
				return
			}
			tasks.View(c)
		},
		RegisterTask: func(taskID, libraryID string, operation models.TaskOperation) {
			if tasks != nil {
				tasks.Register(taskID, libraryID, operation)
			}
		},
		SyncSessionState: func(state *uiapp.SessionState) {
			registryMu.Lock()
			defer registryMu.Unlock()
			busy := make(map[string]bool)
			for _, attempt := range state.TaskAttempts() {
				if !attempt.Completed {
					busy[attempt.LibraryID] = true
				}
			}
			registry.BusyLibraryIDs = busy
		},
	}
}

func syncWebLibrary(b uiapp.Backend, tasks *screens.TaskCenter) {
	workspace, err := b.GetLibraryWorkspace()
	if err != nil {
		log.Printf("modkeeper: load library for sync: %v", err)
		return
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return
	}
	taskID := config.NewID()
	if tasks != nil {
		tasks.Register(taskID, *workspace.ActiveLibraryID, models.TaskOperationSync)
	}
	if _, err := b.SyncMods(models.SyncModsInput{LibraryID: *workspace.ActiveLibraryID, TaskID: taskID}); err != nil {
		log.Printf("modkeeper: sync library: %v", err)
	}
}

func main() {
	bus := uiapp.NewEventBus()
	baseURL := js.Global().Get("window").Get("location").Get("origin").String()
	backend := uiapp.NewWebBackend(baseURL, bus)
	backend.StartEventPolling(context.Background())
	mygo.App.SetName("Modkeeper")
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:   locales.CommonWindowTitle(),
			Width:   1200,
			Height:  800,
			Content: ui.View(RootView(backend, bus)),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("modkeeper: web application failed: %v", err)
	}
}
