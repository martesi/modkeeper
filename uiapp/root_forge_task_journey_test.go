//go:build e2e && !js

package uiapp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestHeadlessTaskCenterHidesCancelForHeldRealForgeDownload(t *testing.T) {
	fixture, bus, desktopBackend := newSyncFixture(t)
	archivePath := fixture.WriteArchive("held-forge-install", "plugin.dll")
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archiveStarted := make(chan struct{})
	releaseArchive := make(chan struct{})
	var baseURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}],"meta":{"current_page":1,"last_page":1}}`)
		case "/addons":
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		case "/mod/1":
			fmt.Fprint(w, `{"data":{"id":1,"guid":"held-forge-guid","name":"Held Forge Mod","slug":"held-forge-mod"}}`)
		case "/mod/1/versions":
			fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":%d,"spt_version_constraint":"4.0.11"}],"meta":{"current_page":1,"last_page":1}}`, baseURL+"/archive.zip", len(archive))
		case "/archive.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="HeldForgeMod.zip"`)
			close(archiveStarted)
			<-releaseArchive
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	baseURL = server.URL
	t.Cleanup(func() {
		select {
		case <-releaseArchive:
		default:
			close(releaseArchive)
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

	tester := newSyncTester(t, desktopBackend, bus)
	if err := tester.Click("Registry"); err != nil {
		t.Fatal(err)
	}
	waitForRootText(t, tester, "Held Forge Mod")
	if err := tester.Click("Held Forge Mod"); err != nil {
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
	waitForRootText(t, tester, "forge_install · forge_download")
	attempt := waitForTaskReceipt(t, tester, bus.SessionState(), "registry-1-2")
	if attempt.Cancellable {
		t.Fatal("real Forge service receipt advertised cancellation")
	}
	if tester.HasText("Cancel registry-1-2") {
		t.Fatalf("Task Center offered cancellation for a non-cancellable Forge download: %q", tester.Texts())
	}

	close(releaseArchive)
	workspace := fixture.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	fixture.App.Library.Wait()
	completed := fixture.WaitForWorkspaceEventAfter(0, models.WorkspaceEventModInstallCompleted, "registry-1-2", *workspace.ActiveLibraryID)
	var installedPath string
	for _, mod := range completed.Workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
		if mod.ForgeID != nil && *mod.ForgeID == 1 && mod.ForgeVersionID != nil && *mod.ForgeVersionID == 2 {
			if mod.InstalledPath != nil {
				installedPath = *mod.InstalledPath
			}
			break
		}
	}
	if installedPath == "" {
		t.Fatalf("completed workspace has no installed mod for Forge item 1 version 2: %+v", completed.Workspace.ModsByLibraryID[*workspace.ActiveLibraryID])
	}
	installed := filepath.Join(installedPath, "SPT", "user", "mods", "held-forge-install", "plugin.dll")
	if contents, err := os.ReadFile(installed); err != nil || string(contents) != "test archive" {
		t.Fatalf("real Forge journey installed payload = %q, %v", contents, err)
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
