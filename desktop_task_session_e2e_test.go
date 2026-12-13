//go:build e2e && !server

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestProductionDesktopTaskHistoryOnlyLivesInSession(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "clean-config"
		if legacy {
			name = "existing-legacy-file"
		}
		t.Run(name, func(t *testing.T) {
			fixture := testkit.NewFixture(t)
			fixture.App.Library.Wait()
			const oldHistory = `[{"taskId":"synthetic-legacy-task","libraryId":"synthetic-legacy-library","operation":"forge_install","status":"success","timestamp":"2026-01-01T00:00:00Z","logTail":[]}]`
			historyPath := filepath.Join(filepath.Dir(fixture.ConfigPath), "task-history.json")
			previous := desktopTaskStateDir
			desktopTaskStateDir = filepath.Dir(historyPath)
			t.Cleanup(func() { desktopTaskStateDir = previous })
			if legacy {
				if err := os.WriteFile(historyPath, []byte(oldHistory), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var center *screens.TaskCenter
			uiapp.RegisterRootScreens(func(b uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
				return desktopRootScreensWithHooks(b, bus, manage, nil, nil, nil, nil, func(taskCenter *screens.TaskCenter) {
					center = taskCenter
				})
			})
			t.Cleanup(func() { uiapp.RegisterRootScreens(desktopRootScreens) })
			open := func(bus *uiapp.EventBus) *ui.Tester {
				t.Helper()
				tester := ui.NewTester(RootView(uiapp.NewDesktopBackend(fixture.App, bus), bus), 1200, 800)
				waitForDesktopRootWorkspace(t, tester, bus)
				if err := tester.Click("Tasks"); err != nil {
					t.Fatalf("open Task Center: %v", err)
				}
				if !waitForDesktopRootText(t, tester, "No events yet.") || center == nil || len(center.History()) != 0 {
					t.Fatalf("fresh desktop Task Center was not empty: %q", tester.Texts())
				}
				return tester
			}
			bus := uiapp.NewEventBus()
			tester := open(bus)
			defer tester.Close()
			libraryID := *fixture.Workspace().ActiveLibraryID
			const taskID = "synthetic-current-sync"
			clientID := center.Register(taskID, libraryID, models.TaskOperationSync)
			if clientID == "" {
				t.Fatal("failed to admit synthetic Sync attempt")
			}
			if err := bus.PublishProgress(models.TaskProgressEvent{
				TaskID: taskID, ClientAttemptID: clientID, LibraryID: libraryID, Operation: models.TaskOperationSync,
				Sequence: 1, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted,
			}); err != nil {
				t.Fatal(err)
			}
			if !waitForDesktopRootText(t, tester, "Latest task completed") {
				t.Fatalf("no visible same-session outcome: %q", tester.Texts())
			}
			if h := center.History(); len(h) != 1 || h[0].TaskID != taskID || h[0].ClientAttemptID != clientID {
				t.Fatalf("same-session history did not retain exact outcome: %+v", h)
			}
			tester.Close()
			center.Close()
			fixture.Reload()
			restarted := open(uiapp.NewEventBus())
			defer restarted.Close()
			defer center.Close()
			data, err := os.ReadFile(historyPath)
			if legacy {
				if err != nil || string(data) != oldHistory {
					t.Fatalf("legacy Task Center file changed: %q (%v)", data, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("Task Center created a history file: %q (%v)", data, err)
			}
		})
	}
}
