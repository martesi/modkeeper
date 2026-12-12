package screens

import (
	"github.com/martes/modkeeper/uiapp/logic"
)

// TaskHistoryStore persists only normalized, allowlisted task summaries.
type TaskHistoryStore interface {
	Load() ([]logic.TaskHistoryEntry, error)
	Save([]logic.TaskHistoryEntry) error
}

func safeHistory(entries []logic.TaskHistoryEntry) []logic.TaskHistoryEntry {
	return logic.NormalizeHistory(entries)
}
