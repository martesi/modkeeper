//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"syscall/js"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

func init() { uiapp.RegisterRootScreens(webRootScreens) }

var RootView = uiapp.NewRootView

func webRootScreens(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
	tasks, tasksErr := screens.NewTaskCenter(bus, screens.NewWebTaskHistoryStore(), b)
	registry := &screens.RegistryState{Backend: b, ShellLayout: true}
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
	importArchives := browserArchiveImport(b, bus, libraryState, func() {
		invalidateMu.Lock()
		invalidateNow := invalidate
		invalidateMu.Unlock()
		if invalidateNow != nil {
			invalidateNow()
		}
	})
	return uiapp.RootScreens{
		Library: func(c *ui.Context, theme uiapp.Theme) {
			invalidateMu.Lock()
			invalidate = c.Invalidate
			invalidateMu.Unlock()
			screens.LibraryViewWithActions(c, b, theme, libraryState, manage, importArchives, func() { go syncWebLibrary(b, tasks) })
		},
		ImportArchives: importArchives,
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

func browserArchiveImport(b uiapp.Backend, bus *uiapp.EventBus, state *screens.LibraryState, invalidate func()) func() {
	uploader, ok := b.(uiapp.ArchiveUploader)
	if !ok || bus == nil {
		return nil
	}
	return func() {
		document := js.Global().Get("document")
		input := document.Call("createElement", "input")
		input.Set("type", "file")
		input.Set("multiple", true)
		input.Set("accept", ".zip,.7z,.rar,application/zip,application/x-7z-compressed,application/vnd.rar")
		var onChange js.Func
		onChange = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			input.Set("onchange", js.Null())
			defer onChange.Release()
			files := input.Get("files")
			if files.IsNull() || files.Length() == 0 {
				return nil
			}
			selected := make([]js.Value, files.Length())
			for i := range selected {
				selected[i] = files.Index(i)
			}
			go func() {
				if err := installBrowserArchives(b, uploader, bus, selected); err != nil {
					log.Printf("modkeeper: browser archive import: %v", err)
					state.SetError(fmt.Errorf("Archive import failed: %w. Check Tasks before selecting again if the install outcome is unknown.", err))
				} else {
					state.SetError(nil)
				}
				invalidate()
			}()
			return nil
		})
		input.Set("onchange", onChange)
		input.Call("click")
	}
}

func installBrowserArchives(backend uiapp.Backend, uploader uiapp.ArchiveUploader, bus *uiapp.EventBus, files []js.Value) error {
	workspace, err := backend.GetLibraryWorkspace()
	if err != nil || workspace == nil || workspace.ActiveLibraryID == nil {
		if err == nil {
			err = errors.New("activate a library before importing archives")
		}
		return fmt.Errorf("load active library: %w", err)
	}
	taskID := config.NewID()
	paths := make([]string, 0, len(files))
	for _, file := range files {
		content, readErr := awaitBrowserPromise(file.Call("arrayBuffer"))
		if readErr != nil {
			return fmt.Errorf("read %q: %w", file.Get("name").String(), readErr)
		}
		buffer := js.Global().Get("Uint8Array").New(content)
		data := make([]byte, buffer.Get("byteLength").Int())
		js.CopyBytesToGo(data, buffer)
		path, uploadErr := uploader.UploadArchive(context.Background(), file.Get("name").String(), bytes.NewReader(data))
		if uploadErr != nil {
			return fmt.Errorf("upload %q: %w", file.Get("name").String(), uploadErr)
		}
		paths = append(paths, path)
	}
	err = screens.InstallArchivesWithAdmission(bus.SessionState(), backend, models.InstallModArchivesInput{
		TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: paths,
	})
	if err != nil {
		return fmt.Errorf("admit install: %w", err)
	}
	return nil
}

func awaitBrowserPromise(promise js.Value) (js.Value, error) {
	type settled struct {
		value js.Value
		err   string
	}
	result := make(chan settled, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any {
		result <- settled{value: args[0]}
		return nil
	})
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "browser file read failed"
		if len(args) > 0 {
			message = args[0].String()
		}
		result <- settled{err: message}
		return nil
	})
	defer resolve.Release()
	defer reject.Release()
	promise.Call("then", resolve, reject)
	value := <-result
	if value.err != "" {
		return js.Undefined(), errors.New(value.err)
	}
	return value.value, nil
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
			Title:   "Modkeeper",
			Width:   1200,
			Height:  800,
			Content: ui.View(RootView(backend, bus)),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Printf("modkeeper: web application failed: %v", err)
	}
}
