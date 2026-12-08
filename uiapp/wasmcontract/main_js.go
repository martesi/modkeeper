//go:build js && wasm

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

func main() {
	result := js.Global().Get("document").Call("getElementById", "result")
	fail := func(err error) {
		result.Set("textContent", "FAIL: "+err.Error())
		js.Global().Get("window").Call("finishContract", "FAIL: "+err.Error())
	}
	query := js.Global().Get("URLSearchParams").New(js.Global().Get("window").Get("location").Get("search"))
	mode := query.Call("get", "case").String()
	expectedEpoch := query.Call("get", "epoch").String()
	if mode == "picker" {
		if err := verifyBrowserNetworkPolicy(); err != nil {
			fail(err)
			return
		}
		runPickerContract()
		return
	}
	bus := uiapp.NewEventBus()
	backend := uiapp.NewWebBackend(js.Global().Get("window").Get("location").Get("origin").String(), bus)
	if mode == "typed-error" {
		_, err := backend.GetLibraryWorkspace()
		var coded *models.Error
		if err == nil || err.Error() != "outer backend context: WrappedContractFailure: map[detail:structured]" || !errors.As(err, &coded) || coded.Code != "WrappedContractFailure" {
			fail(fmt.Errorf("typed backend error = %v, coded = %#v", err, coded))
			return
		}
		data, ok := coded.Data.(map[string]any)
		if !ok || data["detail"] != "structured" {
			fail(fmt.Errorf("typed backend error data = %#v", coded.Data))
			return
		}
		result.Set("textContent", "PASS: typed error preserved")
		js.Global().Get("window").Call("finishContract", "PASS: typed error preserved")
		return
	}
	if expectedEpoch == "" {
		fail(fmt.Errorf("missing actual server epoch"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	consumerEvents := make(chan uiapp.Event, 8192)
	stopObserving := bus.Observe(func(event uiapp.Event) { consumerEvents <- event })
	defer stopObserving()
	backend.StartEventPolling(ctx)
	wantReason := map[string]string{"restart": "server_restart", "future": "future_cursor", "replay": "replay_expired"}[mode]
	if wantReason == "" {
		fail(fmt.Errorf("unknown test case %q", mode))
		return
	}
	if err := verifyInvalidResetFixtures(wantReason); err != nil {
		fail(err)
		return
	}
	var resetCount int
	var observedConsumerEvents []uiapp.Event
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	var observation *time.Timer
	var observationDone <-chan time.Time
	for {
		select {
		case event, open := <-consumerEvents:
			if !open {
				fail(fmt.Errorf("reset consumer closed before %s reset", mode))
				return
			}
			observedConsumerEvents = append(observedConsumerEvents, event)
			if event.Kind != uiapp.EventReset {
				continue
			}
			resetCount++
			if resetCount == 1 {
				observation = time.NewTimer(600 * time.Millisecond)
				observationDone = observation.C
			} else {
				fail(fmt.Errorf("got more than one %s reset", mode))
				return
			}
		case <-observationDone:
			if observation != nil {
				observation.Stop()
			}
			journalEvents, _ := bus.EventsAfter(0)
			retained := 0
			retainedTaskID := ""
			if mode == "replay" {
				retained = 4096
			} else if mode == "restart" {
				retained = 4
				retainedTaskID = "restart-recovery-event"
			}
			if err := validateResetProof(observedConsumerEvents, wantReason, expectedEpoch, retained, retainedTaskID); err != nil {
				fail(fmt.Errorf("%s consumer stream: %w", mode, err))
				return
			}
			if err := validateResetProof(journalEvents, wantReason, expectedEpoch, retained, retainedTaskID); err != nil {
				fail(fmt.Errorf("%s replay journal: %w", mode, err))
				return
			}
			if resetCount != 1 {
				fail(fmt.Errorf("got %d %s resets, want exactly one", resetCount, mode))
				return
			}
			result.Set("textContent", "PASS: "+mode+" reset")
			js.Global().Get("window").Call("finishContract", "PASS: "+mode+" reset")
			return
		case <-deadline.C:
			fail(fmt.Errorf("timed out waiting for %s reset", wantReason))
			return
		}
	}
}

func verifyBrowserNetworkPolicy() error {
	origin := js.Global().Get("window").Get("location").Get("origin").String()
	response, err := http.Get(origin + "/contract.wasm")
	if err != nil {
		return fmt.Errorf("local browser fixture request failed: %w", err)
	}
	if err := response.Body.Close(); err != nil {
		return fmt.Errorf("close local browser fixture response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("local browser fixture returned HTTP %d", response.StatusCode)
	}

	_, err = http.Get("https://192.0.2.8/test-network-policy-probe")
	if err == nil || !strings.Contains(err.Error(), "test network policy") {
		return fmt.Errorf("external browser request error = %v, want loopback-only rejection", err)
	}
	window := js.Global().Get("window")
	blocked := window.Get("__modkeeperBlockedExternalFetches")
	if blocked.Type() != js.TypeNumber {
		return fmt.Errorf("test page did not expose its external-fetch counter")
	}
	if count := blocked.Int(); count != 0 {
		return fmt.Errorf("external browser request reached fetch %d times", count)
	}
	return nil
}

// runPickerContract mounts the shared root view in Chromium and clicks the
// visible library action through MyGo's real hit-testing path. The page shim
// supplies a browser File when the production-shaped picker callback opens it.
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

func expectedWorkspace() map[string]any {
	return map[string]any{
		"libraries":        []any{map[string]any{"path": "/fixture/library-root"}},
		"modsByLibraryId":  map[string]any{},
		"toolsByLibraryId": map[string]any{},
		"settings": map[string]any{
			"theme": "dark", "accentColor": "fixture-accent", "language": "fixture-language",
			"enableModsOnInstall": false, "warnIncompatibleForgeInstall": false, "forgeEndpoint": "https://fixture.invalid/api",
		},
	}
}

func validateResetProof(events []uiapp.Event, wantReason, expectedEpoch string, wantRetained int, wantTaskID string) error {
	var resetEvents []uiapp.Event
	retained := 0
	var previousRetainedCursor uint64
	for _, event := range events {
		if event.Kind == uiapp.EventReset {
			resetEvents = append(resetEvents, event)
			continue
		}
		var retainedEvent models.WorkspaceEvent
		if wantRetained == 0 || event.Kind != uiapp.EventWorkspace || json.Unmarshal(event.Data, &retainedEvent) != nil || retainedEvent.Type != models.WorkspaceEventSyncCompleted {
			return fmt.Errorf("unexpected retained event kind/data: %q %s", event.Kind, event.Data)
		}
		if wantTaskID != "" && retainedEvent.TaskID != wantTaskID {
			return fmt.Errorf("retained event task ID %q, want %q", retainedEvent.TaskID, wantTaskID)
		}
		if retained > 0 && event.Cursor <= previousRetainedCursor {
			return fmt.Errorf("retained event cursor %d is not after previous cursor %d", event.Cursor, previousRetainedCursor)
		}
		previousRetainedCursor = event.Cursor
		retained++
	}
	if retained != wantRetained {
		return fmt.Errorf("got %d retained replay events, want %d", retained, wantRetained)
	}
	if len(resetEvents) != 1 {
		return fmt.Errorf("got %d reset events in %d consumer/journal events, want exactly one", len(resetEvents), len(events))
	}
	if len(events) == 0 || events[len(events)-1].Kind != uiapp.EventReset {
		return fmt.Errorf("authoritative reset was not delivered after retained events")
	}
	var reset struct {
		Reason    string         `json:"reason"`
		Epoch     string         `json:"epoch"`
		Workspace map[string]any `json:"workspace"`
	}
	if err := json.Unmarshal(resetEvents[0].Data, &reset); err != nil {
		return err
	}
	if reset.Reason != wantReason {
		return fmt.Errorf("reset reason %q, want %q", reset.Reason, wantReason)
	}
	if reset.Epoch != expectedEpoch {
		return fmt.Errorf("reset epoch %q, want actual server epoch %q", reset.Epoch, expectedEpoch)
	}
	workspaceEpoch, _ := reset.Workspace["serverEpoch"].(string)
	workspaceRevision, _ := reset.Workspace["workspaceRevision"].(float64)
	if workspaceEpoch != expectedEpoch || workspaceRevision < 1 {
		return fmt.Errorf("versioned reset workspace epoch=%q revision=%v, want epoch %q and positive revision", workspaceEpoch, workspaceRevision, expectedEpoch)
	}
	delete(reset.Workspace, "serverEpoch")
	delete(reset.Workspace, "workspaceRevision")
	wantWorkspace := expectedWorkspace()
	if !sameJSONValue(reset.Workspace, wantWorkspace) {
		return fmt.Errorf("reset authoritative workspace = %#v, want %#v", reset.Workspace, wantWorkspace)
	}
	return nil
}

func verifyInvalidResetFixtures(wantReason string) error {
	workspace := expectedWorkspace()
	workspace["serverEpoch"] = "fixture-epoch"
	workspace["workspaceRevision"] = float64(1)
	validData, err := json.Marshal(map[string]any{
		"reason": wantReason, "epoch": "fixture-epoch", "workspace": workspace,
	})
	if err != nil {
		return err
	}
	valid := uiapp.Event{Kind: uiapp.EventReset, Data: validData}
	if err := validateResetProof([]uiapp.Event{valid, valid}, wantReason, "fixture-epoch", 0, ""); err == nil {
		return fmt.Errorf("duplicate reset negative fixture was accepted")
	}
	incompleteData, err := json.Marshal(map[string]any{
		"reason": wantReason, "epoch": "fixture-epoch",
		"workspace": map[string]any{"activeLibraryId": "fixture-active-library", "libraries": []any{}},
	})
	if err != nil {
		return err
	}
	if err := validateResetProof([]uiapp.Event{{Kind: uiapp.EventReset, Data: incompleteData}}, wantReason, "fixture-epoch", 0, ""); err == nil {
		return fmt.Errorf("incomplete reset negative fixture was accepted")
	}
	return nil
}

func sameJSONValue(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}
