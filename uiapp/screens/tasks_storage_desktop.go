//go:build !js

package screens

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/martes/modkeeper/uiapp/logic"
)

// DesktopTaskHistoryStore saves history beneath a caller-selected UI state directory.
type DesktopTaskHistoryStore struct{ path string }

func NewDesktopTaskHistoryStore(stateDir string) *DesktopTaskHistoryStore {
	return &DesktopTaskHistoryStore{path: filepath.Join(stateDir, "task-history.json")}
}

func (s *DesktopTaskHistoryStore) Load() ([]logic.TaskHistoryEntry, error) {
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return []logic.TaskHistoryEntry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read task history: %w", err)
	}
	var entries []logic.TaskHistoryEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("decode task history: %w", err)
	}
	return safeHistory(entries), nil
}

func (s *DesktopTaskHistoryStore) Save(entries []logic.TaskHistoryEntry) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create task history directory: %w", err)
	}
	data, err := json.Marshal(safeHistory(entries))
	if err != nil {
		return fmt.Errorf("encode task history: %w", err)
	}
	file, err := os.CreateTemp(dir, ".task-history-*.tmp")
	if err != nil {
		return fmt.Errorf("create task history file: %w", err)
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("write task history: %w", err)
	}
	if err = os.Rename(temp, s.path); err != nil {
		return fmt.Errorf("replace task history: %w", err)
	}
	return nil
}
