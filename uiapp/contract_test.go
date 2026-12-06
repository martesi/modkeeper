package uiapp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

type fakeBackend struct {
	Backend
	workspace         *models.LibraryWorkspace
	updated           models.BulkUpdateModsInput
	getErr            error
	deleteCalled      bool
	installedArchives []string
	installInput      models.InstallModArchivesInput
	installHook       func(models.InstallModArchivesInput)
	installErr        error
	installAccepted   *bool
	installExecutions []string
}

func (f *fakeBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return f.workspace, f.getErr
}

func (f *fakeBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	workspace := models.LibraryWorkspace{ServerEpoch: "fake-epoch", WorkspaceRevision: 1}
	if f.workspace != nil {
		workspace = *f.workspace
	}
	return &models.LibraryCheckpoint{Epoch: workspace.ServerEpoch, VersionedWorkspace: workspace}, f.getErr
}

func (f *fakeBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	f.updated = input
	return f.workspace, nil
}

func (f *fakeBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	f.deleteCalled = true
	return f.workspace, nil
}

func (f *fakeBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	f.installedArchives = append([]string(nil), input.ArchivePaths...)
	f.installInput = input
	if f.installHook != nil {
		f.installHook(input)
	}
	accepted := f.installErr == nil
	if f.installAccepted != nil {
		accepted = *f.installAccepted
	}
	executionID := ""
	if index := len(f.installedArchives) - 1; index >= 0 && index < len(f.installExecutions) {
		executionID = f.installExecutions[index]
	}
	return &models.OperationAccepted{Accepted: accepted, ExecutionID: executionID}, f.installErr
}

var _ Backend = (*fakeBackend)(nil)

func TestEventBusSubscribePublishOrder(t *testing.T) {
	bus := NewEventBus()
	subscription := bus.Subscribe()
	defer subscription.Close()

	first := models.TaskProgressEvent{TaskID: "one", Sequence: 1}
	second := models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "two"}
	if err := bus.PublishProgress(first); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishWorkspace(second); err != nil {
		t.Fatal(err)
	}
	gotFirst := <-subscription.Events()
	gotSecond := <-subscription.Events()
	if gotFirst.Kind != EventProgress || gotFirst.Sequence != 1 {
		t.Fatalf("first event = %#v", gotFirst)
	}
	if gotSecond.Kind != EventWorkspace || gotSecond.Sequence != 2 {
		t.Fatalf("second event = %#v", gotSecond)
	}
}

func TestEventBusFutureCursorIsMonotonicAndReplayIsBounded(t *testing.T) {
	bus := NewEventBus()
	future, next := bus.EventsAfter(5)
	if next != 5 || len(future) != 1 || future[0].Kind != EventReset {
		t.Fatalf("future cursor events=%#v next=%d, want reset and monotonic cursor", future, next)
	}
	var futureData struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(future[0].Data, &futureData); err != nil || futureData.Reason != "future_cursor" {
		t.Fatalf("future cursor reset=%s err=%v", future[0].Data, err)
	}
	for i := 0; i < 4100; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "bounded"}); err != nil {
			t.Fatal(err)
		}
	}
	events, next := bus.EventsAfter(0)
	if len(events) != 4097 || events[0].Kind != EventReset || events[1].Sequence != 5 || next != 4100 {
		t.Fatalf("bounded replay len=%d first=%#v next=%d", len(events), events[0], next)
	}
	var expiredData struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(events[0].Data, &expiredData); err != nil || expiredData.Reason != "replay_expired" {
		t.Fatalf("expired replay reset=%s err=%v", events[0].Data, err)
	}
}

func TestEventBusEpochAndOverflowSignal(t *testing.T) {
	first, second := NewEventBus(), NewEventBus()
	if first.Epoch() == second.Epoch() {
		t.Fatal("new event buses share an epoch")
	}
	sub := first.Subscribe()
	for i := 0; i < 64; i++ {
		if err := first.PublishProgress(models.TaskProgressEvent{TaskID: "queued"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "done"}); err != nil {
		t.Fatal(err)
	}
	event, open := <-sub.Events()
	if !open || event.Kind != EventReset {
		t.Fatalf("overflow notification = %#v, open=%v", event, open)
	}
	var reset struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(event.Data, &reset); err != nil || reset.Reason != "subscriber_overflow" {
		t.Fatalf("overflow reset=%s err=%v", event.Data, err)
	}
	if _, ok := <-sub.Events(); ok {
		t.Fatal("overflow subscriber was not disconnected")
	}
}

func TestAPIRejectsCrossOriginSimpleRequestsBeforeDispatch(t *testing.T) {
	b := &fakeBackend{}
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, NewEventBus())
	for _, path := range []string{"/api/command", "/api/archive"} {
		for _, mutate := range []func(*http.Request){
			func(r *http.Request) { r.Header.Del("X-Modkeeper-Request") },
			func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
			func(r *http.Request) { r.Header.Set("Origin", "https://attacker.invalid") },
			func(r *http.Request) { r.Host = "other.example" },
		} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"DeleteLibrary","input":{"libraryId":"lib"}}`))
			contentType := "application/json"
			if path == "/api/archive" {
				contentType = "multipart/form-data; boundary=unused"
			}
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("X-Modkeeper-Request", "1")
			req.Header.Set("Origin", "http://example.com")
			mutate(req)
			res := httptest.NewRecorder()
			mux.ServeHTTP(res, req)
			if res.Code != http.StatusForbidden {
				t.Fatalf("%s status = %d, want 403 for rejected header/origin", path, res.Code)
			}
		}
	}
	if b.deleteCalled {
		t.Fatal("DeleteLibrary invoked for a rejected cross-origin request")
	}
}

func TestAPICommandDispatchAndCodedError(t *testing.T) {
	workspace := &models.LibraryWorkspace{Libraries: []models.LibraryEntry{}}
	b := &fakeBackend{workspace: workspace}
	bus := NewEventBus()
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, bus)

	call := func(name string, input any) map[string]json.RawMessage {
		t.Helper()
		body, err := json.Marshal(map[string]any{"name": name, "input": input})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%s status = %d: %s", name, res.Code, res.Body.String())
		}
		var response map[string]json.RawMessage
		if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	response := call(CommandGetLibraryWorkspace, nil)
	var got models.LibraryWorkspace
	if err := json.Unmarshal(response["result"], &got); err != nil || len(got.Libraries) != 0 {
		t.Fatalf("GetLibraryWorkspace result = %s, err = %v", response["result"], err)
	}
	input := models.BulkUpdateModsInput{LibraryID: "lib", ModIDs: []string{"mod"}, Action: models.BulkActionEnable}
	call(CommandBulkUpdateMods, input)
	if b.updated.LibraryID != input.LibraryID || len(b.updated.ModIDs) != 1 || b.updated.ModIDs[0] != "mod" {
		t.Fatalf("BulkUpdateMods input = %#v", b.updated)
	}

	b.getErr = models.Fail(models.LibraryBusy, "try later")
	errResponse := call(CommandGetLibraryWorkspace, nil)
	var coded struct {
		Message string `json:"error"`
		Code    string `json:"errorCode"`
		Data    any    `json:"errorData"`
	}
	if err := json.Unmarshal(mustJSON(t, errResponse), &coded); err != nil || coded.Message != "LibraryBusy: try later" || coded.Code != "LibraryBusy" || coded.Data != "try later" {
		t.Fatalf("coded error = %#v, decode err = %v", coded, err)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBackendErrorPreservesStructuredDataAndTransportFailures(t *testing.T) {
	structured := backendError("InvalidLibrary: [root reason]", "InvalidLibrary", json.RawMessage(`[`+`"root","reason"`+`]`))
	var coded *models.Error
	if !errors.As(structured, &coded) || coded.Code != models.InvalidLibrary {
		t.Fatalf("typed error = %#v", structured)
	}
	var fields []string
	data, _ := json.Marshal(coded.Data)
	_ = json.Unmarshal(data, &fields)
	if len(fields) != 2 || fields[0] != "root" || fields[1] != "reason" || structured.Error() == "" {
		t.Fatalf("structured data=%v message=%q", fields, structured)
	}
	transport := backendError("connection refused", "", nil)
	if errors.As(transport, &coded) || transport.Error() != "connection refused" {
		t.Fatalf("transport error reconstructed as %T: %v", transport, transport)
	}
}

func TestRootScreenBackendReconcilesTaskAdmission(t *testing.T) {
	for _, tc := range []struct {
		name        string
		accepted    *bool
		err         error
		wantCount   int
		wantUnknown bool
	}{
		{name: "rejected", accepted: boolPointer(false)},
		{name: "ambiguous error", err: errors.New("connection lost"), wantCount: 1, wantUnknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeBackend{installAccepted: tc.accepted, installErr: tc.err}
			state := NewSessionState()
			wrapped := &rootScreenBackend{Backend: backend, state: state}
			_, err := wrapped.InstallModArchives(models.InstallModArchivesInput{TaskID: "admission", LibraryID: "lib"})
			if tc.err != nil && err == nil {
				t.Fatal("expected submission error")
			}
			attempts := state.TaskAttempts()
			if len(attempts) != tc.wantCount {
				t.Fatalf("attempt count=%d, want %d: %+v", len(attempts), tc.wantCount, attempts)
			}
			if tc.wantUnknown && !attempts[0].Unknown {
				t.Fatalf("ambiguous attempt not marked unknown: %+v", attempts[0])
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }

func TestAPIEventPollingSequence(t *testing.T) {
	bus := NewEventBus()
	mux := http.NewServeMux()
	RegisterHandlers(mux, &fakeBackend{}, bus)
	if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: "b"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/events?after=0", nil)
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	var response struct {
		Events []struct {
			Kind   string          `json:"kind"`
			Data   json.RawMessage `json:"data"`
			Cursor uint64          `json:"cursor"`
		} `json:"events"`
		Next uint64 `json:"next"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Events) != 2 || response.Next != 2 {
		t.Fatalf("event poll = %s", res.Body.String())
	}
	if response.Events[0].Kind != EventProgress || response.Events[1].Kind != EventWorkspace {
		t.Fatalf("event order = %#v", response.Events)
	}
	if response.Events[0].Cursor != 1 || response.Events[1].Cursor != 2 {
		t.Fatalf("event cursors = %d, %d; want 1, 2", response.Events[0].Cursor, response.Events[1].Cursor)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/events?after=2", nil)
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Events) != 0 || response.Next != 2 {
		t.Fatalf("empty event poll = %s", res.Body.String())
	}
}

func TestAPIExpiredEventResponseIncludesMissingRangeAndCursors(t *testing.T) {
	bus := NewEventBus()
	for i := 0; i < maxReplayEvents+2; i++ {
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: "bounded"}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	RegisterHandlers(mux, &fakeBackend{}, bus)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/events?after=0", nil))
	var result struct {
		Events []struct {
			Cursor uint64 `json:"cursor"`
		} `json:"events"`
		MissingRange *MissingRange `json:"missingRange"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.MissingRange == nil || result.MissingRange.From != 1 || result.MissingRange.To != 2 {
		t.Fatalf("missing range = %#v", result.MissingRange)
	}
	if len(result.Events) < 2 || result.Events[0].Cursor != 2 || result.Events[len(result.Events)-1].Cursor != maxReplayEvents+2 {
		t.Fatalf("event cursors not preserved in response: first=%d last=%d count=%d", result.Events[0].Cursor, result.Events[len(result.Events)-1].Cursor, len(result.Events))
	}
}

func TestAPICheckpointReturnsVersionedWorkspace(t *testing.T) {
	workspace := &models.LibraryWorkspace{ServerEpoch: "checkpoint-epoch", WorkspaceRevision: 8}
	mux := http.NewServeMux()
	RegisterHandlers(mux, &fakeBackend{workspace: workspace}, NewEventBus())
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/checkpoint", nil))
	var result struct {
		Result models.LibraryCheckpoint `json:"result"`
		Error  string                   `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || result.Error != "" || result.Result.Epoch != workspace.ServerEpoch || result.Result.VersionedWorkspace.WorkspaceRevision != workspace.WorkspaceRevision {
		t.Fatalf("checkpoint response status=%d body=%s", response.Code, response.Body)
	}
}

func TestRealBackendCheckpointUsesReplayCursorAcrossTaskCapture(t *testing.T) {
	env := testenv.New(t)
	app := backend.NewAppAt(filepath.Join(env.Root, "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	workspace, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot})
	if err != nil {
		t.Fatal(err)
	}
	libraryID := *workspace.ActiveLibraryID
	bus := NewEventBus()
	startedNormalize := make(chan struct{}, 1)
	continueNormalize := make(chan struct{})
	var gateNormalize bool
	app.Library.SetEventSenders(func(event models.TaskProgressEvent) error {
		if err := bus.PublishProgress(event); err != nil {
			return err
		}
		if gateNormalize && event.Stage == models.TaskStageCacheNormalize {
			startedNormalize <- struct{}{}
			<-continueNormalize
		}
		return nil
	}, bus.PublishWorkspace)
	api := http.NewServeMux()
	apiBackend := &checkpointCursorTestBackend{Backend: NewDesktopBackend(app, bus), app: app}
	RegisterHandlers(api, apiBackend, bus)

	completed, err := app.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: "complete", LibraryID: libraryID})
	if err != nil {
		t.Fatal(err)
	}
	app.Library.Wait()
	if completed.AdmissionCursor == 0 || bus.Cursor() <= completed.AdmissionCursor {
		t.Fatalf("expected multiple journal events beyond admission cursor: receipt=%+v journal=%d", completed, bus.Cursor())
	}
	checkpoint := getAPICheckpoint(t, api)
	if checkpoint.AfterCursor != bus.Cursor() {
		t.Fatalf("completed checkpoint cursor=%d, want replay journal cursor %d", checkpoint.AfterCursor, bus.Cursor())
	}

	gateNormalize = true
	activeAccepted := make(chan error, 1)
	go func() {
		_, err := app.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: "active", LibraryID: libraryID})
		activeAccepted <- err
	}()
	<-startedNormalize
	sampled, resumeCapture := make(chan struct{}), make(chan struct{})
	apiBackend.sampled, apiBackend.resume = sampled, resumeCapture
	checkpointResult := make(chan *models.LibraryCheckpoint, 1)
	go func() { checkpointResult <- getAPICheckpoint(t, api) }()
	<-sampled
	sampledCursor := bus.Cursor()
	admissionCursor, err := app.Library.Registry.AdmitTask("between-cursors", libraryID, func() {}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.PublishProgress(models.TaskProgressEvent{
		TaskID: "between-cursors", LibraryID: libraryID, AdmissionCursor: admissionCursor,
		ServerEpoch: app.Library.Registry.ServerEpoch(), Operation: models.TaskOperationCacheRebuild,
		Kind: models.TaskProgressStarted, Stage: models.TaskStageTaskStarted,
	}); err != nil {
		t.Fatal(err)
	}
	app.Library.Registry.FinishTaskID("between-cursors")
	close(continueNormalize)
	if err := <-activeAccepted; err != nil {
		t.Fatal(err)
	}
	app.Library.Wait()
	close(resumeCapture)
	checkpoint = <-checkpointResult
	if checkpoint.AfterCursor != sampledCursor {
		t.Fatalf("checkpoint cursor=%d, want cursor sampled before capture %d", checkpoint.AfterCursor, sampledCursor)
	}
	events, _ := bus.EventsAfter(checkpoint.AfterCursor)
	foundTerminal := false
	foundAdmissionBetweenCursors := false
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil {
			if progress.TaskID == "active" && progress.Stage == models.TaskStageTaskCompleted {
				foundTerminal = true
			}
			if progress.TaskID == "between-cursors" && progress.AdmissionCursor == admissionCursor && progress.Stage == models.TaskStageTaskStarted {
				foundAdmissionBetweenCursors = true
			}
		}
	}
	if !foundTerminal {
		t.Fatal("replay after checkpoint cursor missed the task admitted during workspace capture")
	}
	if !foundAdmissionBetweenCursors {
		t.Fatal("replay after checkpoint cursor missed task admitted after cursor sampling")
	}
}

type checkpointCursorTestBackend struct {
	Backend
	app     *backend.App
	sampled chan struct{}
	resume  chan struct{}
}

func (b *checkpointCursorTestBackend) GetCheckpointAtCursor(cursor uint64) (*models.LibraryCheckpoint, error) {
	if b.sampled != nil {
		close(b.sampled)
		<-b.resume
	}
	return b.app.GetCheckpointAtCursor(cursor)
}

func getAPICheckpoint(t *testing.T, handler http.Handler) *models.LibraryCheckpoint {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/checkpoint", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("checkpoint status=%d body=%s", response.Code, response.Body)
	}
	var wire struct {
		Result models.LibraryCheckpoint `json:"result"`
		Error  string                   `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Error != "" {
		t.Fatal(wire.Error)
	}
	return &wire.Result
}

func TestAPIArchiveUploadRoundTrip(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHandlers(mux, &fakeBackend{}, NewEventBus())
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "mod.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "archive contents"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/archive", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Modkeeper-Request", "1")
	req.Header.Set("Origin", "http://example.com")
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("archive status = %d: %s", res.Code, res.Body.String())
	}
	var response struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Path == "" || strings.ContainsAny(response.Path, `/\\`) {
		t.Fatalf("upload response did not return an opaque handle: %q", response.Path)
	}
}

func TestAPIUploadHandleStaysPinnedUntilCompletion(t *testing.T) {
	b := &fakeBackend{}
	bus := NewEventBus()
	archiveAvailableDuringBackendCall := false
	workspaceEventDidNotRelease := false
	b.installHook = func(input models.InstallModArchivesInput) {
		if input.ExecutionID == "" || input.ExecutionID == "client-value" {
			t.Errorf("server did not replace the client execution ID: %q", input.ExecutionID)
		}
		if len(input.ArchivePaths) == 1 {
			_, err := os.Stat(input.ArchivePaths[0])
			archiveAvailableDuringBackendCall = err == nil
		}
		if err := bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: input.TaskID, LibraryID: input.LibraryID}); err != nil {
			t.Error(err)
		}
		if len(input.ArchivePaths) == 1 {
			_, err := os.Stat(input.ArchivePaths[0])
			workspaceEventDidNotRelease = err == nil
		}
		if err := bus.PublishProgress(models.TaskProgressEvent{TaskID: input.TaskID, LibraryID: input.LibraryID, ExecutionID: input.ExecutionID, Operation: models.TaskOperationInstall, Kind: models.TaskProgressCompleted, Stage: models.TaskStageTaskCompleted}); err != nil {
			t.Error(err)
		}
	}
	mux := http.NewServeMux()
	RegisterHandlers(mux, b, bus)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "original-name.zip")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "archive")
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/archive", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("X-Modkeeper-Request", "1")
	req.Header.Set("Origin", "http://example.com")
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("upload status=%d: %s", res.Code, res.Body.String())
	}
	var uploaded struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: "task-upload", LibraryID: "lib", ExecutionID: "client-value", ArchivePaths: []string{uploaded.Path}})
	command, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
	install := httptest.NewRequest(http.MethodPost, "/api/command", bytes.NewReader(command))
	install.Header.Set("Content-Type", "application/json")
	install.Header.Set("X-Modkeeper-Request", "1")
	install.Header.Set("Origin", "http://example.com")
	installed := httptest.NewRecorder()
	mux.ServeHTTP(installed, install)
	if installed.Code != http.StatusOK {
		t.Fatalf("install status=%d: %s", installed.Code, installed.Body.String())
	}
	if len(b.installedArchives) != 1 {
		t.Fatalf("backend archive paths=%v", b.installedArchives)
	}
	archivePath := b.installedArchives[0]
	if !archiveAvailableDuringBackendCall {
		t.Fatal("archive was not pinned before task admission")
	}
	if !workspaceEventDidNotRelease {
		t.Fatal("workspace completion released an upload before terminal install progress")
	}
	waitForUploadRemoval(t, archivePath)
	events := httptest.NewRequest(http.MethodGet, "/api/events?after=0", nil)
	eventsResponse := httptest.NewRecorder()
	mux.ServeHTTP(eventsResponse, events)
	waitForUploadRemoval(t, archivePath)
}
