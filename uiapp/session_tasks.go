package uiapp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"github.com/martes/modkeeper/backend/models"
)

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
	forgeTarget       forgeTaskTarget
}

// forgeTaskTarget stays in memory on the original locally submitted attempt.
type forgeTaskTarget struct {
	Kind              models.ForgeKind
	ItemID, VersionID uint64
}

func (s *SessionState) bindForgeTaskTarget(attemptID string, input models.ForgeDownloadVersionInput) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	attempt, ok := s.tasks[attemptID]
	if !ok || attempt.Completed || attempt.Operation != models.TaskOperationForgeInstall ||
		attempt.TaskID != input.TaskID || attempt.LibraryID != input.LibraryID ||
		input.ItemID == 0 || input.VersionID == 0 || input.Kind != models.ForgeKindMod && input.Kind != models.ForgeKindAddon {
		return false
	}
	target := forgeTaskTarget{Kind: input.Kind, ItemID: input.ItemID, VersionID: input.VersionID}
	if attempt.forgeTarget != (forgeTaskTarget{}) && attempt.forgeTarget != target {
		return false
	}
	attempt.forgeTarget = target
	s.tasks[attemptID] = attempt
	return true
}

// ForgeRetryInput returns the original target only for a locally submitted,
// confirmed failed or cancelled attempt. Replay alone cannot invent a target.
func (s *SessionState) ForgeRetryInput(attemptID string) (models.ForgeDownloadVersionInput, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	attempt, ok := s.tasks[attemptID]
	if !ok || !attempt.Completed || attempt.Unknown || attempt.ExecutionID == "" ||
		attempt.Operation != models.TaskOperationForgeInstall || attempt.forgeTarget == (forgeTaskTarget{}) ||
		attempt.Stage != models.TaskStageTaskFailed && attempt.Stage != models.TaskStageTaskCancelled {
		return models.ForgeDownloadVersionInput{}, false
	}
	return models.ForgeDownloadVersionInput{
		LibraryID: attempt.LibraryID, Kind: attempt.forgeTarget.Kind,
		ItemID: attempt.forgeTarget.ItemID, VersionID: attempt.forgeTarget.VersionID,
		RetryOfClientAttemptID: attemptID,
	}, true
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
	if receipt.ClientAttemptID != "" && receipt.ClientAttemptID != attemptID {
		return false
	}
	attempt, ok := s.tasks[attemptID]
	if !ok || !receipt.Accepted || receipt.ExecutionID == "" || (receipt.ServerEpoch != "" && s.serverEpoch != "" && receipt.ServerEpoch != s.serverEpoch) {
		return false
	}
	if attempt.ExecutionID != "" && attempt.ExecutionID != receipt.ExecutionID {
		return false
	}
	attempt.ExecutionID = receipt.ExecutionID
	attempt.ReceiptAdopted = true
	// A late receipt describes admission, not the current safety boundary.
	if receipt.Cancellable != nil && !attempt.CancellationKnown {
		attempt.CancellationKnown = true
		attempt.Cancellable = *receipt.Cancellable
	}
	attempt.Unknown = false
	s.tasks[attemptID] = attempt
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
		s.applyProgressLocked(progress)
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

// applyProgressLocked binds a progress event to one attempt. Legacy events
// without an execution or client token are usable only before the task ID
// is reused in that library.
func (s *SessionState) applyProgressLocked(progress models.TaskProgressEvent) {
	if progress.TaskID == "" || progress.ServerEpoch != "" && s.serverEpoch != "" && progress.ServerEpoch != s.serverEpoch {
		return
	}
	id, attempt := s.progressAttemptLocked(progress)
	if id == "" {
		return
	}
	if attempt.Completed || progress.Sequence < attempt.Sequence {
		return
	}
	if attempt.TaskID == "" {
		s.taskSequence++
		attempt = TaskAttempt{
			TaskID: progress.TaskID, LibraryID: progress.LibraryID, Operation: progress.Operation,
			ClientAttemptID: progress.ClientAttemptID, CreatedSequence: s.taskSequence,
		}
	}
	if progress.ExecutionID != "" {
		attempt.ExecutionID = progress.ExecutionID
	}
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
	attempt.Completed = isTerminalProgress(progress.Stage)
	s.tasks[id] = attempt
}

func (s *SessionState) progressAttemptLocked(progress models.TaskProgressEvent) (string, TaskAttempt) {
	if progress.ClientAttemptID != "" {
		id := progress.ClientAttemptID
		attempt, exists := s.tasks[id]
		if exists && !progressBelongsTo(progress, attempt) {
			return "", TaskAttempt{}
		}
		if !exists && (progress.LibraryID == "" || progress.Operation == "") {
			return "", TaskAttempt{}
		}
		return id, attempt
	}
	var candidate string
	scopeCount, matches := 0, 0
	for id, attempt := range s.tasks {
		// An existing receipt takes precedence over a pending legacy admission.
		if progress.ExecutionID != "" && progress.ExecutionID == attempt.ExecutionID {
			if progressBelongsTo(progress, attempt) {
				return id, attempt
			}
			return "", TaskAttempt{}
		}
		if progress.LibraryID == "" || progress.Operation == "" ||
			attempt.TaskID != progress.TaskID || attempt.LibraryID != progress.LibraryID || attempt.Operation != progress.Operation {
			continue
		}
		scopeCount++
		if progressBelongsTo(progress, attempt) {
			matches++
			candidate = id
		}
	}
	// With an execution ID, known different executions were excluded above.
	// The remaining unbound attempt can receive terminal progress before its
	// receipt returns. Tokenless events still require an unreused scope.
	if matches == 1 && (scopeCount == 1 || progress.ExecutionID != "") {
		return candidate, s.tasks[candidate]
	}
	if scopeCount == 0 && progress.ExecutionID != "" && progress.LibraryID != "" && progress.Operation != "" {
		// Compatibility for an old client that sent no client attempt token.
		return "execution:" + progress.ExecutionID, TaskAttempt{}
	}
	return "", TaskAttempt{}
}

func progressBelongsTo(progress models.TaskProgressEvent, attempt TaskAttempt) bool {
	return attempt.TaskID == progress.TaskID &&
		(progress.LibraryID == "" || attempt.LibraryID == progress.LibraryID) &&
		(progress.Operation == "" || attempt.Operation == progress.Operation) &&
		(progress.ExecutionID == "" || attempt.ExecutionID == "" || attempt.ExecutionID == progress.ExecutionID)
}

func isTerminalProgress(stage models.TaskProgressStage) bool {
	switch stage {
	case models.TaskStageTaskCompleted, models.TaskStageTaskPartialFailure, models.TaskStageTaskFailed, models.TaskStageTaskCancelled:
		return true
	default:
		return false
	}
}
