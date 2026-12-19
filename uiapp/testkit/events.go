//go:build !js

package testkit

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

type RecordedEvent struct {
	Sequence  uint64
	Kind      string
	Progress  models.TaskProgressEvent
	Workspace models.WorkspaceEvent
}

// Recorder stores backend events in arrival order, keeps source sequence
// metadata when available, and wakes subscribers.
type Recorder struct {
	mu      sync.Mutex
	events  []RecordedEvent
	changed chan struct{}
}

func NewRecorder() *Recorder { return &Recorder{changed: make(chan struct{})} }

// RecordBusEvent decodes and records an event without depending on the uiapp
// package, so testkit can also be used by uiapp's own tests.
func RecordBusEvent(recorder *Recorder, kind string, sequence uint64, data []byte, onError func(error)) {
	var err error
	switch kind {
	case "progress":
		var progress models.TaskProgressEvent
		if err = json.Unmarshal(data, &progress); err == nil {
			err = recorder.ProgressAt(sequence, progress)
		}
	case "workspace":
		var workspace models.WorkspaceEvent
		if err = json.Unmarshal(data, &workspace); err == nil {
			err = recorder.WorkspaceAt(sequence, workspace)
		}
	default:
		return
	}
	if err != nil && onError != nil {
		onError(fmt.Errorf("record event %q sequence %d: %w", kind, sequence, err))
	}
}

func (r *Recorder) append(event RecordedEvent) error {
	return r.appendAt(0, event)
}

func (r *Recorder) appendAt(sequence uint64, event RecordedEvent) error {
	var err error
	event, err = cloneRecordedEvent(event)
	if err != nil {
		return err
	}
	event.Sequence = sequence
	r.mu.Lock()
	r.events = append(r.events, event)
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
	return nil
}

func (r *Recorder) Progress(event models.TaskProgressEvent) error {
	return r.append(RecordedEvent{Kind: "progress", Progress: event})
}

func (r *Recorder) ProgressAt(sequence uint64, event models.TaskProgressEvent) error {
	return r.appendAt(sequence, RecordedEvent{Kind: "progress", Progress: event})
}

func (r *Recorder) Workspace(event models.WorkspaceEvent) error {
	return r.append(RecordedEvent{Kind: "workspace", Workspace: event})
}

func (r *Recorder) WorkspaceAt(sequence uint64, event models.WorkspaceEvent) error {
	return r.appendAt(sequence, RecordedEvent{Kind: "workspace", Workspace: event})
}

func (r *Recorder) Events() []RecordedEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy := make([]RecordedEvent, len(r.events))
	for i, event := range r.events {
		copy[i], _ = cloneRecordedEvent(event)
	}
	return copy
}

func cloneRecordedEvent(event RecordedEvent) (RecordedEvent, error) {
	cloned := RecordedEvent{Sequence: event.Sequence, Kind: event.Kind}
	switch event.Kind {
	case "progress":
		data, err := json.Marshal(event.Progress)
		if err != nil {
			return RecordedEvent{}, fmt.Errorf("marshal recorded progress: %w", err)
		}
		if err := json.Unmarshal(data, &cloned.Progress); err != nil {
			return RecordedEvent{}, fmt.Errorf("clone recorded progress: %w", err)
		}
	case "workspace":
		data, err := json.Marshal(struct {
			Type        string
			TaskID      string
			LibraryID   string
			Failures    any
			Status      models.SyncStatus
			Cause       models.SyncCause
			Workspace   models.LibraryWorkspace
			CacheStatus *models.CacheStatus
		}{event.Workspace.Type, event.Workspace.TaskID, event.Workspace.LibraryID, event.Workspace.Failures, event.Workspace.Status, event.Workspace.Cause, event.Workspace.Workspace, event.Workspace.CacheStatus})
		if err != nil {
			return RecordedEvent{}, fmt.Errorf("marshal recorded workspace: %w", err)
		}
		var copy struct {
			Type        string
			TaskID      string
			LibraryID   string
			Failures    any
			Status      models.SyncStatus
			Cause       models.SyncCause
			Workspace   models.LibraryWorkspace
			CacheStatus *models.CacheStatus
		}
		if err := json.Unmarshal(data, &copy); err != nil {
			return RecordedEvent{}, fmt.Errorf("clone recorded workspace: %w", err)
		}
		cloned.Workspace = models.WorkspaceEvent{
			Type: copy.Type, TaskID: copy.TaskID, LibraryID: copy.LibraryID,
			ExecutionID: event.Workspace.ExecutionID, ClientAttemptID: event.Workspace.ClientAttemptID,
			Failures: copy.Failures, Status: copy.Status, Cause: copy.Cause, Workspace: copy.Workspace, CacheStatus: copy.CacheStatus,
		}
	}
	return cloned, nil
}

func (r *Recorder) Cursor() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *Recorder) matching(cursor int, eventType, taskID, libraryID string) (*RecordedEvent, int, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cursor < 0 {
		cursor = 0
	}
	for cursor < len(r.events) {
		event := r.events[cursor]
		cursor++
		if event.Kind == "workspace" && event.Workspace.Type == eventType && (taskID == "" || event.Workspace.TaskID == taskID) && (libraryID == "" || event.Workspace.LibraryID == libraryID) {
			copy, err := cloneRecordedEvent(event)
			if err != nil {
				return nil, cursor, r.changed
			}
			return &copy, cursor, r.changed
		}
	}
	return nil, cursor, r.changed
}

type EventSubscription struct {
	recorder *Recorder
	cursor   int
}

func (r *Recorder) Subscribe() *EventSubscription {
	r.mu.Lock()
	defer r.mu.Unlock()
	return &EventSubscription{recorder: r, cursor: len(r.events)}
}

func (s *EventSubscription) Wait(t testing.TB, eventType string) models.WorkspaceEvent {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		r := s.recorder
		r.mu.Lock()
		for s.cursor < len(r.events) {
			event := r.events[s.cursor]
			s.cursor++
			if event.Kind == "workspace" && event.Workspace.Type == eventType {
				copy, err := cloneRecordedEvent(event)
				r.mu.Unlock()
				if err != nil {
					t.Fatalf("copy workspace event: %v", err)
				}
				return copy.Workspace
			}
		}
		changed := r.changed
		r.mu.Unlock()
		select {
		case <-changed:
		case <-deadline.C:
			t.Fatalf("timed out waiting for workspace event %q", eventType)
		}
	}
}

func (r *Recorder) Wait(t testing.TB, eventType string) models.WorkspaceEvent {
	t.Helper()
	return r.Subscribe().Wait(t, eventType)
}
