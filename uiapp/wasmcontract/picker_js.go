//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"syscall/js"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

func runPickerContract() {
	bus := uiapp.NewEventBus()
	backend := uiapp.NewWebBackend(js.Global().Get("window").Get("location").Get("origin").String(), bus)
	backend.StartEventPolling(context.Background())
	pickerCompleted := make(chan struct{})
	var completePicker sync.Once
	stage := "waiting for import action"
	finishPicker := func(message string) {
		js.Global().Get("window").Call("finishContract", message)
		completePicker.Do(func() { close(pickerCompleted) })
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			finishPicker(fmt.Sprintf("FAIL: picker contract panic: %v", recovered))
		}
	}()
	var importArchives func()
	var importStarted sync.Once
	importArchives = func() {
		started := false
		importStarted.Do(func() { started = true })
		if !started {
			return
		}
		stage = "opening picker"
		uploader, ok := any(backend).(uiapp.ArchiveUploader)
		if !ok {
			finishPicker("FAIL: browser backend has no archive uploader")
			return
		}
		picker := js.Global().Get("document").Call("createElement", "input")
		picker.Set("type", "file")
		picker.Set("multiple", true)
		picker.Set("accept", ".zip,.7z,.rar,application/zip,application/x-7z-compressed,application/vnd.rar")
		var changed js.Func
		changed = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			defer func() {
				if recovered := recover(); recovered != nil {
					finishPicker(fmt.Sprintf("FAIL: picker change handler panic: %v", recovered))
				}
			}()
			stage = "picker change event"
			picker.Set("onchange", js.Null())
			defer changed.Release()
			files := picker.Get("files")
			if files.IsNull() || files.Length() == 0 {
				finishPicker("FAIL: browser picker change contained no files")
				return nil
			}
			selected := files.Index(0)
			go func() {
				stage = "reading selected file"
				defer completePicker.Do(func() { close(pickerCompleted) })
				defer func() {
					if recovered := recover(); recovered != nil {
						finishPicker(fmt.Sprintf("FAIL: picker upload panic: %v", recovered))
					}
				}()
				data, err := awaitBrowserPromise(selected.Call("arrayBuffer"))
				if err != nil {
					finishPicker("FAIL: read selected file: " + err.Error())
					return
				}
				buffer := js.Global().Get("Uint8Array").New(data)
				contents := make([]byte, buffer.Get("byteLength").Int())
				js.CopyBytesToGo(contents, buffer)
				path, err := uploader.UploadArchive(context.Background(), selected.Get("name").String(), bytes.NewReader(contents))
				stage = "uploaded selected file"
				if err != nil {
					finishPicker("FAIL: upload selected file: " + err.Error())
					return
				}
				workspace, err := backend.GetLibraryWorkspace()
				if err != nil || workspace.ActiveLibraryID == nil {
					finishPicker("FAIL: active library unavailable")
					return
				}
				taskID := config.NewID()
				admissionErr := screens.InstallArchivesWithAdmission(bus.SessionState(), backend, models.InstallModArchivesInput{
					TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{path},
				})
				if admissionErr == nil {
					finishPicker("FAIL: expected ambiguous admission response")
					return
				}
				unknownObserved := hasUnknownPickerAttempt(bus, taskID)
				stage = "waiting for unknown attempt"
				verifyAmbiguousPickerAdmission(bus, taskID, unknownObserved)
			}()
			return nil
		})
		picker.Set("onchange", changed)
		go func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					finishPicker(fmt.Sprintf("FAIL: programmatic picker panic: %v", recovered))
				}
			}()
			stage = "fetching selected fixture"
			response, err := awaitBrowserPromise(js.Global().Call("fetch", "/selected.zip"))
			if err != nil {
				finishPicker("FAIL: fetch selected fixture: " + err.Error())
				return
			}
			if !response.Get("ok").Bool() {
				finishPicker(fmt.Sprintf("FAIL: fetch selected fixture returned HTTP %d", response.Get("status").Int()))
				return
			}
			data, err := awaitBrowserPromise(response.Call("arrayBuffer"))
			if err != nil {
				finishPicker("FAIL: read selected fixture: " + err.Error())
				return
			}
			parts := js.Global().Get("Array").New(data)
			file := js.Global().Get("File").New(parts, "fixture-mod.zip", map[string]any{"type": "application/zip"})
			selection := js.Global().Get("DataTransfer").New()
			selection.Get("items").Call("add", file)
			picker.Set("files", selection.Get("files"))
			if picker.Get("files").IsNull() || picker.Get("files").Length() != 1 {
				finishPicker("FAIL: programmatic file selection did not set input.files")
				return
			}
			stage = "dispatching picker change"
			picker.Call("dispatchEvent", js.Global().Get("Event").New("change", map[string]any{"bubbles": true}))
		}()
	}
	uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, _ func()) uiapp.RootScreens {
		return uiapp.RootScreens{Library: func(c *ui.Context, theme uiapp.Theme) {
			screens.LibraryViewWithActions(c, b, theme, screens.NewLibraryState(), nil, importArchives, nil)
		}, ImportArchives: importArchives}
	})
	root := uiapp.NewRootView(backend, bus)
	tester := ui.NewTester(root, 1200, 800)
	deadline := time.Now().Add(8 * time.Second)
	for !tester.HasText("Import archives") && time.Now().Before(deadline) {
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	if !tester.HasText("Import archives") {
		js.Global().Get("window").Call("finishContract", "FAIL: root view did not render Import archives; rendered text: "+fmt.Sprint(tester.Texts()))
		return
	}
	if err := tester.Click("Import archives"); err != nil {
		js.Global().Get("window").Call("finishContract", "FAIL: click Import archives: "+err.Error())
		return
	}
	select {
	case <-pickerCompleted:
	case <-time.After(15 * time.Second):
		finishPicker("FAIL: timed out waiting for picker upload and admission at stage: " + stage)
	}
}

func awaitBrowserPromise(promise js.Value) (js.Value, error) {
	type result struct {
		value js.Value
		err   error
	}
	completed := make(chan result, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any {
		value := js.Undefined()
		if len(args) > 0 {
			value = args[0]
		}
		completed <- result{value: value}
		return nil
	})
	defer resolve.Release()
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "promise rejected"
		if len(args) > 0 {
			message = args[0].String()
		}
		completed <- result{err: errors.New(message)}
		return nil
	})
	defer reject.Release()
	promise.Call("then", resolve).Call("catch", reject)
	select {
	case outcome := <-completed:
		return outcome.value, outcome.err
	case <-time.After(10 * time.Second):
		return js.Undefined(), fmt.Errorf("browser promise timed out after 10 seconds")
	}
}

func verifyAmbiguousPickerAdmission(bus *uiapp.EventBus, taskID string, unknownObserved bool) {
	if !unknownObserved {
		js.Global().Get("window").Call("finishContract", "FAIL: ambiguous admission did not mark the task attempt unknown")
		return
	}
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	if hasPickerProgress(bus, taskID) {
		return
	}
	for {
		select {
		case <-time.After(50 * time.Millisecond):
			if hasPickerProgress(bus, taskID) {
				return
			}
		case <-deadline.C:
			js.Global().Get("window").Call("finishContract", "FAIL: no progress event after ambiguous admission")
			return
		}
	}
}

func hasUnknownPickerAttempt(bus *uiapp.EventBus, taskID string) bool {
	for _, attempt := range bus.SessionState().TaskAttempts() {
		if attempt.TaskID == taskID && attempt.Unknown {
			return true
		}
	}
	return false
}

func hasPickerProgress(bus *uiapp.EventBus, taskID string) bool {
	events, _ := bus.EventsAfter(0)
	for _, event := range events {
		if event.Kind != uiapp.EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil && progress.TaskID == taskID {
			js.Global().Get("window").Call("finishContract", "PASS: picker upload, ambiguous admission, and progress observed")
			return true
		}
	}
	return false
}
