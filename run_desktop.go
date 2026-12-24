package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image/png"
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
)

func init() { uiapp.RegisterRootScreens(desktopRootScreens) }

var RootView = uiapp.NewRootView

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
	tasks := screens.NewTaskCenter(bus, b)
	if len(taskCenterReady) > 0 {
		taskCenterReady[0](tasks)
	}
	registry := &screens.RegistryState{Backend: b}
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
	install := func(paths []string, libraryID string, err error) {
		if err != nil && err != context.Canceled {
			libraryState.SetError(fmt.Errorf("Open mod picker: %w", err))
		} else if len(paths) != 0 && libraryID != "" {
			go func() {
				input := models.InstallModArchivesInput{
					TaskID: "import-" + rand.Text(), LibraryID: libraryID, ArchivePaths: paths,
				}
				if err := screens.InstallArchivesWithAdmission(bus.SessionState(), b, input); err != nil {
					libraryState.SetError(fmt.Errorf("Import mods: %w", err))
				}
			}()
		}
	}
	if manageState.SelectDirectory != nil {
		libraryState.PickModFolder = func() {
			libraryID := libraryState.LibraryID
			manageState.SelectDirectory(context.Background(), func(path string, err error) {
				if path == "" {
					install(nil, libraryID, err)
				} else {
					install([]string{path}, libraryID, err)
				}
			})
		}
	}
	return uiapp.RootScreens{
		Library: func(theme uiapp.Theme) {
			screens.LibraryViewWithActions(b, theme, libraryState, manage, func() {
				libraryID := libraryState.LibraryID
				mygo.App.WhenReady(func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Title: locales.LibraryImportSelectModArchives(), Multiple: true,
						Filters: []mygo.FileFilter{{Name: locales.LibraryImportArchives(), Extensions: []string{"zip", "7z"}}},
					})
					install(paths, libraryID, err)
				})
			}, func() {
				go func() {
					libraryState.SetError(syncActiveLibrary(b, tasks))
				}()
			})
		},
		Registry: func(theme uiapp.Theme, origin uiapp.ShellContentOrigin) {
			registryMu.Lock()
			defer registryMu.Unlock()
			registry.Theme = theme
			screens.RegistryViewInShell(registry, origin)
		},
		SetSearchQuery: libraryState.SetSearchQuery,
		SetRegistrySearchQuery: func(query string) {
			registryMu.Lock()
			registry.SetQuery(query)
			registryMu.Unlock()
			if setter, ok := b.(interface{ SetRegistryQuery(string) }); ok {
				setter.SetRegistryQuery(query)
			}
		},
		SubmitRegistrySearch: func(query string) {
			registryMu.Lock()
			defer registryMu.Unlock()
			registry.SubmitSearch(query)
		},
		LibrarySearchQuery: func() string { return libraryState.Search },
		LocateMod: func(id string) {
			libraryState.LocateModID = id
			libraryState.Refresh()
		},
		Settings: func(theme uiapp.Theme) {
			if settingsErr == nil {
				settings.ViewWithTheme(theme)
			} else {
				ui.Text(locales.SettingsUnavailableDetail(settingsErr.Error()))
			}
		},
		SetWindowEffects: func(available uiapp.WindowEffects) {
			if settings != nil {
				settings.WindowEffects = available
			}
		},
		WaitForIgnoredFilesSave: func() error {
			if settings != nil {
				return settings.WaitForIgnoredFilesSave()
			}
			return nil
		},
		SetSettingsChanged: func(changed func(config.AppSettings)) {
			if settings != nil {
				settings.OnSettingsChanged = changed
			}
		},
		OnManageOpen:  manageState.Open,
		OnManageClose: manageState.Close,

		ManageActivationStatus: manageState.ViewActivationStatus,
		ManageLibrary:          func(theme uiapp.Theme) { screens.ManageLibraryViewWithState(b, theme, manageState) },
		TaskCenter:             tasks.View,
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
		SyncSessionState: func(*uiapp.SessionState) {
			libraryState.Refresh()
			manageState.Refresh()
			registry.Refresh()
		},
	}
}

func syncActiveLibrary(b uiapp.Backend, tasks *screens.TaskCenter) error {
	workspace, err := b.GetLibraryWorkspace()
	if err != nil {
		log.Printf("modkeeper: load library for sync: %v", err)
		return err
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return nil
	}
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		log.Printf("modkeeper: create sync task ID: %v", err)
		return err
	}
	taskID := "sync-" + hex.EncodeToString(id[:])
	if tasks != nil {
		tasks.Register(taskID, *workspace.ActiveLibraryID, models.TaskOperationSync)
	}
	if _, err := b.SyncMods(models.SyncModsInput{LibraryID: *workspace.ActiveLibraryID, TaskID: taskID}); err != nil {
		log.Printf("modkeeper: sync library: %v", err)
		return err
	}
	return nil
}

func runDesktop(appBackend *backend.App) {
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
		center.Close()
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
					center.Close()
					return
				}
				taskCenter = center
				taskCenterMu.Unlock()
			})
		})
		// MyGo cannot add DWM materials to a solid-only surface later.
		// Keep this window hidden until the first frame has resolved Off.
		material := initialWindowMaterial()
		window = mygo.NewWindow(mygo.WindowOptions{
			Vibrancy:          material,
			Hidden:            material != mygo.VibrancyNone,
			Title:             locales.CommonWindowTitle(),
			Width:             1200,
			Height:            800,
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			Content:           ui.View(uiapp.NewDesktopRootView(uiBackend, bus, func() *mygo.Window { return window })),
		})
		if needsWindowIcon() {
			var buf bytes.Buffer
			if err := png.Encode(&buf, icons.ModKeeper.Image(128, 128, nil)); err != nil {
				log.Printf("modkeeper: encode window icon: %v", err)
			} else if err := window.SetIcon(buf.Bytes()); err != nil {
				log.Printf("modkeeper: set window icon: %v", err)
			}
		}
		if material != mygo.VibrancyNone {
			window.OnReadyToShow(window.Show)
		}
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
