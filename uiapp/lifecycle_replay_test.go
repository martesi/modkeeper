//go:build !js

package uiapp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestLifecycleShutdownAfterCompletedAttemptReplay(t *testing.T) {
	for _, name := range []string{CommandSyncMods, CommandForgeDownloadVersion} {
		t.Run(name, func(t *testing.T) {
			f := testkit.NewFixture(t)
			workspace := f.Workspace()
			if workspace.ActiveLibraryID == nil {
				t.Fatal("fixture has no active library")
			}

			input := map[string]any{
				"taskId": "shutdown-retry", "libraryId": *workspace.ActiveLibraryID, "clientAttemptId": "same-attempt",
			}
			terminalStage := models.TaskStageTaskCompleted
			var requests atomic.Int32
			if name == CommandForgeDownloadVersion {
				// Admission still succeeds; a missing fixture mod finishes with a
				// terminal failure and requires exactly one real Forge request.
				origin := testkit.NewHTTPFixture(t, func(mux *http.ServeMux) {
					mux.HandleFunc("/mod/1", func(w http.ResponseWriter, r *http.Request) {
						requests.Add(1)
						http.NotFound(w, r)
					})
				})
				f.App.Forge.Endpoint = func() string { return origin.URL }
				input["kind"], input["itemId"], input["versionId"] = "mod", 1, 1
				terminalStage = models.TaskStageTaskFailed
			}

			bus := NewEventBus()
			b := NewDesktopBackend(f.App, bus)
			f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
			mux := http.NewServeMux()
			lifecycle := RegisterHandlersWithTaskWait(mux, b, bus, f.App.TaskWaiter())
			body, err := json.Marshal(map[string]any{"name": name, "input": input})
			if err != nil {
				t.Fatal(err)
			}
			post := func() apiResponse {
				t.Helper()
				req := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Modkeeper-Request", "1")
				req.Header.Set("Origin", "http://example.com")
				response := httptest.NewRecorder()
				mux.ServeHTTP(response, req)

				var value apiResponse
				if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &value) != nil || value.Error != "" {
					t.Fatalf("command status=%d body=%s", response.Code, response.Body)
				}
				return value
			}

			first := post()
			var receipt models.OperationAccepted
			if err := json.Unmarshal(first.Result, &receipt); err != nil || !receipt.Accepted || receipt.ExecutionID == "" {
				t.Fatalf("initial admission %s: %v", first.Result, err)
			}
			t.Cleanup(func() {
				// If the regression reappears, release its phantom pending
				// entry after the deadline assertion so cleanup can finish.
				lifecycle.executionTerminal(receipt.ExecutionID)
				lifecycle.Stop()
			})
			f.App.Library.Wait()
			retry := post()
			if !bytes.Equal(first.Result, retry.Result) {
				t.Fatalf("replayed result %s differs from original %s", retry.Result, first.Result)
			}

			stopped := make(chan struct{})
			go func() { lifecycle.Stop(); close(stopped) }()
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("completed attempt replay kept shutdown waiting for another execution")
			}
			events, _ := bus.EventsAfter(0)
			var started, finished int
			for _, event := range events {
				if event.Kind != EventProgress {
					continue
				}
				var progress models.TaskProgressEvent
				if err := json.Unmarshal(event.Data, &progress); err != nil {
					t.Fatal(err)
				}
				if progress.TaskID != "shutdown-retry" {
					continue
				}
				if progress.ExecutionID != receipt.ExecutionID {
					t.Fatalf("retry created execution %q", progress.ExecutionID)
				}
				switch progress.Stage {
				case models.TaskStageTaskStarted:
					started++
				case terminalStage:
					finished++
				}
			}
			if started != 1 || finished != 1 {
				t.Fatalf("execution started %d times and reached %s %d times", started, terminalStage, finished)
			}
			if name == CommandForgeDownloadVersion && requests.Load() != 1 {
				t.Fatalf("Forge fixture received %d requests, want one", requests.Load())
			}
		})
	}
}
