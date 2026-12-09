//go:build !js

package uiapp

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestLifecycleShutdownWaitsForRealBackendReleaseAfterTerminalProgress(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	archivePath := f.WriteArchive("shutdown", "mod/content.txt")
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	bus := NewEventBus()
	terminal := make(chan struct{})
	resume := make(chan struct{})
	finalWorkspace := make(chan struct{})
	f.App.Library.SetEventSenders(func(event models.TaskProgressEvent) error {
		if err := bus.PublishProgress(event); err != nil {
			return err
		}
		if event.TaskID == "shutdown-task" && (event.Stage == models.TaskStageTaskCompleted || event.Stage == models.TaskStageTaskPartialFailure || event.Stage == models.TaskStageTaskFailed || event.Stage == models.TaskStageTaskCancelled) {
			close(terminal)
			<-resume
		}
		return nil
	}, func(event models.WorkspaceEvent) error {
		if err := bus.PublishWorkspace(event); err != nil {
			return err
		}
		if event.TaskID == "shutdown-task" {
			close(finalWorkspace)
		}
		return nil
	})
	api := http.NewServeMux()
	backend := NewDesktopBackend(f.App, bus)
	lifecycle := RegisterHandlersWithTaskWait(api, backend, bus, f.App.Library.Wait)
	t.Cleanup(lifecycle.Stop)
	post := func(path, contentType string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		response := httptest.NewRecorder()
		api.ServeHTTP(response, req)
		return response
	}
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	part, err := form.CreateFormFile("file", "shutdown.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(archive); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	uploaded := post("/api/archive", form.FormDataContentType(), &upload)
	var handle struct {
		Path string `json:"path"`
	}
	if uploaded.Code != http.StatusOK || json.Unmarshal(uploaded.Body.Bytes(), &handle) != nil {
		t.Fatalf("archive upload status=%d body=%s", uploaded.Code, uploaded.Body)
	}
	input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "shutdown-task", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{handle.Path}})
	command, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
	if response := post("/api/command", "application/json", bytes.NewReader(command)); response.Code != http.StatusOK {
		t.Fatalf("install status=%d body=%s", response.Code, response.Body)
	}
	select {
	case <-terminal:
	case <-time.After(5 * time.Second):
		t.Fatal("real backend did not emit terminal progress")
	}
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	assertLifecycleStillWaiting(t, stopped, "Stop returned after terminal progress but before backend release")
	select {
	case <-finalWorkspace:
		t.Fatal("final workspace was published before terminal progress gate opened")
	default:
	}
	close(resume)
	select {
	case <-finalWorkspace:
	case <-time.After(5 * time.Second):
		t.Fatal("backend did not publish its final workspace")
	}
	waitLifecycleStop(t, stopped)
	if err := f.App.Library.CancelTask("shutdown-task", *workspace.ActiveLibraryID); err == nil {
		t.Fatal("task registry entry remained after Stop")
	}
}
