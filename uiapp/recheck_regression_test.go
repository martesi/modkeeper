package uiapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestConcurrentOverflowAndCompletionNeverBlocksPublisher(t *testing.T) {
	old := runtime.GOMAXPROCS(4)
	defer runtime.GOMAXPROCS(old)
	for attempt := 0; attempt < 500; attempt++ {
		bus := NewEventBus()
		sub := bus.Subscribe()
		for i := 0; i < 64; i++ {
			_ = bus.PublishProgress(models.TaskProgressEvent{TaskID: "queued"})
		}
		started := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			close(started)
			done <- bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "done"})
		}()
		<-started
		for {
			select {
			case _, open := <-sub.Events():
				if !open {
					goto next
				}
			default:
				goto next
			}
		}
	next:
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatalf("publisher deadlocked on attempt %d", attempt)
		}
	}
}

func TestCompletionReleasesUploadWithoutPolling(t *testing.T) {
	b := &fakeBackend{installExecutions: []string{"server-execution-one"}}
	bus := NewEventBus()
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, bus)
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
		if res.Code != http.StatusOK {
			t.Fatalf("upload %s: %d %s", name, res.Code, res.Body.String())
		}
		var result struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Path
	}
	install := func(handle string) string {
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "reused-task", LibraryID: "lib", ArchivePaths: []string{handle}})
		body, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		res := post("/api/command", "application/json", bytes.NewReader(body))
		if res.Code != http.StatusOK {
			t.Fatalf("install: %d %s", res.Code, res.Body.String())
		}
		return b.installedArchives[len(b.installedArchives)-1]
	}
	firstPath := install(upload("one.zip"))
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "reused-task", LibraryID: "lib", ExecutionID: "server-execution-one", Operation: models.TaskOperationInstall, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	waitForUploadRemoval(t, firstPath)
}

func TestOldCompletionReplayCannotReleaseReusedTaskUpload(t *testing.T) {
	b := &fakeBackend{installExecutions: []string{"server-execution-one", "server-execution-two"}}
	bus := NewEventBus()
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, bus)
	upload := func(name string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", name)
		_, _ = io.WriteString(part, "archive")
		_ = form.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/archive", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		var result struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &result)
		return result.Path
	}
	install := func(handle string) string {
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "reused-task", LibraryID: "lib", ArchivePaths: []string{handle}})
		body, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		req := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatal(res.Body)
		}
		return b.installedArchives[len(b.installedArchives)-1]
	}
	_ = install(upload("one.zip"))
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "reused-task", LibraryID: "lib", ExecutionID: "server-execution-one", Operation: models.TaskOperationInstall, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
		t.Fatal(err)
	}
	secondPath := install(upload("two.zip"))
	// Replaying the already-published completion is observational only. It must
	// not release a later instance that happens to reuse the task ID.
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/events?after=0", nil))
	if _, err := os.Stat(secondPath); err != nil {
		t.Fatalf("old completion replay removed reused task upload: %v", err)
	}
}

func TestUploadReleaseOnAdmissionFailureAndTerminalCancellationWithoutSubscribers(t *testing.T) {
	b := &fakeBackend{}
	bus := NewEventBus()
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, bus)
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
		part, _ := form.CreateFormFile("file", name)
		_, _ = io.WriteString(part, "archive")
		_ = form.Close()
		res := post("/api/archive", form.FormDataContentType(), &body)
		var result struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(res.Body.Bytes(), &result)
		return result.Path
	}
	install := func(taskID, handle string) {
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: taskID, LibraryID: "lib", ArchivePaths: []string{handle}})
		body, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		_ = post("/api/command", "application/json", bytes.NewReader(body))
	}
	firstHandle := upload("cancelled.zip")
	b.installErr = errors.New("admission failed")
	install("cancelled", firstHandle)
	firstPath := b.installedArchives[0]
	if _, err := os.Stat(firstPath); err != nil {
		t.Fatalf("failed admission removed retryable upload: %v", err)
	}
	accepted := false
	b.installErr = nil
	b.installAccepted = &accepted
	falseHandle := upload("not-accepted.zip")
	install("not-accepted", falseHandle)
	falsePath := b.installedArchives[len(b.installedArchives)-1]
	if _, err := os.Stat(falsePath); err != nil {
		t.Fatalf("Accepted:false consumed the upload: %v", err)
	}
	b.installAccepted = nil
	install("not-accepted", falseHandle)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "not-accepted", LibraryID: "lib", ExecutionID: b.installInput.ExecutionID, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCompleted, Kind: models.TaskProgressCompleted}); err != nil {
		t.Fatal(err)
	}
	waitForUploadRemoval(t, falsePath)
	b.installErr = nil
	install("cancelled", firstHandle)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "cancelled", LibraryID: "lib", ExecutionID: b.installInput.ExecutionID, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskCancelled}); err != nil {
		t.Fatal(err)
	}
	waitForUploadRemoval(t, firstPath)
	failedHandle := upload("failed.zip")
	install("failed", failedHandle)
	failedPath := b.installedArchives[len(b.installedArchives)-1]
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "failed", LibraryID: "lib", ExecutionID: b.installInput.ExecutionID, Operation: models.TaskOperationInstall, Stage: models.TaskStageTaskFailed}); err != nil {
		t.Fatal(err)
	}
	waitForUploadRemoval(t, failedPath)
}

func TestUploadStorageLeasesProtectAnotherLiveServer(t *testing.T) {
	first := newUploadStore()
	t.Cleanup(first.Close)
	handle, err := first.Save("keep.zip", strings.NewReader("archive"))
	if err != nil {
		t.Fatal(err)
	}
	path, _, ok := first.Pin(handle, "live-task", "instance-1")
	if !ok {
		t.Fatal("pin failed")
	}
	stale := time.Now().Add(-leaseLifetime - time.Minute)
	if err := os.Chtimes(first.lease, stale, stale); err != nil {
		t.Fatal(err)
	}
	second := newUploadStore()
	t.Cleanup(second.Close)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("second server removed live upload: %v", err)
	}
}

func TestWrappedCodedErrorWireRoundTripRetainsContext(t *testing.T) {
	want := "loading workspace failed: InvalidLibrary: [root reason]"
	b := &fakeBackend{getErr: fmt.Errorf("loading workspace failed: %w", models.Fail(models.InvalidLibrary, "root", "reason"))}
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, NewEventBus())
	req := httptest.NewRequest(http.MethodPost, "/api/command", strings.NewReader(`{"name":"GetLibraryWorkspace"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Modkeeper-Request", "1")
	req.Header.Set("Origin", "http://example.com")
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	_, got := decodeAPIResponse(strings.NewReader(res.Body.String()))
	if got == nil {
		t.Fatal("coded API response decoded without an error")
	}
	var coded *models.Error
	if got.Error() != want || !errors.As(got, &coded) || coded.Code != models.InvalidLibrary {
		t.Fatalf("wire error=%q coded=%#v", got, coded)
	}
	var fields []string
	data, _ := json.Marshal(coded.Data)
	_ = json.Unmarshal(data, &fields)
	if len(fields) != 2 || fields[0] != "root" || fields[1] != "reason" {
		t.Fatalf("coded fields=%v", fields)
	}
}
