package screens

import (
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/security"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

type taskHistoryKey struct {
	taskID, libraryID, attemptID  string
	legacyTimestamp, legacyStatus string
	legacyOperation               logic.TaskOperation
}

func historyKey(entry logic.TaskHistoryEntry) taskHistoryKey {
	key := taskHistoryKey{taskID: entry.TaskID, libraryID: entry.LibraryID, attemptID: entry.ClientAttemptID}
	if entry.ClientAttemptID == "" {
		// Existing history has no receipt. Do not let a new attempt replace it.
		key.legacyTimestamp, key.legacyStatus, key.legacyOperation = entry.Timestamp, entry.Status, entry.Operation
	}
	return key
}

type taskWorkspaceOutcome struct {
	archives  []taskArchiveFailure
	conflicts []taskConflict
	cause     string
}

func (t *TaskCenter) recordWorkspaceOutcome(outcome models.WorkspaceEvent) {
	record := workspaceTaskOutcome(outcome)
	if len(record.archives) == 0 && len(record.conflicts) == 0 && record.cause == "" {
		return
	}
	attemptID := outcomeAttemptID(t.state.TaskAttempts(), outcome)
	if attemptID == "" {
		return
	}
	cause := record.cause
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if _, exists := t.outcomes[attemptID]; exists {
		return // Retransmissions cannot rewrite a completion's details.
	}
	t.outcomes[attemptID] = record
	if cause == "" && len(record.conflicts) == 0 {
		return
	}
	for i, entry := range t.history {
		if entry.ClientAttemptID == attemptID && entry.TaskID == outcome.TaskID && entry.LibraryID == outcome.LibraryID {
			t.history[i].Cause = cause
			t.historyChangedLocked()
			break
		}
	}
}

func outcomeAttemptID(attempts []uiapp.TaskAttempt, outcome models.WorkspaceEvent) string {
	if outcome.TaskID == "" || outcome.LibraryID == "" {
		return ""
	}
	var matchingID string
	for _, attempt := range attempts {
		if attempt.TaskID != outcome.TaskID || attempt.LibraryID != outcome.LibraryID || attempt.ClientAttemptID == "" {
			continue
		}
		switch outcome.Type {
		case models.WorkspaceEventModInstallCompleted:
			if attempt.Operation != models.TaskOperationInstall && attempt.Operation != models.TaskOperationForgeInstall {
				continue
			}
		case models.WorkspaceEventSyncCompleted:
			if attempt.Operation != models.TaskOperationSync {
				continue
			}
		default:
			continue
		}
		if outcome.ClientAttemptID != "" && outcome.ClientAttemptID != attempt.ClientAttemptID ||
			outcome.ExecutionID != "" && outcome.ExecutionID != attempt.ExecutionID {
			continue
		}
		if matchingID != "" {
			return "" // Legacy task/library identity is ambiguous after reuse.
		}
		matchingID = attempt.ClientAttemptID
	}
	return matchingID
}

type taskConflict struct{ name, path string }

type taskArchiveFailure struct {
	name string
	code string
}

func workspaceTaskOutcome(outcome models.WorkspaceEvent) taskWorkspaceOutcome {
	var record taskWorkspaceOutcome
	switch outcome.Type {
	case models.WorkspaceEventModInstallCompleted:
		failures, _ := outcome.Failures.([]models.ArchiveFailure)
		for _, failure := range failures {
			record.archives = append(record.archives, taskArchiveFailure{
				name: logic.ArchiveBasename(failure.ArchivePath), code: failure.Error.Code,
			})
		}
	case models.WorkspaceEventSyncCompleted:
		record.cause = safeSyncCause(outcome.Cause)
		failures, _ := outcome.Failures.([]models.ModFailure)
		for _, failure := range failures {
			if failure.Error.Code == models.SyncConflict && security.ValidateModID(failure.ModID) == nil {
				name := failure.ModID
				for _, mod := range outcome.Workspace.ModsByLibraryID[outcome.LibraryID] {
					if mod.ID == failure.ModID && mod.Name != "" {
						name = mod.Name
						break
					}
				}
				record.conflicts = append(record.conflicts, taskConflict{name: name, path: security.SafeConflictPath(failure.RelativePath)})
			}
		}
	}
	return record
}

func (record taskWorkspaceOutcome) texts(messages locales.Messages, showCause bool) []string {
	var details []string
	if showCause && record.cause != "" {
		details = append(details, taskCauseText(messages, record.cause))
	}
	for _, conflict := range record.conflicts {
		if conflict.path == "" {
			details = append(details, messages.TaskCenterModConflict(conflict.name))
		} else {
			details = append(details, messages.TaskCenterModConflictPath(conflict.name, conflict.path))
		}
	}
	for _, failure := range record.archives {
		name := failure.name
		if name == "" {
			name = messages.LibraryTaskResultUnknownArchive()
		}
		reason := messages.TaskCenterArchiveFailed()
		switch failure.code {
		case models.ParseError:
			reason = messages.TaskCenterArchiveUnreadable()
		case models.UnhandledCompression:
			reason = messages.TaskCenterArchiveUnsupported()
		case models.FileOrDirectoryNotFound:
			reason = messages.TaskCenterArchiveMissing()
		case models.IOError:
			reason = messages.TaskCenterArchiveIO()
		}
		details = append(details, messages.TaskCenterArchiveError(name, reason))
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
