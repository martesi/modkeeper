package logic

import (
	"sort"
	"strings"
	"time"
)

const TaskHistoryLimit = 50
const TaskHistoryLogLimit = 20

// TaskOperation identifies a task type retained in presentation history.
type TaskOperation string

// TaskProgressLog contains safe task progress data. History replaces messages from an allowlist.
type TaskProgressLog struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TaskHistoryEntry is the sanitized presentation summary for one completed task.
type TaskHistoryEntry struct {
	TaskID          string            `json:"taskId"`
	ClientAttemptID string            `json:"clientAttemptId,omitempty"`
	Timestamp       string            `json:"timestamp"`
	Operation       TaskOperation     `json:"operation"`
	LibraryID       string            `json:"libraryId"`
	Status          string            `json:"status"`
	LogTail         []TaskProgressLog `json:"logTail"`
	Cause           string            `json:"cause,omitempty"`
}

var safeHistoryLogs = map[string]TaskProgressLog{
	"task_completed":       {Level: "info", Code: "task_completed", Message: "Operation completed"},
	"task_partial_failure": {Level: "warn", Code: "task_partial_failure", Message: "Operation completed with some failures"},
	"task_failed":          {Level: "error", Code: "task_failed", Message: "Operation failed"},
}

// SanitizeTaskLogs keeps only the newest allowlisted, fixed-message logs.
func SanitizeTaskLogs(logs []TaskProgressLog) []TaskProgressLog {
	if len(logs) > TaskHistoryLogLimit {
		logs = logs[len(logs)-TaskHistoryLogLimit:]
	}
	out := make([]TaskProgressLog, 0, len(logs))
	for _, log := range logs {
		if safe, ok := safeHistoryLogs[log.Code]; ok {
			out = append(out, safe)
		}
	}
	return out
}

// NormalizeTaskHistoryEntry drops unsafe identities or timestamps and sanitizes enums and logs.
func NormalizeTaskHistoryEntry(entry TaskHistoryEntry) (TaskHistoryEntry, bool) {
	if !safeIdentifier(entry.TaskID) || !safeIdentifier(entry.LibraryID) {
		return TaskHistoryEntry{}, false
	}
	if entry.ClientAttemptID != "" && !safeIdentifier(entry.ClientAttemptID) {
		entry.ClientAttemptID = ""
	}
	t, ok := parseDateTimestamp(entry.Timestamp)
	if !ok {
		return TaskHistoryEntry{}, false
	}
	entry.Timestamp = t.UTC().Format("2006-01-02T15:04:05.000Z")
	switch entry.Operation {
	case "sync", "install", "forge_install", "cache_rebuild":
	default:
		entry.Operation = "unknown"
	}
	switch entry.Status {
	case "success", "partial_failure", "failure", "cancelled", "unknown":
	default:
		entry.Status = "unknown"
	}
	switch entry.Cause {
	case "", "discovery", "initial_persistence", "deployment", "final_persistence", "disk_state_uncertain":
	default:
		entry.Cause = ""
	}
	entry.LogTail = SanitizeTaskLogs(entry.LogTail)
	return entry, true
}

// parseDateTimestamp accepts the finite ISO-like Date.parse inputs used by the
// frontend and always normalizes them to UTC with millisecond precision.
func parseDateTimestamp(value string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t.UTC(), true
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05.999999999Z07:00", "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// NormalizeHistory validates, orders newest-first, and bounds persisted history.
func NormalizeHistory(entries []TaskHistoryEntry) []TaskHistoryEntry {
	out := make([]TaskHistoryEntry, 0, min(len(entries), TaskHistoryLimit))
	for _, e := range entries {
		if n, ok := NormalizeTaskHistoryEntry(e); ok {
			out = append(out, n)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp > out[j].Timestamp })
	if len(out) > TaskHistoryLimit {
		out = out[:TaskHistoryLimit]
	}
	return out
}

// AppendTaskHistory prepends a normalized entry, replacing only its own attempt.
func AppendTaskHistory(entry TaskHistoryEntry, existing []TaskHistoryEntry) []TaskHistoryEntry {
	n, ok := NormalizeTaskHistoryEntry(entry)
	if !ok {
		if len(existing) > TaskHistoryLimit {
			return existing[:TaskHistoryLimit]
		}
		return append([]TaskHistoryEntry(nil), existing...)
	}
	items := []TaskHistoryEntry{n}
	for _, e := range existing {
		if e.TaskID != n.TaskID || e.LibraryID != n.LibraryID || e.ClientAttemptID != n.ClientAttemptID {
			items = append(items, e)
		}
	}
	return NormalizeHistory(items)
}

type rememberedProgress struct {
	operation TaskOperation
	logs      []TaskProgressLog
}

// TaskHistoryRecorder keeps progress indexed by task ID so overlapping completions cannot cross.
// Jotai subscriptions and persistence remain in the UI adapter; this type is the pure association rule.
type TaskHistoryRecorder struct {
	progress map[string]rememberedProgress
	order    []string
}

// NewTaskHistoryRecorder creates an empty bounded progress recorder.
func NewTaskHistoryRecorder() *TaskHistoryRecorder {
	return &TaskHistoryRecorder{progress: make(map[string]rememberedProgress)}
}

// Remember stores the operation and sanitized log tail for a pending task.
func (r *TaskHistoryRecorder) Remember(id string, operation TaskOperation, logs []TaskProgressLog) {
	if r.progress == nil {
		r.progress = make(map[string]rememberedProgress)
	}
	if _, exists := r.progress[id]; exists {
		for i, key := range r.order {
			if key == id {
				r.order = append(r.order[:i], r.order[i+1:]...)
				break
			}
		}
	}
	r.progress[id] = rememberedProgress{operation, SanitizeTaskLogs(logs)}
	r.order = append(r.order, id)
	if len(r.progress) > 100 {
		delete(r.progress, r.order[0])
		r.order = r.order[1:]
	}
}

// Complete applies remembered progress when explicit operation/log values are absent.
func (r *TaskHistoryRecorder) Complete(entry TaskHistoryEntry, logs []TaskProgressLog) TaskHistoryEntry {
	if p, ok := r.progress[entry.TaskID]; ok {
		if entry.Operation == "" {
			entry.Operation = p.operation
		}
		if logs == nil {
			logs = p.logs
		}
		delete(r.progress, entry.TaskID)
		for i, key := range r.order {
			if key == entry.TaskID {
				r.order = append(r.order[:i], r.order[i+1:]...)
				break
			}
		}
	}
	if entry.Operation == "" {
		entry.Operation = "unknown"
	}
	if logs != nil {
		entry.LogTail = logs
	}
	n, ok := NormalizeTaskHistoryEntry(entry)
	if ok {
		return n
	}
	return TaskHistoryEntry{TaskID: "unknown", LibraryID: "unknown", Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Operation: "unknown", Status: "unknown", LogTail: []TaskProgressLog{}}
}

func safeIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 128 || !isAlphaNum(value[0]) {
		return false
	}
	for _, c := range value {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("._:-", c)) {
			return false
		}
	}
	return true
}
func isAlphaNum(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}
