//go:build !server

package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

func runPlatform(appBackend *backend.App) { runDesktop(appBackend) }

func init() { uiapp.RegisterRootScreens(desktopRootScreens) }

var RootView = uiapp.NewRootView

var desktopTaskStateDir string

func desktopRootScreens(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
	return desktopRootScreensWithRegistryHook(b, bus, manage, nil)
}

func desktopRootScreensWithRegistryHook(b uiapp.Backend, bus *uiapp.EventBus, manage func(), registryHook func(*screens.RegistryState)) uiapp.RootScreens {
	return desktopRootScreensWithHooks(b, bus, manage, registryHook, nil, nil, nil)
}

func desktopRootScreensWithSettingsCompletionHook(b uiapp.Backend, bus *uiapp.EventBus, manage func(), settingsCompletionHook func(error)) uiapp.RootScreens {
	return desktopRootScreensWithHooks(b, bus, manage, nil, func(settings *screens.Settings) {
		settings.SetAsyncCompletionHookForTesting(settingsCompletionHook)
	}, nil, nil)
}

func desktopRootScreensWithLibraryCompletionHook(b uiapp.Backend, bus *uiapp.EventBus, manage func(), libraryHook func(*screens.LibraryState)) uiapp.RootScreens {
	return desktopRootScreensWithHooks(b, bus, manage, nil, nil, libraryHook, nil)
}

func desktopRootScreensWithManageCompletionHook(b uiapp.Backend, bus *uiapp.EventBus, manage func(), manageHook func(string, error)) uiapp.RootScreens {
	return desktopRootScreensWithHooks(b, bus, manage, nil, nil, nil, func(state *screens.ManageLibraryState) {
		state.SetAsyncCompletionHookForTesting(manageHook)
	})
}

func desktopRootScreensWithHooks(b uiapp.Backend, bus *uiapp.EventBus, manage func(), registryHook func(*screens.RegistryState), settingsHook func(*screens.Settings), libraryHook func(*screens.LibraryState), manageHook func(*screens.ManageLibraryState), taskCenterReady ...func(*screens.TaskCenter)) uiapp.RootScreens {
	tasks, tasksErr := screens.NewTaskCenter(bus, screens.NewDesktopTaskHistoryStore(desktopTaskStateDir), b)
	if len(taskCenterReady) > 0 {
		taskCenterReady[0](tasks)
	}
	registry := &screens.RegistryState{Backend: b, ShellLayout: true}
	if registryHook != nil {
		registryHook(registry)
	}
	registry.OnManageLibraries = manage
	var registryMu sync.Mutex
	libraryState := screens.NewLibraryState()
	libraryState.TitlebarSearch = true
	if libraryHook != nil {
		libraryHook(libraryState)
	}
	var invalidate func()
	manageState := screens.NewManageLibraryState()
	manageState.SupportsOpenPath = true
	if manageHook != nil {
		manageHook(manageState)
	}
	libraryState.ManageState = manageState
	settings, settingsErr := screens.NewSettings(b)
	if settingsErr == nil && settingsHook != nil {
		settingsHook(settings)
	}
	return uiapp.RootScreens{
		Library: func(c *ui.Context, theme uiapp.Theme) {
			invalidate = c.Invalidate
			screens.LibraryViewWithActions(c, b, theme, libraryState, manage, func() {
				// Preserve the desktop archive picker and installer path.
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Import mod archives", Multiple: true, Filters: []mygo.FileFilter{{Name: "Archives", Extensions: []string{"zip", "7z", "rar"}}}})
				if err != nil {
					log.Printf("modkeeper: select mod archives: %v", err)
					return
				}
				workspace, err := b.GetLibraryWorkspace()
				if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
					log.Printf("modkeeper: load library for archive import: %v", err)
					return
				}
				var taskID [12]byte
				if _, err := rand.Read(taskID[:]); err != nil {
					log.Printf("modkeeper: create archive task ID: %v", err)
					return
				}
				id := "import-" + hex.EncodeToString(taskID[:])
				if tasks != nil {
					tasks.Register(id, *workspace.ActiveLibraryID, models.TaskOperationInstall)
				}
				if _, err := b.InstallModArchives(models.InstallModArchivesInput{TaskID: id, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths}); err != nil {
					log.Printf("modkeeper: import mod archives: %v", err)
				}
			}, func() { go syncActiveLibrary(b, tasks) })
		},
		ImportArchives: func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Import mod archives", Multiple: true, Filters: []mygo.FileFilter{{Name: "Archives", Extensions: []string{"zip", "7z", "rar"}}}})
			if err != nil {
				log.Printf("modkeeper: select mod archives: %v", err)
				return
			}
			workspace, err := b.GetLibraryWorkspace()
			if err != nil {
				log.Printf("modkeeper: load library for archive import: %v", err)
				return
			}
			if workspace == nil || workspace.ActiveLibraryID == nil {
				log.Printf("modkeeper: cannot import archives without an active library")
				return
			}
			var taskID [12]byte
			if _, err := rand.Read(taskID[:]); err != nil {
				log.Printf("modkeeper: create archive task ID: %v", err)
				return
			}
			id := "import-" + hex.EncodeToString(taskID[:])
			if tasks != nil {
				tasks.Register(id, *workspace.ActiveLibraryID, models.TaskOperationInstall)
			}
			if _, err := b.InstallModArchives(models.InstallModArchivesInput{TaskID: id, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths}); err != nil {
				log.Printf("modkeeper: import mod archives: %v", err)
			}
		},
		Registry: func(c *ui.Context, theme uiapp.Theme) {
			invalidate = c.Invalidate
			registryMu.Lock()
			defer registryMu.Unlock()
			registry.Theme = theme
			screens.RegistryView(c, registry)
		},
		SetSearchQuery: func(query string) {
			libraryState.Search = query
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
		LibrarySearchQuery: func() string { return libraryState.Search },
		LocateMod: func(id string) {
			libraryState.LocateModID = id
		},
		Settings: func(c *ui.Context, theme uiapp.Theme) {
			if settingsErr == nil {
				settings.ViewWithTheme(c, theme)
			} else {
				ui.Text(c, "Settings unavailable: "+settingsErr.Error())
			}
		},
		SetSettingsChanged: func(changed func(config.AppSettings)) {
			if settings != nil {
				settings.OnSettingsChanged = changed
			}
		},
		OnManageOpen:  manageState.Open,
		OnManageClose: manageState.CancelNativeBrowse,
		ManageLibrary: func(c *ui.Context, theme uiapp.Theme) { screens.ManageLibraryViewWithState(c, b, theme, manageState) },
		TaskCenter: func(c *ui.Context) {
			if tasksErr != nil {
				ui.Text(c, "Task Center unavailable: "+tasksErr.Error())
				return
			}
			tasks.View(c)
		},
		RegisterTask: func(taskID, libraryID string, operation models.TaskOperation) {
			if tasks != nil {
				tasks.Register(taskID, libraryID, operation)
			}
		},
		HandleFileDrop: func(paths []string) error {
			workspace, err := b.GetLibraryWorkspace()
			if err != nil {
				libraryState.SetError(fmt.Errorf("load library for dropped archives: %w", err))
				return err
			}
			if workspace == nil || workspace.ActiveLibraryID == nil {
				err = fmt.Errorf("cannot install dropped archives without an active library")
				libraryState.SetError(err)
				return err
			}
			var taskID [16]byte
			if _, err = rand.Read(taskID[:]); err != nil {
				libraryState.SetError(fmt.Errorf("create file-drop task ID: %w", err))
				return err
			}
			state := b.(interface{ SessionState() *uiapp.SessionState }).SessionState()
			err = screens.InstallArchivesWithAdmission(state, b, models.InstallModArchivesInput{
				TaskID:       "drop-" + hex.EncodeToString(taskID[:]),
				LibraryID:    *workspace.ActiveLibraryID,
				ArchivePaths: paths,
			})
			libraryState.SetError(err)
			return err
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

func syncActiveLibrary(b uiapp.Backend, tasks *screens.TaskCenter) {
	workspace, err := b.GetLibraryWorkspace()
	if err != nil {
		log.Printf("modkeeper: load library for sync: %v", err)
		return
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return
	}
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		log.Printf("modkeeper: create sync task ID: %v", err)
		return
	}
	taskID := "sync-" + hex.EncodeToString(id[:])
	if tasks != nil {
		tasks.Register(taskID, *workspace.ActiveLibraryID, models.TaskOperationSync)
	}
	if _, err := b.SyncMods(models.SyncModsInput{LibraryID: *workspace.ActiveLibraryID, TaskID: taskID}); err != nil {
		log.Printf("modkeeper: sync library: %v", err)
	}
}

func runDesktop(appBackend *backend.App) {
	desktopTaskStateDir = filepath.Dir(appBackend.ConfigPath)
	bus := uiapp.NewEventBus()
	uiBackend := uiapp.NewDesktopBackend(appBackend, bus)
	if appBackend.InitErr == nil {
		if err := appBackend.Start(); err != nil {
			log.Printf("modkeeper: startup load failed: %v", err)
		}
	}

	var taskCenterMu sync.Mutex
	var taskCenter *screens.TaskCenter
	var stopped bool
	defer func() {
		taskCenterMu.Lock()
		stopped = true
		center := taskCenter
		taskCenterMu.Unlock()
		if err := center.Close(); err != nil {
			log.Printf("modkeeper: could not save task history: %v", err)
		}
	}()

	mygo.App.SetName("Modkeeper")
	mygo.App.WhenReady(func() {
		var window *mygo.Window
		selectDirectory := nativeDirectoryPicker(func() *mygo.Window { return window })
		uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
			return desktopRootScreensWithHooks(b, bus, manage, nil, nil, nil, func(state *screens.ManageLibraryState) {
				state.SelectDirectory = selectDirectory
			}, func(center *screens.TaskCenter) {
				taskCenterMu.Lock()
				if stopped {
					taskCenterMu.Unlock()
					if err := center.Close(); err != nil {
						log.Printf("modkeeper: could not save task history: %v", err)
					}
					return
				}
				taskCenter = center
				taskCenterMu.Unlock()
			})
		})
		window = mygo.NewWindow(mygo.WindowOptions{
			Title:   "Modkeeper",
			Width:   1200,
			Height:  800,
			Content: ui.View(RootView(uiBackend, bus)),
		})
		window.OnFileDrop(func(event *mygo.FileDropEvent) {
			if err := uiapp.DispatchDroppedArchives(bus.SessionState(), event.Paths); err != nil {
				log.Printf("modkeeper: install dropped archives: %v", err)
			}
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("modkeeper: desktop application failed: %v", err)
	}
}
