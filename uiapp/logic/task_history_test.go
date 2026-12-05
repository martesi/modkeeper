package logic

import (
	"fmt"
	"strings"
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

func TestApplyTaskProgressEnforcesIdentitySequenceTerminalAndBounds(t *testing.T) {
	state := NewPendingTaskState()
	state.Add(PendingTask{TaskID: "a", LibraryID: "lib-a", LastSequence: -1})
	state.Add(PendingTask{TaskID: "b", LibraryID: "lib-b", LastSequence: -1})
	if state.Apply(TaskProgressEvent{TaskID: "missing", LibraryID: "lib-a", Sequence: 0}) ||
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "wrong", Sequence: 0}) ||
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 9007199254740992}) {
		t.Fatal("misrouted progress accepted")
	}
	if !state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 2, Percent: floatPtr(45)}) ||
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 2}) ||
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 1}) {
		t.Fatal("duplicate or out-of-order progress was accepted")
	}
	if !state.Apply(TaskProgressEvent{TaskID: "b", LibraryID: "lib-b", Sequence: 0, Operation: "forge_install"}) {
		t.Fatal("interleaved task progress was rejected")
	}
	for sequence := int64(3); sequence < 28; sequence++ {
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: sequence, Percent: floatPtr(101), Log: &TaskProgressLog{Code: strings.Repeat("c", 100), Message: strings.Repeat("x", 700)}})
	}
	a, _ := state.Get("a")
	if a.Percent != nil || len(a.LogTail) != TaskProgressLogTailLimit || len(a.LogTail[0].Code) != 80 || len(a.LogTail[0].Message) != 500 {
		t.Fatalf("invalid percent or unbounded progress logs: %#v", a)
	}
	if !state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 28, Kind: "completed"}) ||
		state.Apply(TaskProgressEvent{TaskID: "a", LibraryID: "lib-a", Sequence: 29}) {
		t.Fatal("terminal transition was not enforced")
	}
}

func floatPtr(value float64) *float64 { return &value }

func countTask(entries []TaskHistoryEntry, id string) int {
	n := 0
	for _, e := range entries {
		if e.TaskID == id {
			n++
		}
	}
	return n
}
