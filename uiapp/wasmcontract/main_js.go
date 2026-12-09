//go:build js && wasm

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"syscall/js"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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
