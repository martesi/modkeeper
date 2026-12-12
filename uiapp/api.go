package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/martes/modkeeper/backend/models"
)

type apiResponse struct {
	Result    json.RawMessage `json:"result"`
	Error     string          `json:"error"`
	ErrorCode string          `json:"errorCode,omitempty"`
	ErrorData any             `json:"errorData,omitempty"`
}

type apiEvent struct {
	Kind   string          `json:"kind"`
	Data   json.RawMessage `json:"data"`
	Cursor uint64          `json:"cursor"`
}

type checkpointCursorBackend interface {
	GetCheckpointAtCursor(uint64) (*models.LibraryCheckpoint, error)
}

func checkpointAtCursor(b Backend, cursor uint64) (*models.LibraryCheckpoint, error) {
	if backend, ok := b.(checkpointCursorBackend); ok {
		return backend.GetCheckpointAtCursor(cursor)
	}
	return b.GetCheckpoint()
}

func validMutationRequest(r *http.Request, mediaType string) bool {
	if r.Header.Get("X-Modkeeper-Request") != "1" {
		return false
	}
	actual, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(actual, mediaType) {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	wantScheme := "http"
	if r.TLS != nil {
		wantScheme = "https"
	}
	return strings.EqualFold(parsed.Scheme, wantScheme)
}

// RegisterHandlers mounts the browser API. Archive uploads are placed in a
// process-owned temporary directory and are not stored beside user files.
// ServerLifecycle owns HTTP intake and temporary upload resources registered by
// RegisterHandlers. Stop rejects new requests, drains requests and accepted
// background tasks, then closes the upload store.
type ServerLifecycle struct {
	mu        sync.Mutex
	cond      *sync.Cond
	stopping  bool
	requests  sync.WaitGroup
	pending   map[string]*lifecycleExecution
	uploads   *uploadStore
	stopOnce  sync.Once
	stopDone  chan struct{}
	stopEvent func()
	waitTasks func()
}

type lifecycleExecution struct {
	admissionKnown bool
	accepted       bool
	terminal       bool
}

func newServerLifecycle(uploads *uploadStore) *ServerLifecycle {
	lifecycle := &ServerLifecycle{pending: make(map[string]*lifecycleExecution), uploads: uploads, stopDone: make(chan struct{})}
	lifecycle.cond = sync.NewCond(&lifecycle.mu)
	return lifecycle
}

func (l *ServerLifecycle) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		if l.stopping {
			l.mu.Unlock()
			writeAPIError(w, http.StatusServiceUnavailable, "server is shutting down")
			return
		}
		l.requests.Add(1)
		l.mu.Unlock()
		defer l.requests.Done()
		next.ServeHTTP(w, r)
	})
}

// Stop stops intake and waits for accepted work before releasing upload files.
// It is safe to call more than once.
func (l *ServerLifecycle) Stop() {
	l.stopOnce.Do(func() {
		defer close(l.stopDone)
		l.mu.Lock()
		l.stopping = true
		l.mu.Unlock()
		l.requests.Wait()
		if l.waitTasks != nil {
			l.waitTasks()
		} else {
			l.mu.Lock()
			for len(l.pending) != 0 {
				l.cond.Wait()
			}
			l.mu.Unlock()
		}
		if l.stopEvent != nil {
			l.stopEvent()
		}
		l.uploads.Close()
	})
	<-l.stopDone
}

func RegisterHandlers(mux *http.ServeMux, b Backend, bus *EventBus) *ServerLifecycle {
	return RegisterHandlersWithTaskWait(mux, b, bus, nil)
}

// RegisterHandlersWithTaskWait uses the backend drain after HTTP intake closes
// when available. Terminal events alone do not prove task lifetime: an accepted
// receipt can be replayed after completion, and a live task may still be cleaning up.
func RegisterHandlersWithTaskWait(mux *http.ServeMux, b Backend, bus *EventBus, waitTasks func()) *ServerLifecycle {
	return registerHandlers(mux, b, bus, waitTasks, true)
}

// RegisterWebHandlers registers the browser API without the legacy archive upload endpoint.
func RegisterWebHandlers(mux *http.ServeMux, b Backend, bus *EventBus, waitTasks func()) *ServerLifecycle {
	return registerHandlers(mux, b, bus, waitTasks, false)
}

func registerHandlers(mux *http.ServeMux, b Backend, bus *EventBus, waitTasks func(), allowArchiveUpload bool) *ServerLifecycle {
	if checkpoint, err := checkpointAtCursor(b, bus.Cursor()); err == nil && checkpoint != nil && checkpoint.Epoch != "" && checkpoint.VersionedWorkspace.ServerEpoch == checkpoint.Epoch {
		bus.setEpoch(checkpoint.Epoch)
	}
	uploads := newUploadStore()
	lifecycle := newServerLifecycle(uploads)
	owners := newArchiveOwners(uploads)
	lifecycle.waitTasks = waitTasks
	var warningMu sync.Mutex
	var startupWarning *string
	deliveredWarning := make(map[string]bool)
	lifecycle.stopEvent = bus.Observe(func(event Event) {
		if waitTasks == nil && event.Kind == EventProgress {
			var progress models.TaskProgressEvent
			if json.Unmarshal(event.Data, &progress) == nil && (progress.Stage == models.TaskStageTaskCompleted || progress.Stage == models.TaskStageTaskPartialFailure || progress.Stage == models.TaskStageTaskFailed || progress.Stage == models.TaskStageTaskCancelled) {
				lifecycle.executionTerminal(progress.ExecutionID)
			}
		}
		if event.Kind == EventProgress {
			var value models.TaskProgressEvent
			if json.Unmarshal(event.Data, &value) == nil && value.Operation == models.TaskOperationInstall && (value.Stage == models.TaskStageTaskCompleted || value.Stage == models.TaskStageTaskPartialFailure || value.Stage == models.TaskStageTaskFailed || value.Stage == models.TaskStageTaskCancelled) {
				owners.Terminal(value)
			}
		}
	})

	commandHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !validMutationRequest(r, "application/json") {
			writeAPIError(w, http.StatusForbidden, "request origin or headers rejected")
			return
		}
		var request struct {
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&request); err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		sessionCookie, _ := r.Cookie("modkeeper-session")
		session := ""
		if sessionCookie == nil {
			session, _ = randomToken()
			http.SetCookie(w, &http.Cookie{Name: "modkeeper-session", Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else {
			session = sessionCookie.Value
		}
		var archiveAdmission *models.InstallModArchivesInput
		if request.Name == CommandInstallModArchives {
			var in models.InstallModArchivesInput
			if err := json.Unmarshal(request.Input, &in); err == nil {
				instance, tokenErr := randomToken()
				if tokenErr != nil {
					writeAPIError(w, http.StatusInternalServerError, tokenErr.Error())
					return
				}
				in.ExecutionID = instance // Client-supplied IDs are never trusted.
				paths, ok := uploads.Reserve(in.ArchivePaths, in.TaskID, instance)
				if !ok {
					writeAPIError(w, http.StatusBadRequest, "unknown, expired, duplicate, or owned archive upload")
					return
				}
				in.ArchivePaths = paths
				request.Input, _ = json.Marshal(in)
				owners.Begin(in.ExecutionID, in.TaskID, in.LibraryID)
				archiveAdmission = &in
			}
		}
		var result json.RawMessage
		var err error
		if request.Name == CommandGetLibraryWorkspace {
			warningMu.Lock()
		}
		if waitTasks == nil && archiveAdmission != nil {
			lifecycle.trackExecution(archiveAdmission.ExecutionID)
		}
		// Capture the replay-journal boundary before dispatch. The admission
		// receipt has a separate task-admission cursor, not an event sequence.
		eventCursor := bus.Cursor()
		if request.Name == CommandGetCheckpoint {
			var checkpoint *models.LibraryCheckpoint
			checkpoint, err = checkpointAtCursor(b, eventCursor)
			if err == nil {
				result, err = json.Marshal(checkpoint)
			}
		} else {
			dispatch := b
			if scoped, ok := b.(interface{ forHTTPRequest(context.Context) Backend }); ok {
				dispatch = scoped.forHTTPRequest(r.Context())
			}
			result, err = dispatchCommand(r.Context(), dispatch, request.Name, request.Input)
			switch request.Name {
			case CommandHomeDirectory, CommandListDirectory, commandListHostImportDirectory:
				if r.Context().Err() != nil {
					return
				}
			}
		}
		if request.Name == CommandGetLibraryWorkspace {
			var workspace models.LibraryWorkspace
			if json.Unmarshal(result, &workspace) == nil {
				if startupWarning == nil && workspace.ConfigWarning != nil {
					value := *workspace.ConfigWarning
					startupWarning = &value
				}
				if startupWarning != nil && !deliveredWarning[session] {
					value := *startupWarning
					workspace.ConfigWarning = &value
					deliveredWarning[session] = true
					result, _ = json.Marshal(workspace)
				}
			}
			warningMu.Unlock()
		}
		admissionExecutionID := ""
		if waitTasks == nil && archiveAdmission == nil && err == nil && isLongRunningCommand(request.Name) {
			var receipt models.OperationAccepted
			if json.Unmarshal(result, &receipt) == nil && receipt.Accepted {
				lifecycle.trackAcceptedExecution(receipt, bus, eventCursor)
			}
		}
		if archiveAdmission != nil && err == nil {
			var receipt models.OperationAccepted
			if json.Unmarshal(result, &receipt) == nil && receipt.Accepted && receipt.ExecutionID != "" {
				admissionExecutionID = receipt.ExecutionID
				owners.Adopt(archiveAdmission.ExecutionID, receipt, bus, eventCursor)
				if waitTasks == nil {
					lifecycle.adoptExecution(archiveAdmission.ExecutionID, receipt, bus, eventCursor)
				}
			}
		}
		response := apiResponse{Result: result}
		if archiveAdmission != nil {
			if admissionExecutionID == "" {
				admissionExecutionID = archiveAdmission.ExecutionID
			}
			accepted := false
			if err == nil {
				var value models.OperationAccepted
				accepted = json.Unmarshal(result, &value) == nil && value.Accepted
			}
			owners.Admission(admissionExecutionID, accepted)
			if waitTasks == nil {
				lifecycle.executionAdmission(admissionExecutionID, accepted)
			}
		}
		if err != nil {
			response.Error = err.Error()
			var coded *models.Error
			if errors.As(err, &coded) {
				response.ErrorCode, response.ErrorData = coded.Code, coded.Data
			}
		}
		writeJSON(w, http.StatusOK, response)
	})
	mux.Handle("/api/command", lifecycle.handler(commandHandler))

	mux.Handle("/api/events", lifecycle.handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		after := uint64(0)
		if raw := r.URL.Query().Get("after"); raw != "" {
			parsed, err := strconv.ParseUint(raw, 10, 64)
			if err != nil {
				writeAPIError(w, http.StatusBadRequest, "invalid event cursor")
				return
			}
			after = parsed
		}
		events, next := bus.EventsAfter(after)
		missing := bus.MissingRangeAfter(after)
		response := struct {
			Events       []apiEvent    `json:"events"`
			Next         uint64        `json:"next"`
			Epoch        string        `json:"epoch"`
			MissingRange *MissingRange `json:"missingRange"`
		}{Events: make([]apiEvent, 0, len(events)), Next: next, Epoch: bus.Epoch(), MissingRange: missing}
		for _, event := range events {
			cursor := event.Cursor
			if cursor == 0 {
				cursor = event.Sequence
			}
			response.Events = append(response.Events, apiEvent{Kind: event.Kind, Data: event.Data, Cursor: cursor})
		}
		writeJSON(w, http.StatusOK, response)
	})))

	mux.Handle("/api/checkpoint", lifecycle.handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		cursor := bus.Cursor()
		checkpoint, err := checkpointAtCursor(b, cursor)
		if err != nil {
			writeJSON(w, http.StatusOK, apiResponse{Error: err.Error()})
			return
		}
		data, err := json.Marshal(checkpoint)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, apiResponse{Result: data})
	})))

	if allowArchiveUpload {
		registerArchiveDispatch(mux, uploads, lifecycle)
	}
	return lifecycle
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, apiResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil && !errors.Is(err, http.ErrHandlerTimeout) {
		return
	}
}
