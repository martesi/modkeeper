package uiapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/testkit"
)

type blockingWorkspaceBackend struct {
	fakeBackend
	started chan struct{}
	resume  chan struct{}
}

type lifecycleInstallBackend struct {
	fakeBackend
	mu         sync.Mutex
	accepted   []bool
	executions []models.InstallModArchivesInput
}

func (b *lifecycleInstallBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	index := len(b.executions)
	b.executions = append(b.executions, input)
	return &models.OperationAccepted{Accepted: b.accepted[index], ExecutionID: fmt.Sprintf("server-execution-%d", index)}, nil
}

func (*lifecycleInstallBackend) CancelTask(string, string) error { return nil }

func TestLifecycleShutdownTracksOverlappingExecutions(t *testing.T) {
	backend := &lifecycleInstallBackend{accepted: []bool{true, false}}
	bus := NewEventBus()
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, bus)
	t.Cleanup(lifecycle.Stop)
	post := func(path, contentType string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	upload := func(name string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, "archive")
		_ = form.Close()
		res := post("/api/archive", form.FormDataContentType(), &body)
		var result struct {
			Path string `json:"path"`
		}
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil {
			t.Fatalf("upload status=%d body=%s", res.Code, res.Body)
		}
		return result.Path
	}
	install := func(handle string) {
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "same-task", LibraryID: "lib", ArchivePaths: []string{handle}})
		body, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		if res := post("/api/command", "application/json", bytes.NewReader(body)); res.Code != http.StatusOK {
			t.Fatalf("install status=%d body=%s", res.Code, res.Body)
		}
	}
	install(upload("first.zip"))
	install(upload("second.zip")) // Rejected admission with the same client task ID.
	backend.mu.Lock()
	firstExecution := "server-execution-0"
	clientExecution := backend.executions[0].ExecutionID
	backend.mu.Unlock()
	if firstExecution == "" || firstExecution == clientExecution {
		t.Fatalf("server receipt did not replace client execution ID: server=%q client=%q", firstExecution, clientExecution)
	}
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	assertLifecycleStillWaiting(t, stopped, "rejected overlap cleared the accepted execution")
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "same-task", LibraryID: "lib", ExecutionID: firstExecution, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	waitLifecycleStop(t, stopped)
}

func TestLifecycleShutdownWaitsForCancellationTerminalEvent(t *testing.T) {
	backend := &lifecycleInstallBackend{accepted: []bool{true}}
	bus := NewEventBus()
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, bus)
	t.Cleanup(lifecycle.Stop)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/command", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	// Use an upload handle created in the lifecycle's store.
	var upload bytes.Buffer
	form := multipart.NewWriter(&upload)
	part, err := form.CreateFormFile("file", "cancel.zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "archive")
	_ = form.Close()
	uploadRequest := httptest.NewRequest(http.MethodPost, "/api/archive", &upload)
	uploadRequest.Header.Set("Content-Type", form.FormDataContentType())
	uploadRequest.Header.Set("X-Modkeeper-Request", "1")
	uploadRequest.Header.Set("Origin", "http://example.com")
	uploadResponse := httptest.NewRecorder()
	mux.ServeHTTP(uploadResponse, uploadRequest)
	var uploaded struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(uploadResponse.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "cancel-task", LibraryID: "lib", ArchivePaths: []string{uploaded.Path}})
	command, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
	if res := post(string(command)); res.Code != http.StatusOK {
		t.Fatalf("install status=%d body=%s", res.Code, res.Body)
	}
	backend.mu.Lock()
	executionID := "server-execution-0"
	backend.mu.Unlock()
	cancel, _ := json.Marshal(map[string]any{"name": CommandCancelTask, "input": map[string]string{"taskId": "cancel-task", "libraryId": "lib"}})
	if res := post(string(cancel)); res.Code != http.StatusOK {
		t.Fatalf("cancel status=%d body=%s", res.Code, res.Body)
	}
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	assertLifecycleStillWaiting(t, stopped, "successful cancellation cleared pending work before its terminal event")
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "cancel-task", LibraryID: "lib", ExecutionID: executionID, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCancelled}); err != nil {
		t.Fatal(err)
	}
	waitLifecycleStop(t, stopped)
}

func TestLifecycleShutdownTracksReusedTaskIDsByExecution(t *testing.T) {
	backend := &lifecycleInstallBackend{accepted: []bool{true, true}}
	bus := NewEventBus()
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, bus)
	t.Cleanup(lifecycle.Stop)
	post := func(path, contentType string, body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	install := func(name string) {
		var upload bytes.Buffer
		form := multipart.NewWriter(&upload)
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(part, "archive")
		_ = form.Close()
		uploaded := post("/api/archive", form.FormDataContentType(), &upload)
		var handle struct {
			Path string `json:"path"`
		}
		if uploaded.Code != http.StatusOK || json.Unmarshal(uploaded.Body.Bytes(), &handle) != nil {
			t.Fatalf("upload status=%d body=%s", uploaded.Code, uploaded.Body)
		}
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "reused-task", LibraryID: "lib", ArchivePaths: []string{handle.Path}})
		command, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		if res := post("/api/command", "application/json", bytes.NewReader(command)); res.Code != http.StatusOK {
			t.Fatalf("install status=%d body=%s", res.Code, res.Body)
		}
	}
	install("first.zip")
	install("second.zip")
	backend.mu.Lock()
	firstExecution := "server-execution-0"
	secondExecution := "server-execution-1"
	firstClientExecution := backend.executions[0].ExecutionID
	secondClientExecution := backend.executions[1].ExecutionID
	backend.mu.Unlock()
	if firstExecution == secondExecution || firstExecution == "" || secondExecution == "" || firstExecution == firstClientExecution || secondExecution == secondClientExecution {
		t.Fatalf("server execution IDs are not unique: %q and %q", firstExecution, secondExecution)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "reused-task", LibraryID: "lib", ExecutionID: firstExecution, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	assertLifecycleStillWaiting(t, stopped, "completion of execution A cleared reused execution B")
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "reused-task", LibraryID: "lib", ExecutionID: secondExecution, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	waitLifecycleStop(t, stopped)
}

func assertLifecycleStillWaiting(t *testing.T, stopped <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-stopped:
		t.Fatal(message)
	case <-time.After(20 * time.Millisecond):
	}
}

func waitLifecycleStop(t *testing.T, stopped <-chan struct{}) {
	t.Helper()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("lifecycle did not stop after all executions completed")
	}
}

func TestLifecycleStopCanBeCalledAgainAfterCleanupPanics(t *testing.T) {
	lifecycle := newServerLifecycle(nil)
	lifecycle.stopEvent = func() { panic("cleanup failed") }

	panicked := make(chan struct{})
	go func() {
		defer func() {
			if recover() == nil {
				t.Error("expected cleanup panic")
			}
			close(panicked)
		}()
		lifecycle.Stop()
	}()
	select {
	case <-panicked:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return after cleanup panic")
	}

	stopped := make(chan struct{})
	go func() {
		lifecycle.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("repeated Stop hung after cleanup panic")
	}
}

func (b *blockingWorkspaceBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	close(b.started)
	<-b.resume
	return &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}, nil
}

func TestServerLifecycleStopsIntakeAndWaitsForInFlightCommand(t *testing.T) {
	backend := &blockingWorkspaceBackend{started: make(chan struct{}), resume: make(chan struct{})}
	mux := http.NewServeMux()
	lifecycle := RegisterHandlers(mux, backend, NewEventBus())
	request := func() *http.Request {
		body, _ := json.Marshal(map[string]any{"name": CommandGetLibraryWorkspace})
		req := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		return req
	}
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(httptest.NewRecorder(), request())
		close(done)
	}()
	<-backend.started
	stopped := make(chan struct{})
	go func() { lifecycle.Stop(); close(stopped) }()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a command was in flight")
	case <-time.After(20 * time.Millisecond):
	}
	close(backend.resume)
	<-done
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Stop did not finish after the in-flight command")
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request())
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("request after Stop status = %d, want 503", response.Code)
	}
}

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
