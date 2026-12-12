package logic

import (
	"strconv"
	"strings"
)

// TaskError is a backend-safe coded error without UI-specific formatting.
type TaskError struct {
	Code string `json:"code"`
	Data any    `json:"data,omitempty"`
}

// ArchiveFailure associates a failed archive path with its backend error.
type ArchiveFailure struct {
	ArchivePath string
	Error       TaskError
}

// InstallTaskOutcome summarizes submitted archive outcomes. DiskStateUncertain flags unknown counts.
type InstallTaskOutcome struct {
	TaskID             string
	LibraryID          string
	Failures           []ArchiveFailure
	FailedPaths        []string
	SubmittedCount     *int
	SuccessCount       *int
	DiskStateUncertain bool
}

type ModTaskFailure struct {
	ModID string
	Error TaskError
}
type SyncTaskOutcome struct {
	TaskID    string
	LibraryID string
	Failures  []ModTaskFailure
	Status    string
	Cause     string
	Succeeded bool
}
type CacheTaskOutcome struct {
	TaskID     string
	LibraryID  string
	CacheState string
	Message    *string
}

// ForgeParentGateFailure is a recognized, actionable Forge dependency failure.
type ForgeParentGateFailure struct {
	Kind             string
	ParentID         int
	ParentGUID       string
	Constraint       string
	InstalledVersion string
}

// ParseForgeParentGateFailure recognizes only the backend's stable ParseError messages.
func ParseForgeParentGateFailure(err TaskError) (ForgeParentGateFailure, bool) {
	if err.Code != "ParseError" {
		return ForgeParentGateFailure{}, false
	}
	message, ok := err.Data.(string)
	if !ok {
		return ForgeParentGateFailure{}, false
	}
	const parentPrefix = "Forge addon requires installed parent "
	if strings.HasPrefix(message, parentPrefix) {
		rest := strings.TrimPrefix(message, parentPrefix)
		idText, guidText, ok := strings.Cut(rest, " (")
		if ok && strings.HasSuffix(guidText, ")") {
			id, err := strconv.Atoi(idText)
			guid := strings.TrimSuffix(guidText, ")")
			if err == nil && id >= 0 && guid != "" && !strings.Contains(guid, ")") {
				return ForgeParentGateFailure{Kind: "missing", ParentID: id, ParentGUID: guid}, true
			}
		}
	}
	const missingPrefix = "Installed Forge parent "
	const missingSuffix = " has no recorded version"
	if strings.HasPrefix(message, missingPrefix) && strings.HasSuffix(message, missingSuffix) {
		return ForgeParentGateFailure{Kind: "missing-version", ParentGUID: strings.TrimSuffix(strings.TrimPrefix(message, missingPrefix), missingSuffix)}, true
	}
	const mismatchPrefix = "Forge addon requires parent "
	const mismatchMiddle = " at "
	const mismatchSuffix = ", installed version is "
	if strings.HasPrefix(message, mismatchPrefix) {
		rest := strings.TrimPrefix(message, mismatchPrefix)
		a, b, ok := strings.Cut(rest, mismatchMiddle)
		if ok {
			constraint, installed, ok := strings.Cut(b, mismatchSuffix)
			if ok {
				return ForgeParentGateFailure{Kind: "mismatch", ParentGUID: a, Constraint: constraint, InstalledVersion: installed}, true
			}
		}
	}
	return ForgeParentGateFailure{}, false
}

// DeriveArchiveOutcome counts failures against submitted occurrences, not unique paths.
func DeriveArchiveOutcome(failures []ArchiveFailure, submitted []string, taskID, libraryID string) InstallTaskOutcome {
	return DeriveArchiveOutcomeWithDiskState(failures, submitted, taskID, libraryID, false)
}

// DiskStateUncertain is independent backend state, not a consequence of unknown counts.
func DeriveArchiveOutcomeWithDiskState(failures []ArchiveFailure, submitted []string, taskID, libraryID string, diskStateUncertain bool) InstallTaskOutcome {
	paths := make([]string, 0, len(failures))
	seen := map[string]bool{}
	failedCounts := map[string]int{}
	submittedCounts := map[string]int{}
	for _, f := range failures {
		if !seen[f.ArchivePath] {
			paths = append(paths, f.ArchivePath)
			seen[f.ArchivePath] = true
		}
		failedCounts[f.ArchivePath]++
	}
	for _, p := range submitted {
		submittedCounts[p]++
	}
	var submittedCount, successCount *int
	if submitted != nil {
		n := len(submitted)
		submittedCount = &n
		consistent := true
		for p, n := range failedCounts {
			if submittedCounts[p] < n {
				consistent = false
				break
			}
		}
		if consistent {
			s := len(submitted) - len(failures)
			successCount = &s
		}
	}
	return InstallTaskOutcome{TaskID: taskID, LibraryID: libraryID, Failures: append([]ArchiveFailure(nil), failures...), FailedPaths: paths, SubmittedCount: submittedCount, SuccessCount: successCount, DiskStateUncertain: diskStateUncertain}
}

func DeriveSyncOutcome(failures []ModTaskFailure, libraryID, taskID, status, cause string) SyncTaskOutcome {
	switch status {
	case "success", "partial_failure", "failure", "cancelled":
	default:
		status = "unknown"
	}
	switch cause {
	case "", "discovery", "initial_persistence", "deployment", "final_persistence", "disk_state_uncertain":
	default:
		cause = ""
	}
	return SyncTaskOutcome{TaskID: taskID, LibraryID: libraryID, Failures: append([]ModTaskFailure(nil), failures...), Status: status, Cause: cause, Succeeded: status == "success"}
}

func DeriveCacheOutcome(state string, message *string, libraryID, taskID string) CacheTaskOutcome {
	return CacheTaskOutcome{TaskID: taskID, LibraryID: libraryID, CacheState: state, Message: message}
}

func StatusForInstallOutcome(outcome InstallTaskOutcome) string {
	if len(outcome.Failures) == 0 {
		return "success"
	}
	if outcome.SuccessCount == nil {
		return "unknown"
	}
	if *outcome.SuccessCount > 0 {
		return "partial_failure"
	}
	return "failure"
}
func StatusForSyncOutcome(outcome SyncTaskOutcome) string { return outcome.Status }
func StatusForCacheOutcome(outcome CacheTaskOutcome) string {
	if outcome.CacheState == "ready" {
		return "success"
	}
	if outcome.CacheState == "failed" {
		return "failure"
	}
	return "unknown"
}

func MakeTaskHistoryEntry(outcome any, operation TaskOperation, logs []TaskProgressLog, timestamp string) (TaskHistoryEntry, bool) {
	entry := TaskHistoryEntry{Operation: operation, Timestamp: timestamp, LogTail: logs}
	switch value := outcome.(type) {
	case InstallTaskOutcome:
		entry.TaskID, entry.LibraryID, entry.Status = value.TaskID, value.LibraryID, StatusForInstallOutcome(value)
		if entry.Operation == "" {
			entry.Operation = "install"
		}
	case SyncTaskOutcome:
		entry.TaskID, entry.LibraryID, entry.Status, entry.Cause = value.TaskID, value.LibraryID, StatusForSyncOutcome(value), value.Cause
		if entry.Operation == "" {
			entry.Operation = "sync"
		}
	case CacheTaskOutcome:
		entry.TaskID, entry.LibraryID, entry.Status = value.TaskID, value.LibraryID, StatusForCacheOutcome(value)
		if entry.Operation == "" {
			entry.Operation = "cache_rebuild"
		}
	default:
		return TaskHistoryEntry{}, false
	}
	return NormalizeTaskHistoryEntry(entry)
}

// ArchiveBasename returns a final path component for either platform separator.
func ArchiveBasename(path string) string {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return path
	}
	return parts[len(parts)-1]
}

// CanRetryFailedArchives allows retry only for a non-empty failure list on the active idle library.
func CanRetryFailedArchives(outcome InstallTaskOutcome, activeLibraryID string, busy bool) bool {
	if busy || outcome.LibraryID != activeLibraryID {
		return false
	}
	for _, p := range outcome.FailedPaths {
		if p != "" {
			return true
		}
	}
	return false
}

// FailureSummary returns basename-only failures and notes when submitted/disk state is uncertain.
func (o InstallTaskOutcome) FailureSummary() []string {
	items := make([]string, 0, len(o.FailedPaths)+1)
	for _, p := range o.FailedPaths {
		items = append(items, ArchiveBasename(p))
	}
	if o.DiskStateUncertain {
		items = append(items, "Some archive results are unknown because disk state could not be confirmed")
	}
	return items
}
