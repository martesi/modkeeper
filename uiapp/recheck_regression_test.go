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
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/library"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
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

type warningGateBackend struct {
	Backend
	entered chan struct{}
	second  chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
	once    sync.Once
}

func (b *warningGateBackend) unblock() { b.once.Do(func() { close(b.release) }) }

func (b *warningGateBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.GetLibraryWorkspace()
	b.mu.Lock()
	b.calls++
	first := b.calls == 1
	second := b.calls == 2
	b.mu.Unlock()
	if first {
		close(b.entered)
		<-b.release
	} else if second {
		close(b.second)
	}
	return workspace, err
}

func TestConcurrentRealBackendSessionsBothReceiveStartupWarning(t *testing.T) {
	env := testenv.New(t)
	app := backend.NewAppAt(filepath.Join(env.Root, "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(env.Root, "active")
	if _, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &active}); err != nil {
		t.Fatal(err)
	}
	brokenRoot := filepath.Join(env.Root, "broken")
	broken, err := library.Create(env.GameRoot, brokenRoot, "Broken")
	if err != nil {
		t.Fatal(err)
	}
	app.Library.Store.Config.UpsertLibrary(config.KnownLibrary{ID: broken.DTO().ID, LibraryRoot: brokenRoot})
	if err := app.Library.Store.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken.BackupsDir, "Broken.install.pending"), []byte("pending\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ActivateLibrary(models.ActivateLibraryInput{LibraryID: broken.DTO().ID}); err == nil {
		t.Fatal("invalid recovery marker accepted")
	}
	bus := NewEventBus()
	gate := &warningGateBackend{Backend: NewDesktopBackend(app, bus), entered: make(chan struct{}), second: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(gate.unblock)
	mux := http.NewServeMux()
	RegisterHandlers(mux, gate, bus)
	request := func(body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/command", body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- request(strings.NewReader(`{"name":"GetLibraryWorkspace"}`)) }()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first workspace request did not reach backend")
	}
	secondBodyRead := make(chan struct{})
	secondBodyStarted := make(chan uint64, 1)
	secondBody := &warningRequestBody{Reader: strings.NewReader(`{"name":"GetLibraryWorkspace"}`), read: secondBodyRead, started: secondBodyStarted}
	second := make(chan *httptest.ResponseRecorder, 1)
	go func() { second <- request(secondBody) }()
	var secondGoroutine uint64
	select {
	case <-secondBodyRead:
		secondGoroutine = <-secondBodyStarted
	case <-time.After(5 * time.Second):
		gate.unblock()
		t.Fatal("second workspace request did not reach command dispatch")
	}
	if err := waitForWarningLock(secondGoroutine, gate.second, 5*time.Second); err != nil {
		gate.unblock()
		t.Fatal(err)
	}
	gate.unblock()
	var firstResponse, secondResponse *httptest.ResponseRecorder
	select {
	case firstResponse = <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first workspace request did not finish after release")
	}
	select {
	case secondResponse = <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("second workspace request deadlocked after first release")
	}
	warning := func(res *httptest.ResponseRecorder) *string {
		var value struct {
			Result struct {
				ConfigWarning *string `json:"configWarning"`
			} `json:"result"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		return value.Result.ConfigWarning
	}
	if warning(firstResponse) == nil || warning(secondResponse) == nil {
		t.Fatalf("concurrent sessions missed warning: first=%s second=%s", firstResponse.Body, secondResponse.Body)
	}
}

type warningRequestBody struct {
	io.Reader
	read    chan struct{}
	started chan uint64
	once    sync.Once
}

func (b *warningRequestBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 || err == io.EOF {
		b.once.Do(func() {
			b.started <- currentGoroutineID()
			close(b.read)
		})
	}
	return n, err
}

func currentGoroutineID() uint64 {
	var stack [64]byte
	n := runtime.Stack(stack[:], false)
	var id uint64
	_, _ = fmt.Sscanf(string(stack[:n]), "goroutine %d ", &id)
	return id
}

func waitForWarningLock(goroutine uint64, backendCall <-chan struct{}, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	stack := make([]byte, 1<<20)
	header := fmt.Sprintf("goroutine %d ", goroutine)
	for time.Now().Before(deadline) {
		select {
		case <-backendCall:
			return fmt.Errorf("second workspace request reached the backend before the first released the warning lock")
		default:
		}
		n := runtime.Stack(stack, true)
		for _, goroutineStack := range strings.Split(string(stack[:n]), "\n\n") {
			if strings.HasPrefix(goroutineStack, header) && strings.Contains(goroutineStack, "sync.(*Mutex).Lock") {
				return nil
			}
		}
		runtime.Gosched()
	}
	return fmt.Errorf("second request was not observed waiting at the startup-warning lock")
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
