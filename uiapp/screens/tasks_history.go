package screens

import (
	"fmt"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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

func taskHistoryRowLabels(history []logic.TaskHistoryEntry) []string {
	count := make(map[string]int, len(history))
	for _, entry := range history {
		count[entry.TaskID]++
	}
	labels := make([]string, len(history))
	for i, entry := range history {
		labels[i] = entry.TaskID
		if count[entry.TaskID] > 1 {
			key := historyKey(entry)
			// "|" is not allowed in persisted task or library IDs.
			labels[i] = fmt.Sprintf("%s|%s|%s|%s|%s|%s", key.taskID, key.libraryID, key.attemptID, key.legacyTimestamp, key.legacyStatus, key.legacyOperation)
		}
	}
	return labels
}

type taskWorkspaceOutcome struct {
	details []string
	cause   string
}

func (t *TaskCenter) recordWorkspaceOutcome(outcome models.WorkspaceEvent) {
	details := workspaceOutcomeDetails(outcome)
	if len(details) == 0 {
		return
	}
	attemptID := outcomeAttemptID(t.state.TaskAttempts(), outcome)
	if attemptID == "" {
		return
	}
	cause := safeSyncCause(outcome.Cause)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.persistence.closed {
		return
	}
	if _, exists := t.outcomes[attemptID]; exists {
		return // Retransmissions cannot rewrite a completion's details.
	}
	t.outcomes[attemptID] = taskWorkspaceOutcome{details: details, cause: cause}
	if cause == "" {
		return
	}
	for i, entry := range t.history {
		if entry.ClientAttemptID == attemptID && entry.TaskID == outcome.TaskID && entry.LibraryID == outcome.LibraryID {
			t.history[i].Cause = cause
			t.queueHistorySaveLocked()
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
