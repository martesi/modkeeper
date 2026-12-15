package logic

import (
	"fmt"
	"testing"
)

func TestAppendTaskHistoryBoundsAndReplacesDuplicateIDs(t *testing.T) {
	history := []TaskHistoryEntry{}
	for i := 0; i < TaskHistoryLimit+2; i++ {
		history = AppendTaskHistory(TaskHistoryEntry{TaskID: fmt.Sprintf("task-%d", i), LibraryID: "lib", Timestamp: "2026-01-01T00:00:00Z"}, history)
	}
	history = AppendTaskHistory(TaskHistoryEntry{TaskID: "task-10", LibraryID: "lib", Timestamp: "2026-12-01T00:00:00Z"}, history)
	if len(history) != TaskHistoryLimit || countTask(history, "task-10") != 1 {
		t.Fatalf("history length/duplicate count = %d/%d", len(history), countTask(history, "task-10"))
	}
}

func TestNormalizeHistorySanitizesEntriesAndBoundsLogs(t *testing.T) {
	logs := make([]TaskProgressLog, 30)
	for i := range logs {
		logs[i] = TaskProgressLog{Code: "task_failed", Message: "secret", Level: "error"}
	}
	entry := TaskHistoryEntry{TaskID: "task-1", LibraryID: "lib-1", Timestamp: "2026-01-01T00:00:00Z", Operation: "sync", Status: "success", LogTail: logs}
	got := NormalizeHistory([]TaskHistoryEntry{entry})
	if len(got) != 1 || len(got[0].LogTail) != TaskHistoryLogLimit || got[0].LogTail[0].Message != "Operation failed" {
		t.Fatalf("sanitized history = %#v", got)
	}
}

func TestTaskHistoryProgressRemainsAssociatedWithInterleavedTasks(t *testing.T) {
	r := NewTaskHistoryRecorder()
	r.Remember("a", "forge_install", []TaskProgressLog{{Code: "task_completed", Message: "private"}})
	r.Remember("b", "sync", []TaskProgressLog{{Code: "task_failed", Message: "private"}})
	a := r.Complete(TaskHistoryEntry{TaskID: "a", LibraryID: "lib", Timestamp: "2026-01-01T00:00:00Z"}, nil)
	b := r.Complete(TaskHistoryEntry{TaskID: "b", LibraryID: "lib", Timestamp: "2026-01-02T00:00:00Z"}, nil)
	if a.Operation != "forge_install" || a.LogTail[0].Message != "Operation completed" || b.Operation != "sync" || b.LogTail[0].Message != "Operation failed" {
		t.Fatalf("interleaved outcomes: %#v %#v", a, b)
	}
}

func TestTaskHistoryAcceptsDateParseCalendarTimestamp(t *testing.T) {
	entry := TaskHistoryEntry{TaskID: "task", LibraryID: "lib", Timestamp: "2026-11-18", Operation: "sync", Status: "success"}
	got, ok := NormalizeTaskHistoryEntry(entry)
	if !ok || got.Timestamp != "2026-11-18T00:00:00.000Z" {
		t.Fatalf("normalized date-only timestamp = %#v, valid=%v", got, ok)
	}
}

func countTask(entries []TaskHistoryEntry, id string) int {
	n := 0
	for _, e := range entries {
		if e.TaskID == id {
			n++
		}
	}
	return n
}
