package uiapp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

// SnapshotResult describes the compare-and-apply decision for a workspace.
type SnapshotResult string

const (
	SnapshotApplied   SnapshotResult = "applied"
	SnapshotDuplicate SnapshotResult = "duplicate"
	SnapshotStale     SnapshotResult = "stale"
	SnapshotInvalid   SnapshotResult = "invalid"
)

// SessionState is the synchronization boundary for one UI window or browser
// session. Create it before starting event delivery.
type SessionState struct {
	dispatchFence          sync.RWMutex
	mu                     sync.Mutex
	generation             uint64
	workspace              *models.LibraryWorkspace
	serverEpoch            string
	serverCursor           uint64
	localCursor            uint64
	recoveryGeneration     uint64
	taskSequence           uint64
	recoveryTaskBoundary   uint64
	recoveryBoundarySet    bool
	tasks                  map[string]TaskAttempt
	pinnedSettings         *config.AppSettings
	pinnedSettingsEpoch    string
	pinnedSettingsRevision uint64
	registryQuery          string
}

type TaskAttempt struct {
	TaskID              string
	LibraryID           string
	Operation           models.TaskOperation
	ClientAttemptID     string
	CreatedSequence     uint64
	WorkspaceGeneration uint64
	ExecutionID         string
	ReceiptAdopted      bool
	// CancellationKnown means the backend explicitly supplied this capability in
	// a receipt or progress event. Older backends omit it, so their tasks remain
	// non-cancellable, including when they were admitted by another client.
	CancellationKnown bool
	Cancellable       bool
	Unknown           bool
	Completed         bool
	Sequence          uint32
	Stage             models.TaskProgressStage
	Percent           *float64
	Logs              []models.TaskProgressLog
}

func NewSessionState() *SessionState {
	return &SessionState{generation: 1, tasks: make(map[string]TaskAttempt)}
}

// BeginRecovery advances the request generation. Responses from earlier
// initialization or recovery requests can no longer replace the workspace.
func (s *SessionState) BeginRecovery() uint64 {
	s.dispatchFence.Lock()
	defer s.dispatchFence.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	s.recoveryGeneration = s.generation
	s.recoveryTaskBoundary = s.taskSequence
	s.recoveryBoundarySet = true
	return s.generation
}

// ResolveRecovery releases admission after a recovery request has failed and
// the caller has chosen to keep the last accepted workspace.
func (s *SessionState) ResolveRecovery(generation uint64) {
	s.dispatchFence.Lock()
	defer s.dispatchFence.Unlock()
	s.mu.Lock()
	if s.recoveryGeneration == generation {
		s.recoveryGeneration = 0
	}
	s.mu.Unlock()
}

// WithTaskDispatch makes task submission atomic with recovery start. Recovery
// waits for a dispatch already in flight; a dispatch that starts later sees
// the recovery gate and is rejected.
func (s *SessionState) WithTaskDispatch(dispatch func() error) error {
	return s.withTaskDispatch(0, "", dispatch)
}

// WithTaskDispatchForAttempt holds the same session fence used by all recovery
// paths and verifies that workspace-bound admission is still current before
// sending the command.
func (s *SessionState) WithTaskDispatchForAttempt(attemptID string, dispatch func() error) error {
	return s.withTaskDispatch(0, attemptID, dispatch)
}

func (s *SessionState) withTaskDispatch(generation uint64, attemptID string, dispatch func() error) error {
	s.dispatchFence.RLock()
	defer s.dispatchFence.RUnlock()
	s.mu.Lock()
	recovering := s.recoveryGeneration != 0
	stale := generation != 0 && generation != s.generation
	if attemptID != "" {
		attempt, ok := s.tasks[attemptID]
		stale = !ok || attempt.WorkspaceGeneration != 0 && attempt.WorkspaceGeneration != s.generation
	}
	s.mu.Unlock()
	if recovering {
		return errors.New("task dispatch is paused during session recovery")
	}
	if stale {
		return errors.New("session changed before task dispatch")
	}
	return dispatch()
}

// Generation returns the current request generation.
func (s *SessionState) Generation() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}

// ApplyWorkspaceSnapshot compares and conditionally installs a versioned
// snapshot. A server epoch change is accepted only for the active recovery
// generation, which callers start before completing a checkpoint handshake.
func (s *SessionState) ApplyWorkspaceSnapshot(requestGeneration uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if snapshot.ServerEpoch == "" || snapshot.WorkspaceRevision == 0 {
		return SnapshotInvalid
	}
	newerSameEpoch := s.workspace != nil && snapshot.ServerEpoch == s.serverEpoch && snapshot.WorkspaceRevision > s.workspace.WorkspaceRevision
	if requestGeneration != s.generation && !newerSameEpoch {
		return SnapshotStale
	}
	if s.workspace != nil && snapshot.ServerEpoch != s.serverEpoch && requestGeneration != s.recoveryGeneration {
		return SnapshotInvalid
	}
	if s.pinnedSettings != nil {
		if snapshot.ServerEpoch != s.pinnedSettingsEpoch {
			s.pinnedSettings = nil
			s.pinnedSettingsEpoch = ""
			s.pinnedSettingsRevision = 0
		} else if snapshot.WorkspaceRevision <= s.pinnedSettingsRevision {
			snapshot.Settings = *s.pinnedSettings
		} else {
			// A later server revision is authoritative. Do not retain a local
			// preference override indefinitely.
			s.pinnedSettings = nil
			s.pinnedSettingsEpoch = ""
			s.pinnedSettingsRevision = 0
		}
	}
	if s.workspace != nil && snapshot.ServerEpoch == s.serverEpoch {
		if snapshot.WorkspaceRevision < s.workspace.WorkspaceRevision {
			return SnapshotStale
		}
		if snapshot.WorkspaceRevision == s.workspace.WorkspaceRevision {
			if sameWorkspaceContent(*s.workspace, snapshot) {
				if requestGeneration == s.recoveryGeneration {
					s.recoveryGeneration = 0
				}
				return SnapshotDuplicate
			}
			return SnapshotInvalid
		}
	}
	changedEpoch := s.workspace != nil && snapshot.ServerEpoch != s.serverEpoch
	copy := cloneWorkspace(snapshot)
	s.workspace = &copy
	s.serverEpoch = snapshot.ServerEpoch
	if changedEpoch {
		s.serverCursor = 0
		s.pinnedSettings = nil
		s.pinnedSettingsEpoch = ""
		s.pinnedSettingsRevision = 0
	}
	if requestGeneration == s.recoveryGeneration {
		s.recoveryGeneration = 0
	}
	return SnapshotApplied
}

func sameWorkspaceContent(a, b models.LibraryWorkspace) bool {
	left, leftErr := json.Marshal(a)
	right, rightErr := json.Marshal(b)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

func cloneWorkspace(value models.LibraryWorkspace) models.LibraryWorkspace {
	data, _ := json.Marshal(value)
	var copy models.LibraryWorkspace
	_ = json.Unmarshal(data, &copy)
	return copy
}

func validSessionCheckpoint(checkpoint *models.LibraryCheckpoint) bool {
	return checkpoint != nil && checkpoint.Epoch != "" && checkpoint.VersionedWorkspace.ServerEpoch == checkpoint.Epoch && checkpoint.VersionedWorkspace.WorkspaceRevision > 0
}

func (s *SessionState) Workspace() *models.LibraryWorkspace {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil {
		return nil
	}
	copy := cloneWorkspace(*s.workspace)
	return &copy
}

// ReconcileSettings updates the settings in the cached versioned workspace
// after settings are saved. It does not change the server-owned workspace
// revision. It returns false until a workspace snapshot is available.
func (s *SessionState) ReconcileSettings(settings config.AppSettings) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workspace == nil {
		return false
	}
	s.workspace.Settings = settings
	if s.pinnedSettings != nil {
		copy := settings
		s.pinnedSettings = &copy
	}
	return true
}

// ApplySettingsSnapshot installs the authoritative versioned workspace returned
// after a settings save, then pins its settings against delayed older events.
func (s *SessionState) ApplySettingsSnapshot(generation uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.mu.Lock()
	settings := snapshot.Settings
	s.pinnedSettings = &settings
	s.pinnedSettingsEpoch = snapshot.ServerEpoch
	s.pinnedSettingsRevision = snapshot.WorkspaceRevision
	s.mu.Unlock()
	result := s.ApplyWorkspaceSnapshot(generation, snapshot)
	if result != SnapshotApplied && result != SnapshotDuplicate {
		s.mu.Lock()
		s.pinnedSettings = nil
		s.pinnedSettingsEpoch = ""
		s.pinnedSettingsRevision = 0
		s.mu.Unlock()
	}
	return result
}

// ApplyRecoveryWorkspaceSnapshot installs the checkpoint but keeps task
// admission fenced until replay and reset publication have completed.
func (s *SessionState) ApplyRecoveryWorkspaceSnapshot(generation uint64, snapshot models.LibraryWorkspace) SnapshotResult {
	s.dispatchFence.Lock()
	defer s.dispatchFence.Unlock()
	result := s.ApplyWorkspaceSnapshot(generation, snapshot)
	if result == SnapshotApplied || result == SnapshotDuplicate {
		s.mu.Lock()
		s.recoveryGeneration = generation
		s.mu.Unlock()
	}
	return result
}

// TaskAttempts returns a stable, immutable view of task state owned by the
// session. Mutable pointer and slice fields are copied for each caller.
func (s *SessionState) TaskAttempts() []TaskAttempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.tasks))
	for id := range s.tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	attempts := make([]TaskAttempt, 0, len(ids))
	for _, id := range ids {
		attempt := s.tasks[id]
		if attempt.Percent != nil {
			percent := *attempt.Percent
			attempt.Percent = &percent
		}
		attempt.Logs = append([]models.TaskProgressLog(nil), attempt.Logs...)
		attempts = append(attempts, attempt)
	}
	return attempts
}

// SetRegistryQuery and RegistryQuery synchronize palette updates with registry
// rendering and search scheduling.
func (s *SessionState) SetRegistryQuery(query string) {
	s.mu.Lock()
	s.registryQuery = query
	s.mu.Unlock()
}

func (s *SessionState) RegistryQuery() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registryQuery
}

// BusyLibraries returns the current set of libraries with unresolved attempts.
func (s *SessionState) BusyLibraries() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	busy := make(map[string]bool)
	for _, attempt := range s.tasks {
		if !attempt.Completed {
			busy[attempt.LibraryID] = true
		}
	}
	return busy
}

func (s *SessionState) SetCursors(serverEpoch string, serverCursor, localCursor uint64) {
	s.mu.Lock()
	if serverEpoch == s.serverEpoch && serverCursor > s.serverCursor {
		s.serverCursor = serverCursor
	}
	if localCursor > s.localCursor {
		s.localCursor = localCursor
	}
	s.mu.Unlock()
}

func (s *SessionState) Cursors() (epoch string, server, local uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serverEpoch, s.serverCursor, s.localCursor
}

// BeginTask is the single admission boundary for new attempts and retries.
func (s *SessionState) BeginTask(taskID, libraryID string, operation models.TaskOperation) (TaskAttempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.beginTaskLocked(taskID, libraryID, operation)
}

// BeginTaskForWorkspace atomically admits a command only if the workspace
// generation and active library still match the view's captured state.
func (s *SessionState) BeginTaskForWorkspace(generation uint64, taskID, libraryID string, operation models.TaskOperation) (TaskAttempt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.generation || s.workspace == nil || s.workspace.ActiveLibraryID == nil || *s.workspace.ActiveLibraryID != libraryID {
		return TaskAttempt{}, errors.New("library state changed before task admission")
	}
	attempt, err := s.beginTaskLocked(taskID, libraryID, operation)
	if err != nil {
		return TaskAttempt{}, err
	}
	attempt.WorkspaceGeneration = generation
	s.tasks[attempt.ClientAttemptID] = attempt
	return attempt, err
}

func (s *SessionState) beginTaskLocked(taskID, libraryID string, operation models.TaskOperation) (TaskAttempt, error) {
	if s.recoveryGeneration != 0 {
		return TaskAttempt{}, errors.New("task admission is paused during session recovery")
	}
	if taskID == "" || libraryID == "" || operation == "" {
		return TaskAttempt{}, errors.New("task ID, library ID, and operation are required")
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return TaskAttempt{}, err
	}
	s.taskSequence++
	attempt := TaskAttempt{TaskID: taskID, LibraryID: libraryID, Operation: operation, ClientAttemptID: hex.EncodeToString(token[:]), CreatedSequence: s.taskSequence, WorkspaceGeneration: s.generation}
	s.tasks[attempt.ClientAttemptID] = attempt
	return attempt, nil
}

func (s *SessionState) AdoptReceipt(attemptID string, receipt models.OperationAccepted) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if receipt.ClientAttemptID != "" {
		attemptID = receipt.ClientAttemptID
	}
	attempt, ok := s.tasks[attemptID]
	if !ok || !receipt.Accepted || receipt.ExecutionID == "" || (receipt.ServerEpoch != "" && s.serverEpoch != "" && receipt.ServerEpoch != s.serverEpoch) {
		return false
	}
	attempt.ExecutionID = receipt.ExecutionID
	attempt.ReceiptAdopted = true
	if receipt.Cancellable != nil {
		attempt.CancellationKnown = true
		attempt.Cancellable = *receipt.Cancellable
	}
	attempt.Unknown = false
	s.tasks[attemptID] = attempt
	return true
}

// AdoptLegacyProgress reconciles task events from older command adapters that
// did not return the client attempt token. New adapters must use AdoptReceipt.
func (s *SessionState) AdoptLegacyProgress(progress models.TaskProgressEvent) bool {
	if progress.ClientAttemptID != "" || progress.TaskID == "" || progress.ExecutionID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var matchedID string
	var matched TaskAttempt
	for id, attempt := range s.tasks {
		if attempt.TaskID != progress.TaskID || attempt.LibraryID != progress.LibraryID || attempt.Operation != progress.Operation || attempt.ExecutionID != "" && attempt.ExecutionID != progress.ExecutionID {
			continue
		}
		if matchedID != "" {
			return false
		}
		matchedID, matched = id, attempt
	}
	if matchedID == "" {
		return false
	}
	matched.ExecutionID = progress.ExecutionID
	s.tasks[matchedID] = matched
	s.applyProgressLocked(progress)
	return true
}

// ForgetTaskAttempt removes an attempt only when a command was not accepted.
func (s *SessionState) ForgetTaskAttempt(attemptID string) {
	s.mu.Lock()
	delete(s.tasks, attemptID)
	s.mu.Unlock()
}

// ApplyRetainedCompletions applies completions before marking remaining
// attempts unknown after a recovery reset.
func (s *SessionState) ApplyRetainedCompletions(events []Event, markUnknown bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, event := range events {
		if event.Kind != EventProgress {
			continue
		}
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) != nil || !isTerminalProgress(progress.Stage) {
			continue
		}
		s.applyCompletionLocked(progress)
	}
	if markUnknown {
		boundary := s.recoveryTaskBoundary
		if !s.recoveryBoundarySet {
			boundary = s.taskSequence
		}
		for id, attempt := range s.tasks {
			if !attempt.Completed && attempt.CreatedSequence <= boundary {
				attempt.Unknown = true
				s.tasks[id] = attempt
			}
		}
	}
}

func (s *SessionState) applyLiveEvent(event Event) {
	serverEpoch := ""
	if event.Kind == EventWorkspace {
		var workspaceEvent models.WorkspaceEvent
		if json.Unmarshal(event.Data, &workspaceEvent) == nil {
			serverEpoch = workspaceEvent.Workspace.ServerEpoch
			generation := s.Generation()
			s.ApplyWorkspaceSnapshot(generation, workspaceEvent.Workspace)
		}
	} else if event.Kind == EventProgress {
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil {
			serverEpoch = progress.ServerEpoch
			s.mu.Lock()
			s.applyProgressLocked(progress)
			s.mu.Unlock()
		}
	} else if event.Kind == EventReset {
		var reset struct {
			Reason    string                   `json:"reason"`
			Epoch     string                   `json:"epoch"`
			Workspace *models.LibraryWorkspace `json:"workspace"`
		}
		if json.Unmarshal(event.Data, &reset) == nil {
			serverEpoch = reset.Epoch
			s.mu.Lock()
			currentEpoch, generation := s.serverEpoch, s.generation
			s.mu.Unlock()
			acceptedReset := reset.Epoch != "" && (currentEpoch == "" || reset.Epoch == currentEpoch)
			if reset.Workspace != nil {
				// A reset can only apply within the epoch and generation already
				// validated by initialization or checkpoint recovery. In
				// particular, replayed future_cursor resets cannot start a new
				// recovery and authorize their own epoch change.
				if acceptedReset && reset.Epoch == reset.Workspace.ServerEpoch {
					result := s.ApplyWorkspaceSnapshot(generation, *reset.Workspace)
					acceptedReset = result == SnapshotApplied || result == SnapshotDuplicate
				} else {
					acceptedReset = false
				}
			}
			s.mu.Lock()
			boundary := s.recoveryTaskBoundary
			if !s.recoveryBoundarySet {
				boundary = s.taskSequence
			}
			if acceptedReset {
				for id, attempt := range s.tasks {
					if !attempt.Completed && attempt.CreatedSequence <= boundary {
						attempt.Unknown = true
						s.tasks[id] = attempt
					}
				}
			}
			s.mu.Unlock()
		}
	}
	s.SetCursors(serverEpoch, event.Cursor, event.Sequence)
}

func (s *SessionState) applyCompletionLocked(progress models.TaskProgressEvent) {
	s.applyProgressLocked(progress)
}

func (s *SessionState) applyProgressLocked(progress models.TaskProgressEvent) {
	if progress.ClientAttemptID == "" && progress.ExecutionID != "" {
		var legacyID string
		var legacy TaskAttempt
		for id, attempt := range s.tasks {
			if attempt.TaskID != progress.TaskID || attempt.LibraryID != progress.LibraryID || attempt.Operation != progress.Operation || attempt.ExecutionID != "" {
				continue
			}
			if legacyID != "" {
				legacyID = ""
				break
			}
			legacyID, legacy = id, attempt
		}
		if legacyID != "" {
			legacy.ExecutionID = progress.ExecutionID
			s.tasks[legacyID] = legacy
		}
	}
	matched := false
	for id, attempt := range s.tasks {
		attemptMatches := progress.ClientAttemptID != "" && attempt.ClientAttemptID == progress.ClientAttemptID
		if !attemptMatches {
			attemptMatches = progress.ExecutionID != "" && attempt.ExecutionID == progress.ExecutionID
		}
		if !attemptMatches && progress.ClientAttemptID == "" && progress.ExecutionID == "" {
			attemptMatches = true
		}
		if attempt.TaskID != progress.TaskID || !attemptMatches || progress.Sequence < attempt.Sequence || progress.Sequence == attempt.Sequence && attempt.Completed {
			continue
		}
		matched = true
		attempt.Sequence = progress.Sequence
		attempt.Unknown = false
		if progress.Cancellable != nil {
			attempt.CancellationKnown = true
			attempt.Cancellable = *progress.Cancellable
		}
		if progress.Stage != "" {
			attempt.Stage = progress.Stage
		}
		if progress.Percent != nil {
			percent := *progress.Percent
			attempt.Percent = &percent
		}
		if progress.Log != nil {
			attempt.Logs = append(attempt.Logs, *progress.Log)
		}
		if isTerminalProgress(progress.Stage) {
			attempt.Completed = true
		}
		s.tasks[id] = attempt
	}
	if matched || progress.TaskID == "" {
		return
	}
	attemptID := progress.ClientAttemptID
	if attemptID == "" {
		attemptID = progress.ExecutionID
	}
	if attemptID == "" {
		attemptID = "task:" + progress.TaskID + ":" + string(progress.Operation)
	}
	if _, exists := s.tasks[attemptID]; exists {
		return
	}
	s.taskSequence++
	attempt := TaskAttempt{TaskID: progress.TaskID, LibraryID: progress.LibraryID, Operation: progress.Operation, ClientAttemptID: progress.ClientAttemptID, ExecutionID: progress.ExecutionID, CreatedSequence: s.taskSequence}
	if progress.Sequence > 0 {
		attempt.Sequence = progress.Sequence - 1
	}
	s.tasks[attemptID] = attempt
	s.applyProgressLocked(progress)
}

func isTerminalProgress(stage models.TaskProgressStage) bool {
	switch stage {
	case models.TaskStageTaskCompleted, models.TaskStageTaskPartialFailure, models.TaskStageTaskFailed, models.TaskStageTaskCancelled:
		return true
	default:
		return false
	}
}
