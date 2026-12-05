package uiapp

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"sync"

	"github.com/martes/modkeeper/backend/models"
)

type archiveExecution struct {
	taskID, libraryID string
	admissionKnown    bool
	accepted          bool
	terminal          bool
}

type archiveOwners struct {
	mu    sync.Mutex
	store *uploadStore
	byID  map[string]*archiveExecution
}

func newArchiveOwners(store *uploadStore) *archiveOwners {
	return &archiveOwners{store: store, byID: make(map[string]*archiveExecution)}
}

func (l *ServerLifecycle) trackExecution(executionID string) {
	if executionID == "" {
		return
	}
	l.mu.Lock()
	l.pending[executionID] = &lifecycleExecution{}
	l.mu.Unlock()
}

func (l *ServerLifecycle) executionAdmission(executionID string, accepted bool) {
	l.mu.Lock()
	execution := l.pending[executionID]
	if execution != nil {
		execution.admissionKnown, execution.accepted = true, accepted
		if !accepted || execution.terminal {
			delete(l.pending, executionID)
			l.cond.Broadcast()
		}
	}
	l.mu.Unlock()
}

func (l *ServerLifecycle) adoptExecution(from string, receipt models.OperationAccepted, bus *EventBus, after uint64) {
	if from == "" || !receipt.Accepted || receipt.ExecutionID == "" {
		return
	}
	l.mu.Lock()
	execution := l.pending[from]
	if execution != nil {
		delete(l.pending, from)
		l.pending[receipt.ExecutionID] = execution
	}
	l.mu.Unlock()
	events, _ := bus.EventsAfter(after)
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil && progress.ExecutionID == receipt.ExecutionID && isTerminalProgress(progress.Stage) {
			l.executionTerminal(receipt.ExecutionID)
		}
	}
}

func (l *ServerLifecycle) executionTerminal(executionID string) {
	if executionID == "" {
		return
	}
	l.mu.Lock()
	if execution := l.pending[executionID]; execution != nil {
		execution.terminal = true
		if execution.admissionKnown && execution.accepted {
			delete(l.pending, executionID)
			l.cond.Broadcast()
		}
	}
	l.mu.Unlock()
}

func (l *ServerLifecycle) trackAcceptedExecution(receipt models.OperationAccepted, bus *EventBus, after uint64) {
	if !receipt.Accepted || receipt.ExecutionID == "" {
		return
	}
	l.mu.Lock()
	l.pending[receipt.ExecutionID] = &lifecycleExecution{admissionKnown: true, accepted: true}
	l.mu.Unlock()
	// Work can finish inside dispatch before its receipt is returned. Replay the
	// event range captured before dispatch after registering ownership.
	events, _ := bus.EventsAfter(after)
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil && progress.ExecutionID == receipt.ExecutionID && isTerminalProgress(progress.Stage) {
			l.executionTerminal(receipt.ExecutionID)
		}
	}
}

func (o *archiveOwners) Begin(executionID, taskID, libraryID string) {
	o.mu.Lock()
	o.byID[executionID] = &archiveExecution{taskID: taskID, libraryID: libraryID}
	o.mu.Unlock()
}

func (o *archiveOwners) Adopt(from string, receipt models.OperationAccepted, bus *EventBus, after uint64) {
	if !receipt.Accepted || receipt.ExecutionID == "" {
		return
	}
	o.mu.Lock()
	execution := o.byID[from]
	if execution != nil {
		delete(o.byID, from)
		o.byID[receipt.ExecutionID] = execution
	}
	o.mu.Unlock()
	o.store.mu.Lock()
	for _, upload := range o.store.entries {
		if upload.instance == from {
			upload.instance = receipt.ExecutionID
		}
	}
	o.store.mu.Unlock()
	o.store.refreshLease()
	if bus == nil {
		return
	}
	events, _ := bus.EventsAfter(after)
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil && progress.ExecutionID == receipt.ExecutionID && isTerminalProgress(progress.Stage) {
			o.Terminal(progress)
		}
	}
}

func (o *archiveOwners) Admission(executionID string, accepted bool) {
	o.mu.Lock()
	execution := o.byID[executionID]
	if execution == nil {
		o.mu.Unlock()
		return
	}
	execution.admissionKnown, execution.accepted = true, accepted
	release := !accepted || execution.terminal
	if release {
		delete(o.byID, executionID)
	}
	o.mu.Unlock()
	if release {
		if accepted {
			o.store.Release(executionID)
		} else {
			o.store.Unpin(executionID)
		}
	}
}

func (o *archiveOwners) Terminal(event models.TaskProgressEvent) {
	if event.ExecutionID == "" {
		return
	}
	o.mu.Lock()
	execution := o.byID[event.ExecutionID]
	if execution == nil || execution.taskID != event.TaskID || execution.libraryID != event.LibraryID {
		o.mu.Unlock()
		return
	}
	execution.terminal = true
	release := execution.admissionKnown && execution.accepted
	if release {
		delete(o.byID, event.ExecutionID)
	}
	o.mu.Unlock()
	if release {
		o.store.Release(event.ExecutionID)
	}
}

func registerArchiveDispatch(mux *http.ServeMux, uploads *uploadStore, lifecycle *ServerLifecycle) {
	mux.Handle("/api/archive", lifecycle.handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !validMutationRequest(r, "multipart/form-data") {
			writeAPIError(w, http.StatusForbidden, "request origin or headers rejected")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadFileBytes+(1<<20))
		reader, err := r.MultipartReader()
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		handle, err := saveArchivePart(reader, uploads)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Path string `json:"path"`
		}{Path: handle})
	})))
}

func saveArchivePart(reader *multipart.Reader, uploads *uploadStore) (string, error) {
	var handle string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			uploads.Discard(handle)
			return "", err
		}
		if part.FormName() == "file" {
			if handle != "" {
				uploads.Discard(handle)
				_ = part.Close()
				return "", errors.New("multiple archive files are not supported")
			}
			handle, err = uploads.Save(part.FileName(), part)
			_ = part.Close()
			if err != nil {
				uploads.Discard(handle)
				return "", err
			}
		} else {
			_ = part.Close()
		}
	}
	if handle == "" {
		return "", errors.New("missing multipart file field")
	}
	return handle, nil
}
