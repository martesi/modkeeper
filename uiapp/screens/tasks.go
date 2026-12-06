package screens

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/i18n"
	"github.com/martes/modkeeper/uiapp/logic"
)

// TaskCenter persists history and adapts commands. Active attempts and their
// progress belong to the session state owner.
type TaskCenter struct {
	mu                  sync.Mutex
	bus                 *uiapp.EventBus
	state               *uiapp.SessionState
	history             []logic.TaskHistoryEntry
	latest              string
	store               TaskHistoryStore
	backend             uiapp.Backend
	storageError        string
	retryError          string
	liveDetails         map[string][]string
	liveCauses          map[string]string
	logOpen             map[string]bool
	beforeRetryDispatch func()
	afterRetryCheck     func()
	recoveryDispatchMu  sync.Mutex
	retrying            map[string]bool
}

func NewTaskCenter(bus *uiapp.EventBus, store TaskHistoryStore, backend uiapp.Backend) (*TaskCenter, error) {
	t := &TaskCenter{bus: bus, store: store, backend: backend}
	if bus != nil {
		t.state = bus.SessionState()
	} else {
		t.state = uiapp.NewSessionState()
	}
	if store != nil {
		entries, err := store.Load()
		if err != nil {
			return nil, fmt.Errorf("load task history: %w", err)
		}
		t.history = safeHistory(entries)
	}
	if bus != nil {
		bus.Observe(t.processEvent)
	}
	t.restoreAttemptHistory()
	return t, nil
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
	// Session state is updated synchronously before event observers run. Apply
	// unresolved outcomes without replaying an older reset over newer state.
	for _, attempt := range t.state.TaskAttempts() {
		if attempt.ClientAttemptID != "" && attempt.Unknown && !attempt.Completed {
			t.recordAttempt(attempt, models.TaskStageTaskFailed)
		}
	}
}

func (t *TaskCenter) restoreAttemptHistory() {
	for _, attempt := range t.state.TaskAttempts() {
		if attempt.ClientAttemptID != "" && attempt.Completed {
			t.recordAttempt(attempt, attempt.Stage)
		} else if attempt.ClientAttemptID != "" && attempt.Unknown {
			t.recordAttempt(attempt, models.TaskStageTaskFailed)
		}
	}
}

func (t *TaskCenter) processEvent(event uiapp.Event) {
	if event.Kind == uiapp.EventReset {
		t.ProcessPending()
		var reset struct {
			Reason    string                   `json:"reason"`
			Workspace *models.LibraryWorkspace `json:"workspace"`
		}
		if json.Unmarshal(event.Data, &reset) == nil && reset.Workspace == nil && (reset.Reason == "future_cursor" || reset.Reason == "replay_expired") {
			t.refreshWorkspace()
		}
		return
	}
	if event.Kind == uiapp.EventWorkspace {
		var outcome models.WorkspaceEvent
		if json.Unmarshal(event.Data, &outcome) != nil || outcome.TaskID == "" {
			return
		}
		details := workspaceOutcomeDetails(outcome)
		if len(details) > 0 {
			t.mu.Lock()
			if t.liveDetails == nil {
				t.liveDetails = make(map[string][]string)
			}
			t.liveDetails[outcome.TaskID] = details
			if cause := safeSyncCause(outcome.Cause); cause != "" {
				if t.liveCauses == nil {
					t.liveCauses = make(map[string]string)
				}
				t.liveCauses[outcome.TaskID] = cause
				for i := range t.history {
					if t.history[i].TaskID == outcome.TaskID {
						t.history[i].Cause = cause
						t.saveHistoryLocked()
						break
					}
				}
			}
			t.mu.Unlock()
		}
		return
	}
	if event.Kind != uiapp.EventProgress {
		return
	}
	var progress models.TaskProgressEvent
	if json.Unmarshal(event.Data, &progress) != nil {
		return
	}
	t.state.AdoptLegacyProgress(progress)
	if models.TaskProgressKind(progress.Kind) == models.TaskProgressCompleted || isTerminalTaskStage(progress.Stage) {
		for _, attempt := range t.state.TaskAttempts() {
			if attempt.TaskID == progress.TaskID && attempt.ClientAttemptID != "" && attempt.Completed {
				t.recordAttempt(attempt, progress.Stage)
			}
		}
	}
}

func isTerminalTaskStage(stage models.TaskProgressStage) bool {
	return stage == models.TaskStageTaskCompleted || stage == models.TaskStageTaskPartialFailure || stage == models.TaskStageTaskFailed || stage == models.TaskStageTaskCancelled
}

func (t *TaskCenter) recordAttempt(attempt uiapp.TaskAttempt, stage models.TaskProgressStage) {
	status := "unknown"
	if attempt.Completed {
		status = "success"
		if stage == models.TaskStageTaskPartialFailure {
			status = "partial_failure"
		} else if stage == models.TaskStageTaskFailed {
			status = "failure"
		} else if stage == models.TaskStageTaskCancelled {
			status = "cancelled"
		}
	}
	logs := make([]logic.TaskProgressLog, 0, len(attempt.Logs))
	for _, item := range attempt.Logs {
		logs = append(logs, logic.TaskProgressLog{Level: string(item.Level), Code: item.Code, Message: item.Message})
	}
	entry := logic.TaskHistoryEntry{TaskID: attempt.TaskID, LibraryID: attempt.LibraryID, Operation: logic.TaskOperation(attempt.Operation), Status: status, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), LogTail: logic.SanitizeTaskLogs(logs)}
	t.mu.Lock()
	defer t.mu.Unlock()
	if cause := t.liveCauses[entry.TaskID]; cause != "" {
		entry.Cause = cause
	}
	for _, existing := range t.history {
		if existing.TaskID == entry.TaskID && existing.Status == entry.Status {
			return
		}
	}
	t.history = logic.AppendTaskHistory(entry, t.history)
	if attempt.Completed {
		t.latest = attempt.TaskID
	}
	t.saveHistoryLocked()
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
func (t *TaskCenter) Dismiss(taskID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.history[:0]
	for _, item := range t.history {
		if item.TaskID != taskID {
			out = append(out, item)
		}
	}
	t.history = out
	t.saveHistoryLocked()
}
func (t *TaskCenter) ClearHistory() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.history = nil
	t.saveHistoryLocked()
}

func (t *TaskCenter) saveHistoryLocked() {
	t.history = safeHistory(t.history)
	if t.store == nil {
		return
	}
	if err := t.store.Save(t.history); err != nil {
		t.storageError = "Could not save task history: " + err.Error()
	} else {
		t.storageError = ""
	}
}

func (t *TaskCenter) canRetryLocked(entry logic.TaskHistoryEntry) bool {
	if t.backend == nil || entry.Status != "failure" {
		return false
	}
	// Cache rebuild is idempotent and needs no private input. Other operation
	// retries require outcome details or source paths that history must not keep.
	if entry.Operation != "cache_rebuild" {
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
	for _, entry := range t.history {
		if entry.TaskID == taskID {
			return t.canRetryLocked(entry)
		}
	}
	return false
}

// Retry registers a fresh ID before asking the backend to accept the retry.
// The failed history entry remains unless the backend accepts the command.
func (t *TaskCenter) Retry(taskID string) error {
	t.mu.Lock()
	var entry *logic.TaskHistoryEntry
	for i := range t.history {
		if t.history[i].TaskID == taskID {
			copy := t.history[i]
			entry = &copy
			break
		}
	}
	if entry == nil || !t.canRetryLocked(*entry) {
		t.mu.Unlock()
		return fmt.Errorf("task outcome is not retryable or its library is busy")
	}
	newID := config.NewID()
	operation := models.TaskOperation(entry.Operation)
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
	t.Dismiss(taskID)
	t.mu.Lock()
	t.retryError = ""
	t.mu.Unlock()
	return nil
}

func (t *TaskCenter) setRetryError(err error) {
	t.mu.Lock()
	t.retryError = "Could not retry task: " + err.Error()
	t.mu.Unlock()
}

func taskOperationText(operation logic.TaskOperation) string {
	switch operation {
	case "sync":
		return i18n.T("library.task.history.operation.sync")
	case "install":
		return i18n.T("library.task.history.operation.upload")
	case "forge_install":
		return i18n.T("library.task.history.operation.download")
	case "cache_rebuild":
		return i18n.T("library.task.history.operation.cacheRebuild")
	default:
		return i18n.T("library.task.history.operation.unknown")
	}
}

func taskStatusText(status string) string {
	switch status {
	case "success":
		return i18n.T("library.task.history.status.success")
	case "partial_failure":
		return i18n.T("library.task.history.status.partialFailure")
	case "failure":
		return i18n.T("library.task.history.status.failure")
	case "cancelled":
		return i18n.T("library.task.history.status.cancelled")
	default:
		return i18n.T("library.task.history.status.unknown")
	}
}

func taskCauseText(cause string) string {
	key := map[string]string{
		"discovery":            "library.sync.cause.discovery",
		"initial_persistence":  "library.sync.cause.initialPersistence",
		"deployment":           "library.sync.cause.deployment",
		"final_persistence":    "library.sync.cause.finalPersistence",
		"disk_state_uncertain": "library.sync.cause.diskStateUncertain",
	}[cause]
	if key == "" {
		return ""
	}
	return i18n.T(key)
}

// The reference history rows sit on 1.4× body leading and 4/3× small-text
// leading. Apply that leading only to the history rows, leaving the shared
// fonts and every other screen's text metrics untouched.
const (
	taskHistoryBodyLeading  = 1.4
	taskHistorySmallLeading = 4.0 / 3
)

// taskWrappedDetail lays a history detail out as words in a wrapping row.
// The line breaks follow the room the entry gives the detail, the way the
// reference paragraphs do, instead of following text measurement alone.
func taskWrappedDetail(c *ui.Context, theme *ui.Theme, text string) {
	ui.Row(c).Wrap().GapX(theme.Space(1)).GapY(theme.Space(1) / 2).Grow(1).MinWidth(0).
		FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistoryBodyLeading).Label(text).Children(func() {
		for _, word := range strings.Fields(text) {
			ui.Text(c, word)
		}
	})
}

func taskTimestampText(value string) string {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return ""
	}
	return parsed.UTC().Format("Jan 2, 2006, 3:04 PM")
}

func (t *TaskCenter) libraryName(libraryID string) string {
	if t.backend == nil {
		return libraryID
	}
	workspace, err := t.backend.GetLibraryWorkspace()
	if err != nil || workspace == nil {
		return libraryID
	}
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == libraryID && library.Summary.Name != "" {
			return library.Summary.Name
		}
	}
	return libraryID
}

func (t *TaskCenter) toggleLog(taskID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.logOpen == nil {
		t.logOpen = make(map[string]bool)
	}
	t.logOpen[taskID] = !t.logOpen[taskID]
}

func (t *TaskCenter) View(c *ui.Context) {
	active := t.activeAttempts()
	traceTasks := make([]map[string]any, 0, len(active))
	for _, task := range active {
		traceTasks = append(traceTasks, map[string]any{
			"taskId": task.TaskID, "libraryId": task.LibraryID,
			"operation": string(task.Operation), "stage": string(task.Stage),
			"completed": task.Completed, "unknown": task.Unknown,
			"percent": task.Percent,
		})
	}
	t.mu.Lock()
	history := append([]logic.TaskHistoryEntry(nil), t.history...)
	latest := t.latest
	storageError := t.storageError
	retryError := t.retryError
	liveDetails := make(map[string][]string, len(t.liveDetails))
	for taskID, details := range t.liveDetails {
		liveDetails[taskID] = append([]string(nil), details...)
	}
	logOpen := make(map[string]bool, len(t.logOpen))
	for taskID, open := range t.logOpen {
		logOpen[taskID] = open
	}
	retryable := make(map[string]bool, len(history))
	for _, entry := range history {
		retryable[entry.TaskID] = t.canRetryLocked(entry)
	}
	t.mu.Unlock()
	traceHistory := make([]map[string]any, 0, len(history))
	for _, entry := range history {
		traceHistory = append(traceHistory, map[string]any{
			"taskId": entry.TaskID, "libraryId": entry.LibraryID,
			"operation": string(entry.Operation), "status": entry.Status,
		})
	}
	uiapp.JourneyTrace("tasks.state", map[string]any{
		"active": traceTasks, "history": traceHistory, "latest": latest,
	})
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(theme.Space(3)).Children(func() {
		if len(active) > 0 {
			ui.Text(c, fmt.Sprintf("Active tasks (%d)", len(active))).FontWeight(500)
		}
		if latest != "" {
			ui.Text(c, "Latest task completed")
		}
		for _, task := range active {
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, string(task.Operation)+" · "+string(task.Stage))
				if cancellableTask(task) {
					cancel := ui.Button(c, "Cancel "+task.TaskID)
					uiapp.JourneyTraceElement("tasks.cancel."+task.TaskID, cancel)
					if cancel.Clicked() {
						go func(task uiapp.TaskAttempt) {
							if t.backend != nil {
								if err := t.backend.CancelTask(task.TaskID, task.LibraryID); err != nil {
									t.mu.Lock()
									t.retryError = "Could not cancel task: " + err.Error()
									t.mu.Unlock()
								}
							}
							c.Invalidate()
						}(task)
					}
				}
			})
			for _, item := range logic.SanitizeTaskLogs(taskProgressLogs(task.Logs)) {
				if item.Message != "" {
					ui.Text(c, item.Message)
				}
			}
			for _, detail := range liveDetails[task.TaskID] {
				ui.Text(c, detail)
			}
			if task.Percent == nil {
				uiapp.MKProgress(c, uiapp.Light(), "Working", -1)
			} else {
				uiapp.MKProgress(c, uiapp.Light(), "Working", *task.Percent)
			}
		}
		historyMinHeight := float32(0)
		if len(history) > 0 {
			historyMinHeight = 255
		}
		ui.Column(c).FillWidth().MinHeight(historyMinHeight).Padding(theme.Space(3)).Gap(theme.Space(2)).
			Radius(theme.Radius).Background(theme.Surface).Border(1, theme.Border).
			Label("task-center.history").Children(func() {
			ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Recent tasks").FontWeight(500)
				if len(history) > 0 && ui.PrimaryButton(c, "Clear all").Label("Clear task history").Clicked() {
					t.ClearHistory()
				}
			})
			if len(history) == 0 {
				ui.Text(c, "No events yet.").TextColor(theme.TextMuted)
			}
			for _, item := range history {
				entry := item
				operation := taskOperationText(entry.Operation)
				libraryName := t.libraryName(entry.LibraryID)
				timestamp := taskTimestampText(entry.Timestamp)
				logs := logic.SanitizeTaskLogs(entry.LogTail)
				ui.Column(c).FillWidth().Gap(4).Padding(10).Radius(6).Border(1, theme.Border).
					Label("task-history." + entry.TaskID).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
								ui.Column(c).Gap(2).Grow(1).MinWidth(0).Label("task-history.title." + entry.TaskID).Children(func() {
									ui.Text(c, operation+" · "+i18n.T("library.task.library", libraryName)).FontWeight(500).LineHeight(taskHistoryBodyLeading)
									ui.Row(c).Gap(4).AlignItems(ui.Baseline).Children(func() {
										if timestamp != "" {
											ui.Row(c).Shrink(0).Label("task.timestamp").Children(func() {
												ui.Text(c, timestamp).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistorySmallLeading).SingleLine()
											})
										}
										ui.Row(c).Shrink(0).Label("task.status").Children(func() {
											ui.Text(c, taskStatusText(entry.Status)).FontSize(uiapp.Light().FontSmall).TextColor(theme.TextMuted).LineHeight(taskHistorySmallLeading).SingleLine()
										})
									})
								})
								if retryable[entry.TaskID] {
									t.mu.Lock()
									busy := t.retrying[entry.TaskID]
									t.mu.Unlock()
									if ui.Button(c, "Retry "+entry.TaskID).Disabled(busy).Clicked() {
										t.mu.Lock()
										if t.retrying == nil {
											t.retrying = make(map[string]bool)
										}
										t.retrying[entry.TaskID] = true
										t.mu.Unlock()
										go func(taskID string) {
											_ = t.Retry(taskID)
											t.mu.Lock()
											delete(t.retrying, taskID)
											t.mu.Unlock()
											c.Invalidate()
										}(entry.TaskID)
									}
								}
							})
							if cause := taskCauseText(entry.Cause); cause != "" {
								ui.Row(c).Label("task.cause").Children(func() {
									taskWrappedDetail(c, theme, cause)
								})
							}
							if len(logs) > 0 {
								label := i18n.T("library.task.history.log", len(logs))
								caret := "▸"
								if logOpen[entry.TaskID] {
									label = fmt.Sprintf("Hide log (%d)", len(logs))
									caret = "▾"
								}
								summary := caret + " " + label
								if ui.ButtonBase(c).Label("Toggle task log "+entry.TaskID).Tooltip(label).
									Justify(ui.Start).Shrink(0).Size(float32(len(label))*7+20, 18).TextColor(theme.TextMuted).
									Children(func() { ui.Text(c, summary).SingleLine() }).Clicked() {
									t.toggleLog(entry.TaskID)
								}
								if logOpen[entry.TaskID] {
									ui.Row(c).FillWidth().Padding(0, 0, 0, 16).Children(func() {
										ui.Column(c).FillWidth().Gap(4).Children(func() {
											for i, log := range logs {
												message := log.Message
												if log.Level == "warn" {
													message = i18n.T("library.task.logWarning") + ": " + message
												} else if log.Level == "error" {
													message = i18n.T("library.task.logError") + ": " + message
												}
												ui.Row(c).Label(fmt.Sprintf("task.logline.%d", i)).Children(func() {
													taskWrappedDetail(c, theme, message)
												})
											}
										})
									})
								}
							}
							for _, detail := range liveDetails[entry.TaskID] {
								ui.Text(c, detail)
							}
						})
						dismissLabel := i18n.T("library.task.history.dismiss", operation, libraryName)
						ui.Row(c).Shrink(0).Label("task.dismiss." + entry.TaskID).Children(func() {
							if ui.ButtonBase(c).Label(dismissLabel).Tooltip(dismissLabel).Size(28, 28).Center().Radius(theme.Radius).Children(func() {
								ui.Text(c, "×").TextColor(theme.TextMuted)
							}).Clicked() {
								t.Dismiss(entry.TaskID)
							}
						})
					})
				})
			}
		})
		if storageError != "" {
			ui.Text(c, storageError)
		}
		if retryError != "" {
			ui.Text(c, retryError)
		}
	})
}

func taskProgressLogs(items []models.TaskProgressLog) []logic.TaskProgressLog {
	logs := make([]logic.TaskProgressLog, 0, len(items))
	for _, item := range items {
		logs = append(logs, logic.TaskProgressLog{Level: string(item.Level), Code: item.Code, Message: item.Message})
	}
	return logs
}

func cancellableTask(task uiapp.TaskAttempt) bool {
	if task.Completed || task.Unknown || isTerminalTaskStage(task.Stage) {
		return false
	}
	// These capabilities mirror task admission in backend/library: sync and
	// archive install tasks receive a live cancel context; cache rebuild and
	// Forge download are explicitly admitted as non-cancellable.
	switch task.Operation {
	case models.TaskOperationSync, models.TaskOperationInstall:
		return true
	default:
		return false
	}
}

func workspaceOutcomeDetails(outcome models.WorkspaceEvent) []string {
	var details []string
	switch outcome.Type {
	case models.WorkspaceEventModInstallCompleted:
		failures, ok := outcome.Failures.([]models.ArchiveFailure)
		if !ok {
			return nil
		}
		for _, failure := range failures {
			name := logic.ArchiveBasename(failure.ArchivePath)
			code := failure.Error.Code
			if name == "" {
				name = "Archive"
			}
			if code == "" {
				code = "Install failed"
			}
			details = append(details, name+": "+code)
		}
	case models.WorkspaceEventSyncCompleted:
		if cause := safeSyncCause(outcome.Cause); cause != "" {
			details = append(details, "Sync cause: "+cause)
		}
	}
	return details
}

func safeSyncCause(cause models.SyncCause) string {
	switch cause {
	case models.SyncCauseDiscovery, models.SyncCauseInitialPersistence, models.SyncCauseDeployment, models.SyncCauseFinalPersistence, models.SyncCauseDiskStateUncertain:
		return string(cause)
	default:
		return ""
	}
}
