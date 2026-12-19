package screens

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// TaskCenter retains history for the current session and adapts commands. Active attempts and their
// progress belong to the session state owner.
type TaskCenter struct {
	mu                  sync.Mutex
	bus                 *uiapp.EventBus
	state               *uiapp.SessionState
	history             []logic.TaskHistoryEntry
	latest              string
	backend             uiapp.Backend
	invalidate          func()
	closed              bool
	stopEvents          func()
	closeOnce           sync.Once
	actionFailure       taskActionFailure
	outcomes            map[string]taskWorkspaceOutcome
	recorded            map[string]bool
	logOpen             map[taskHistoryKey]bool
	beforeRetryDispatch func()
	afterRetryCheck     func()
	recoveryDispatchMu  sync.Mutex
	retrying            map[taskHistoryKey]bool
	forgeRetries        map[taskHistoryKey]bool
	forgeCancelPending  map[string]bool
}

func NewTaskCenter(bus *uiapp.EventBus, backend uiapp.Backend) *TaskCenter {
	t := &TaskCenter{
		bus: bus, backend: backend,
		outcomes: make(map[string]taskWorkspaceOutcome), recorded: make(map[string]bool),
	}
	if bus != nil {
		t.state = bus.SessionState()
	} else {
		t.state = uiapp.NewSessionState()
	}
	if bus != nil {
		t.stopEvents = bus.Observe(t.processEvent)
		t.replayHistoryOutcomes()
	}
	t.ProcessPending()
	return t
}

// Close detaches the Task Center from live events. A terminal event already
// accepted by the session is still recorded for any in-session consumer.
func (t *TaskCenter) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		if t.stopEvents != nil {
			t.stopEvents()
		}
		t.replayHistoryOutcomes()
		t.ProcessPending()
		t.mu.Lock()
		t.closed = true
		t.invalidate = nil
		t.mu.Unlock()
	})
}

func (t *TaskCenter) historyChangedLocked() {
	if !t.closed && t.invalidate != nil {
		t.invalidate()
	}
}

// Register must run before the backend command. This prevents a fast started
// event from arriving before the UI has established task ownership.
func (t *TaskCenter) Register(taskID, libraryID string, operation models.TaskOperation) string {
	if taskID == "" || libraryID == "" {
		return ""
	}
	attempt, err := t.state.BeginTask(taskID, libraryID, operation)
	if err != nil {
		return ""
	}
	return attempt.ClientAttemptID
}

func (t *TaskCenter) ProcessPending() {
	for _, attempt := range t.state.TaskAttempts() {
		if attempt.ClientAttemptID != "" && (attempt.Completed || attempt.Unknown) {
			t.recordAttempt(attempt)
		}
	}
}

func (t *TaskCenter) replayHistoryOutcomes() {
	if t.bus != nil {
		events, _ := t.bus.EventsAfter(0)
		for _, event := range events {
			if event.Kind == uiapp.EventWorkspace {
				t.processEvent(event)
			}
		}
	}
}

func (t *TaskCenter) processEvent(event uiapp.Event) {
	switch event.Kind {
	case uiapp.EventReset:
		t.ProcessPending()
		var reset struct {
			Reason    string                   `json:"reason"`
			Workspace *models.LibraryWorkspace `json:"workspace"`
		}
		if json.Unmarshal(event.Data, &reset) == nil && reset.Workspace == nil && (reset.Reason == "future_cursor" || reset.Reason == "replay_expired") {
			t.refreshWorkspace()
		}
	case uiapp.EventWorkspace:
		var outcome models.WorkspaceEvent
		if json.Unmarshal(event.Data, &outcome) == nil {
			t.recordWorkspaceOutcome(outcome)
		}
	case uiapp.EventProgress:
		var progress models.TaskProgressEvent
		if json.Unmarshal(event.Data, &progress) == nil && isTerminalTaskStage(progress.Stage) {
			// The session already applied the event. Read canonical attempts
			// rather than copying the event's status into every reused ID.
			t.ProcessPending()
		}
	}
}

func isTerminalTaskStage(stage models.TaskProgressStage) bool {
	return stage == models.TaskStageTaskCompleted || stage == models.TaskStageTaskPartialFailure || stage == models.TaskStageTaskFailed || stage == models.TaskStageTaskCancelled
}

func (t *TaskCenter) recordAttempt(attempt uiapp.TaskAttempt) {
	status := "unknown"
	if attempt.Completed {
		switch attempt.Stage {
		case models.TaskStageTaskPartialFailure:
			status = "partial_failure"
		case models.TaskStageTaskFailed:
			status = "failure"
		case models.TaskStageTaskCancelled:
			status = "cancelled"
		default:
			status = "success"
		}
	}
	id := attempt.ClientAttemptID
	t.mu.Lock()
	defer t.mu.Unlock()
	if attempt.Completed {
		delete(t.forgeCancelPending, id)
	}
	if t.closed {
		return
	}
	if completed, seen := t.recorded[id]; seen && (completed || !attempt.Completed) {
		return
	}
	t.recorded[id] = attempt.Completed
	entry := logic.TaskHistoryEntry{
		TaskID: attempt.TaskID, ClientAttemptID: id, LibraryID: attempt.LibraryID,
		Operation: logic.TaskOperation(attempt.Operation), Status: status,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		LogTail:   logic.SanitizeTaskLogs(taskProgressLogs(attempt.Logs)), Cause: t.outcomes[id].cause,
	}
	for _, existing := range t.history {
		if historyKey(existing) == historyKey(entry) && existing.Status == entry.Status {
			return
		}
	}
	t.history = logic.AppendTaskHistory(entry, t.history)
	if attempt.Completed {
		t.latest = attempt.TaskID
	}
	t.historyChangedLocked()
}

func (t *TaskCenter) refreshWorkspace() {
	if t.backend == nil {
		return
	}
	t.recoveryDispatchMu.Lock()
	defer t.recoveryDispatchMu.Unlock()
	generation := t.state.BeginRecovery()
	checkpoint, err := t.backend.GetCheckpoint()
	if err != nil || checkpoint == nil || checkpoint.Epoch == "" || checkpoint.VersionedWorkspace.ServerEpoch != checkpoint.Epoch || checkpoint.VersionedWorkspace.WorkspaceRevision == 0 {
		t.state.ResolveRecovery(generation)
		return
	}
	result := t.state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
	if result != uiapp.SnapshotApplied && result != uiapp.SnapshotDuplicate {
		// Keep the last accepted workspace and release task admission. A stale or
		// rejected snapshot must not leave recovery's dispatch fence stuck.
		t.state.ResolveRecovery(generation)
	}
}

func (t *TaskCenter) activeAttempts() []uiapp.TaskAttempt {
	attempts := make([]uiapp.TaskAttempt, 0)
	for _, attempt := range t.state.TaskAttempts() {
		if attempt.ClientAttemptID != "" && !attempt.Completed && !attempt.Unknown {
			attempts = append(attempts, attempt)
		}
	}
	return attempts
}
func (t *TaskCenter) ActiveCount() int { return len(t.activeAttempts()) }
func (t *TaskCenter) History() []logic.TaskHistoryEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]logic.TaskHistoryEntry(nil), t.history...)
}
func (t *TaskCenter) dismissHistoryRow(key taskHistoryKey) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.history[:0]
	for _, item := range t.history {
		if historyKey(item) != key {
			out = append(out, item)
		}
	}
	t.history = out
	delete(t.logOpen, key)
	delete(t.forgeRetries, key)
	t.historyChangedLocked()
}

func (t *TaskCenter) ClearHistory() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.history = nil
	clear(t.logOpen)
	clear(t.forgeRetries)
	t.historyChangedLocked()
}

func (t *TaskCenter) canRetryLocked(entry logic.TaskHistoryEntry) bool {
	if t.backend == nil {
		return false
	}
	switch models.TaskOperation(entry.Operation) {
	case models.TaskOperationCacheRebuild:
		if entry.Status != "failure" {
			return false
		}
	case models.TaskOperationForgeInstall:
		if entry.Status != "failure" && entry.Status != "cancelled" || t.forgeRetries[historyKey(entry)] {
			return false
		}
		input, known := t.state.ForgeRetryInput(entry.ClientAttemptID)
		workspace := t.state.Workspace()
		if !known || input.LibraryID != entry.LibraryID || workspace == nil ||
			workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != entry.LibraryID {
			return false
		}
	default:
		return false
	}
	for _, task := range t.state.TaskAttempts() {
		if task.LibraryID == entry.LibraryID && !task.Completed {
			return false
		}
	}
	return true
}

// CanRetry reports whether a failed operation can be retried safely now.
func (t *TaskCenter) CanRetry(taskID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.uniqueHistoryTaskLocked(taskID)
	return ok && t.canRetryLocked(entry)
}

// Retry keeps task-ID callers compatible without selecting an ambiguous row.
func (t *TaskCenter) Retry(taskID string) error {
	t.mu.Lock()
	entry, ok := t.uniqueHistoryTaskLocked(taskID)
	t.mu.Unlock()
	if !ok {
		return fmt.Errorf("task outcome is missing or ambiguous")
	}
	return t.retryHistoryRow(historyKey(entry))
}

func (t *TaskCenter) uniqueHistoryTaskLocked(taskID string) (logic.TaskHistoryEntry, bool) {
	var match logic.TaskHistoryEntry
	for _, entry := range t.history {
		if entry.TaskID != taskID {
			continue
		}
		if match.TaskID != "" {
			return logic.TaskHistoryEntry{}, false
		}
		match = entry
	}
	return match, match.TaskID != ""
}

func (t *TaskCenter) retryHistoryRow(key taskHistoryKey) error {
	t.mu.Lock()
	var entry logic.TaskHistoryEntry
	for _, candidate := range t.history {
		if historyKey(candidate) == key {
			entry = candidate
			break
		}
	}
	if entry.TaskID == "" || !t.canRetryLocked(entry) {
		t.mu.Unlock()
		return fmt.Errorf("task outcome is not retryable or its library is busy")
	}
	newID := config.NewID()
	operation := models.TaskOperation(entry.Operation)
	var forgeInput models.ForgeDownloadVersionInput
	forgeRetryAccepted := false
	if operation == models.TaskOperationForgeInstall {
		var ok bool
		forgeInput, ok = t.state.ForgeRetryInput(entry.ClientAttemptID)
		if !ok || forgeInput.LibraryID != entry.LibraryID {
			t.mu.Unlock()
			return fmt.Errorf("original Forge install target is unavailable")
		}
		if t.forgeRetries == nil {
			t.forgeRetries = make(map[taskHistoryKey]bool)
		}
		t.forgeRetries[key] = true
		defer func() {
			if !forgeRetryAccepted {
				t.mu.Lock()
				delete(t.forgeRetries, key)
				t.mu.Unlock()
			}
		}()
	}
	workspace := t.state.Workspace()
	generation := t.state.Generation()
	if workspace != nil && (workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != entry.LibraryID) {
		t.mu.Unlock()
		return fmt.Errorf("library changed before retry admission")
	}
	t.mu.Unlock()
	var attempt uiapp.TaskAttempt
	var err error
	if workspace != nil {
		attempt, err = t.state.BeginTaskForWorkspace(generation, newID, entry.LibraryID, operation)
	} else {
		attempt, err = t.state.BeginTask(newID, entry.LibraryID, operation)
	}
	if err != nil {
		t.setRetryError(err)
		return err
	}
	if t.beforeRetryDispatch != nil {
		t.beforeRetryDispatch()
	}
	// Admission and dispatch are separate boundaries. Do not send an attempt
	// admitted against a workspace generation that recovery has since replaced.
	t.recoveryDispatchMu.Lock()
	defer t.recoveryDispatchMu.Unlock()
	if t.state.Generation() != generation {
		t.state.ForgetTaskAttempt(attempt.ClientAttemptID)
		err = fmt.Errorf("session changed before retry dispatch")
		t.setRetryError(err)
		return err
	}
	if t.afterRetryCheck != nil {
		t.afterRetryCheck()
	}

	var accepted *models.OperationAccepted
	switch operation {
	case models.TaskOperationCacheRebuild:
		accepted, err = t.backend.RebuildLibraryCache(models.RebuildLibraryCacheInput{TaskID: newID, LibraryID: entry.LibraryID, ClientAttemptID: attempt.ClientAttemptID})
	case models.TaskOperationForgeInstall:
		current := t.state.Workspace()
		if current == nil || current.ActiveLibraryID == nil || *current.ActiveLibraryID != entry.LibraryID {
			t.state.ForgetTaskAttempt(attempt.ClientAttemptID)
			err = fmt.Errorf("library changed before Forge retry dispatch")
			t.setRetryError(err)
			return err
		}
		forgeInput.TaskID, forgeInput.ClientAttemptID = newID, attempt.ClientAttemptID
		forgeInput.RefreshMetadata = true
		accepted, err = t.backend.ForgeDownloadVersion(forgeInput)
	}
	if err != nil {
		var coded *models.Error
		if errors.As(err, &coded) {
			if coded.Code == models.ClientAttemptConflict {
				t.state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
			} else {
				t.state.ForgetTaskAttempt(attempt.ClientAttemptID)
			}
		} else {
			t.state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
		}
		t.setRetryError(err)
		return err
	}
	if accepted == nil || !accepted.Accepted {
		t.state.ForgetTaskAttempt(attempt.ClientAttemptID)
		err = fmt.Errorf("backend did not accept retry")
		t.setRetryError(err)
		return err
	}
	if !t.state.AdoptReceipt(attempt.ClientAttemptID, *accepted) {
		t.state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
		err = fmt.Errorf("backend returned an invalid retry receipt")
		t.setRetryError(err)
		return err
	}
	if operation == models.TaskOperationForgeInstall {
		forgeRetryAccepted = true // Keep the original outcome in session history.
	} else {
		t.dismissHistoryRow(key)
	}
	t.mu.Lock()
	t.actionFailure = taskActionFailure{}
	t.mu.Unlock()
	return nil
}

func (t *TaskCenter) setRetryError(err error) {
	t.mu.Lock()
	t.actionFailure = taskActionFailure{err: err}
	t.mu.Unlock()
}

func taskOperationText(messages locales.Messages, operation logic.TaskOperation) string {
	switch operation {
	case "sync":
		return messages.LibraryTaskHistoryOperationSync()
	case "install":
		return messages.LibraryTaskHistoryOperationUpload()
	case "forge_install":
		return messages.LibraryTaskHistoryOperationDownload()
	case "cache_rebuild":
		return messages.LibraryTaskHistoryOperationCacheRebuild()
	default:
		return messages.LibraryTaskHistoryOperationUnknown()
	}
}

func taskStatusText(messages locales.Messages, status string) string {
	switch status {
	case "success":
		return messages.LibraryTaskHistoryStatusSuccess()
	case "partial_failure":
		return messages.LibraryTaskHistoryStatusPartialFailure()
	case "failure":
		return messages.LibraryTaskHistoryStatusFailure()
	case "cancelled":
		return messages.LibraryTaskHistoryStatusCancelled()
	default:
		return messages.LibraryTaskHistoryStatusUnknown()
	}
}

type taskActionFailure struct {
	err    error
	cancel bool
}

func (failure taskActionFailure) text(messages locales.Messages) string {
	if failure.cancel {
		return messages.TaskCenterCancelError(failure.err.Error())
	}
	var coded *models.Error
	if errors.As(failure.err, &coded) && coded.Code == models.ForgeRetryEndpointChanged {
		return messages.TaskCenterForgeRetryEndpointChanged()
	}
	return messages.TaskCenterRetryError(failure.err.Error())
}

func taskCauseText(messages locales.Messages, cause string) string {
	switch models.SyncCause(cause) {
	case models.SyncCauseDiscovery:
		return messages.LibrarySyncCauseDiscovery()
	case models.SyncCauseInitialPersistence:
		return messages.LibrarySyncCauseInitialPersistence()
	case models.SyncCauseDeployment:
		return messages.LibrarySyncCauseDeployment()
	case models.SyncCauseFinalPersistence:
		return messages.LibrarySyncCauseFinalPersistence()
	case models.SyncCauseDiskStateUncertain:
		return messages.LibrarySyncCauseDiskStateUncertain()
	default:
		return ""
	}
}

func taskProgressLogs(items []models.TaskProgressLog) []logic.TaskProgressLog {
	logs := make([]logic.TaskProgressLog, 0, len(items))
	for _, item := range items {
		logs = append(logs, logic.TaskProgressLog{Level: string(item.Level), Code: item.Code, Message: item.Message})
	}
	return logs
}

// Claim the exact Forge attempt before the backend call. Until the backend's
// terminal event arrives the last progress frame can still advertise Cancel.
func (t *TaskCenter) beginForgeCancel(clicked uiapp.TaskAttempt) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || clicked.ClientAttemptID == "" || t.forgeCancelPending[clicked.ClientAttemptID] {
		return false
	}
	for _, current := range t.state.TaskAttempts() {
		if current.ClientAttemptID == clicked.ClientAttemptID && current.TaskID == clicked.TaskID &&
			current.LibraryID == clicked.LibraryID && current.ExecutionID == clicked.ExecutionID &&
			current.Operation == models.TaskOperationForgeInstall && cancellableTask(current) {
			if t.forgeCancelPending == nil {
				t.forgeCancelPending = make(map[string]bool)
			}
			t.forgeCancelPending[clicked.ClientAttemptID] = true
			return true
		}
	}
	return false
}

func cancellableTask(task uiapp.TaskAttempt) bool {
	return task.CancellationKnown && task.Cancellable && !task.Completed && !task.Unknown && !isTerminalTaskStage(task.Stage)
}

func taskStageText(messages locales.Messages, stage models.TaskProgressStage) string {
	switch stage {
	case models.TaskStageTaskStarted:
		return messages.LibraryTaskStageStarted()
	case models.TaskStageTaskCompleted:
		return messages.LibraryTaskStageCompleted()
	case models.TaskStageTaskPartialFailure:
		return messages.LibraryTaskStagePartialFailure()
	case models.TaskStageTaskFailed:
		return messages.LibraryTaskStageFailed()
	case models.TaskStageTaskCancelled:
		return messages.LibraryTaskStageCancelled()
	case models.TaskStageSyncPlan:
		return messages.LibraryTaskStageSyncPlan()
	case models.TaskStageSyncPreflight:
		return messages.LibraryTaskStageSyncPreflight()
	case models.TaskStageSyncCleanup:
		return messages.LibraryTaskStageSyncCleanup()
	case models.TaskStageSyncDeploy:
		return messages.LibraryTaskStageSyncDeploy()
	case models.TaskStageSyncPersist:
		return messages.LibraryTaskStageSyncPersist()
	case models.TaskStageInstallArchives:
		return messages.LibraryTaskStageInstallArchives()
	case models.TaskStageInstallArchiveStage:
		return messages.LibraryTaskStageInstallArchive()
	case models.TaskStageInstallCommit:
		return messages.LibraryTaskStageInstallCommit()
	case models.TaskStageForgeMetadata:
		return messages.LibraryTaskStageForgeMetadata()
	case models.TaskStageForgeVersions:
		return messages.LibraryTaskStageForgeVersions()
	case models.TaskStageForgeDownload:
		return messages.LibraryTaskStageForgeDownload()
	case models.TaskStageForgeSizeVerification:
		return messages.LibraryTaskStageForgeSize()
	case models.TaskStageForgeParentValidation:
		return messages.LibraryTaskStageForgeParent()
	case models.TaskStageForgeStage:
		return messages.LibraryTaskStageForgeStage()
	case models.TaskStageForgeInstall:
		return messages.LibraryTaskStageForgeInstall()
	case models.TaskStageCacheNormalize:
		return messages.LibraryTaskStageCacheNormalize()
	case models.TaskStageCacheScan:
		return messages.LibraryTaskStageCacheScan()
	case models.TaskStageCachePersist:
		return messages.LibraryTaskStageCachePersist()
	default:
		return messages.LibraryTaskStageUnknown()
	}
}

func taskLogText(messages locales.Messages, code string) string {
	switch code {
	case "task_completed":
		return messages.TaskCenterLogCompleted()
	case "task_partial_failure":
		return messages.TaskCenterLogPartialFailure()
	case "task_failed":
		return messages.TaskCenterLogFailed()
	default:
		return ""
	}
}
