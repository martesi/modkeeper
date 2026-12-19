//go:build e2e && !js

package uiapp_test

import (
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestHeadlessTaskCenterCancelsAndRetriesRealForgeDownload(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		name := "failed"
		if cancel {
			name = "cancelled"
		}
		t.Run(name, func(t *testing.T) { runForgeTaskActions(t, cancel, false) })
	}
	t.Run("same IDs after endpoint change", func(t *testing.T) { runForgeTaskActions(t, false, true) })
}

func runForgeTaskActions(t *testing.T, cancel, changedEndpoint bool) {
	fixture, bus, desktopBackend := newSyncFixture(t)
	archivePath := fixture.WriteArchive("held-forge-install", "plugin.dll")
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archiveStarted := make(chan struct{})
	downloadCancelled := make(chan struct{})
	releaseFailure := make(chan struct{})
	var downloads, detailReads, versionReads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/1":
			detailReads.Add(1)
			fmt.Fprint(w, `{"data":{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}}`)
		case "/mod/1/versions":
			versionReads.Add(1)
			scheme := "http://" + r.Host
			fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":%d,"spt_version_constraint":"4.0.11"}],"meta":{"current_page":1,"last_page":1}}`, scheme+"/archive.zip", len(archive))
		case "/archive.zip":
			if downloads.Add(1) == 1 {
				close(archiveStarted)
				select {
				case <-r.Context().Done():
					close(downloadCancelled)
				case <-releaseFailure:
					http.Error(w, "synthetic download failure", http.StatusServiceUnavailable)
				}
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="HeldForgeMod.zip"`)
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	released := false
	t.Cleanup(func() {
		if !released {
			close(releaseFailure)
		}
		server.Close()
	})
	settings, err := fixture.App.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.ForgeEndpoint = server.URL
	if _, err := fixture.App.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	libraryID := *workspace.ActiveLibraryID

	tester := newSyncTester(t, desktopBackend, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Held Forge Mod")
	if err := tester.Click("Held Forge Mod"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Choose version")
	if err := tester.Click("Choose version"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Install 1.0.0")
	if err := tester.Click("Install 1.0.0"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-archiveStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("real Forge service did not reach the held archive response")
	}
	if err := tester.Click("Tasks"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Download · Downloading")
	original := waitForTaskReceipt(t, tester, bus.SessionState(), "registry-1-2")
	if !original.Cancellable {
		t.Fatal("receipt did not expose Cancel during download")
	}
	if _, ok := tester.AccessByRole(ui.RoleButton, "Cancel Download"); !ok {
		t.Fatal("missing active Forge Cancel control")
	}
	if cancel {
		writeTaskActionProof(t, tester, "after-active.png")
		if err := tester.Click("Cancel Download"); err != nil {
			t.Fatal(err)
		}
		select {
		case <-downloadCancelled:
		case <-time.After(5 * time.Second):
			t.Fatal("Cancel did not stop the actual archive request")
		}
	} else {
		close(releaseFailure)
		released = true
	}
	fixture.App.Library.Wait()
	wantStage, wantText := models.TaskStageTaskFailed, "Failed"
	if cancel {
		wantStage, wantText = models.TaskStageTaskCancelled, "Cancelled"
	}
	waitForRootText(t, tester, wantText)
	waitForRootText(t, tester, "No active tasks.")
	if tester.HasText("Latest task completed") {
		t.Fatalf("terminal Forge outcome was shown as a success: %q", tester.Texts())
	}
	var retryLabel string
	for _, node := range tester.AccessAll() {
		if node.Role == ui.RoleButton && strings.HasPrefix(node.Name, "Retry Download · Library:") {
			retryLabel = node.Name
		}
	}
	if retryLabel == "" {
		t.Fatalf("missing Forge Retry on %v outcome: %q", wantStage, tester.Texts())
	}
	attempts := bus.SessionState().TaskAttempts()
	if len(attempts) != 1 || attempts[0].Stage != wantStage ||
		!attempts[0].Completed || attempts[0].Cancellable || downloads.Load() != 1 {
		t.Fatalf("expected one terminal attempt and no automatic retry: %+v downloads=%d", attempts, downloads.Load())
	}
	if got := fixture.Workspace().ModsByLibraryID[libraryID]; len(got) != 0 {
		t.Fatalf("failed or cancelled download installed a mod: %+v", got)
	}
	if cancel {
		writeTaskActionProof(t, tester, "after-retry.png")
	}
	if changedEndpoint {
		otherArchive, err := os.ReadFile(fixture.WriteArchive("different-forge-package", "other.dll"))
		if err != nil {
			t.Fatal(err)
		}
		var otherRequests atomic.Int32
		other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			otherRequests.Add(1)
			switch r.URL.Path {
			case "/mod/1":
				fmt.Fprint(w, `{"data":{"id":1,"guid":"different-forge-guid","name":"Different Forge Mod"}}`)
			case "/mod/1/versions":
				fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":%d,"spt_version_constraint":"4.0.11"}]}`,
					"http://"+r.Host+"/archive.zip", len(otherArchive))
			case "/archive.zip":
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Content-Disposition", `attachment; filename="DifferentForgeMod.zip"`)
				_, _ = w.Write(otherArchive)
			default:
				http.NotFound(w, r)
			}
		}))
		defer other.Close()
		settings.ForgeEndpoint = other.URL
		if _, err := fixture.App.SaveSettings(settings); err != nil {
			t.Fatal(err)
		}
		if err := tester.Click(retryLabel); err != nil {
			t.Fatal(err)
		}
		pollForgeTask(t, tester, func() bool { return tester.HasText("The Forge endpoint changed.") })
		fixture.App.Library.Wait()
		if got := otherRequests.Load(); got != 0 {
			t.Fatalf("rejected retry reached the replacement endpoint: %d requests", got)
		}
		if got := fixture.Workspace().ModsByLibraryID[libraryID]; len(got) != 0 {
			t.Fatalf("rejected retry installed a mod: %+v", got)
		}
		if got := bus.SessionState().TaskAttempts(); len(got) != 1 || got[0].ClientAttemptID != original.ClientAttemptID || !got[0].Completed {
			t.Fatalf("rejected retry retained an unexpected attempt: %+v", got)
		}
		writeTaskActionProof(t, tester, "after-endpoint-retry.png")
		return
	}
	beforeDetail, beforeVersions := detailReads.Load(), versionReads.Load()
	if err := tester.Click(retryLabel); err != nil {
		t.Fatal(err)
	}
	pollForgeTask(t, tester, func() bool {
		for _, next := range bus.SessionState().TaskAttempts() {
			if next.TaskID != original.TaskID && next.ClientAttemptID != original.ClientAttemptID &&
				next.ExecutionID != original.ExecutionID && next.LibraryID == libraryID &&
				next.ReceiptAdopted && next.Completed && next.Stage == models.TaskStageTaskCompleted {
				return true
			}
		}
		return false
	})
	fixture.App.Library.Wait()
	if downloads.Load() != 2 || detailReads.Load() <= beforeDetail || versionReads.Load() <= beforeVersions {
		t.Fatalf("retry did not use fresh metadata and one fresh archive: detail %d→%d versions %d→%d archives=%d",
			beforeDetail, detailReads.Load(), beforeVersions, versionReads.Load(), downloads.Load())
	}
	mods := fixture.Workspace().ModsByLibraryID[libraryID]
	if len(mods) != 1 || mods[0].ForgeID == nil || *mods[0].ForgeID != 1 ||
		mods[0].ForgeVersionID == nil || *mods[0].ForgeVersionID != 2 || mods[0].InstalledPath == nil {
		t.Fatalf("retry did not preserve the original mod and version: %+v", mods)
	}
	installed := filepath.Join(*mods[0].InstalledPath, "SPT", "user", "mods", "held-forge-install", "plugin.dll")
	if contents, err := os.ReadFile(installed); err != nil || string(contents) != "test archive" {
		t.Fatalf("real Forge retry installed payload = %q, %v", contents, err)
	}
	if !tester.HasText(wantText) {
		t.Fatal("manual retry removed original history row")
	}
}

func pollForgeTask(t *testing.T, tester *ui.Tester, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if ready() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("Forge task did not reach expected state: %q", tester.Texts())
}

// Proof is explicitly opt-in, written only to the reviewer’s scratch directory.
func writeTaskActionProof(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MODKEEPER_TASK_PROOF_DIR")
	if dir == "" {
		return
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

func waitForTaskReceipt(t *testing.T, tester *ui.Tester, state *uiapp.SessionState, taskID string) uiapp.TaskAttempt {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		tester.Frame()
		for _, attempt := range state.TaskAttempts() {
			if attempt.TaskID == taskID && attempt.ReceiptAdopted && attempt.CancellationKnown && attempt.ExecutionID != "" {
				return attempt
			}
		}
		select {
		case <-deadline.C:
			t.Fatalf("task %q did not adopt its accepted receipt: %+v", taskID, state.TaskAttempts())
			return uiapp.TaskAttempt{}
		default:
			runtime.Gosched()
		}
	}
}
