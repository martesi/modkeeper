//go:build js

package screens

import (
	"encoding/json"
	"sync"
	"syscall/js"

	"github.com/martes/modkeeper/uiapp/logic"
)

const taskHistoryStorageKey = "modkeeper.taskHistory.v1"

type WebTaskHistoryStore struct{}

var webFallback struct {
	sync.Mutex
	entries []logic.TaskHistoryEntry
}

func NewWebTaskHistoryStore() *WebTaskHistoryStore { return &WebTaskHistoryStore{} }

// localStorage must commit before the interaction returns: a page reload
// does not guarantee time for a queued write to run.
func (*WebTaskHistoryStore) saveHistoryBeforeFrameReturns() {}

func (s *WebTaskHistoryStore) Load() (entries []logic.TaskHistoryEntry, err error) {
	defer func() {
		if recover() != nil {
			entries, err = fallbackHistory(), nil
		}
	}()
	storage := js.Global().Get("localStorage")
	if storage.IsUndefined() || storage.IsNull() {
		return fallbackHistory(), nil
	}
	value := storage.Call("getItem", taskHistoryStorageKey)
	if value.IsNull() || value.IsUndefined() || value.String() == "" {
		return []logic.TaskHistoryEntry{}, nil
	}
	if err = json.Unmarshal([]byte(value.String()), &entries); err != nil {
		return []logic.TaskHistoryEntry{}, nil
	}
	return safeHistory(entries), nil
}

func (s *WebTaskHistoryStore) Save(entries []logic.TaskHistoryEntry) (err error) {
	safe := safeHistory(entries)
	defer func() {
		if recover() != nil {
			saveFallback(safe)
			err = nil
		}
	}()
	data, err := json.Marshal(safe)
	if err != nil {
		return err
	}
	storage := js.Global().Get("localStorage")
	if storage.IsUndefined() || storage.IsNull() {
		saveFallback(safe)
		return nil
	}
	storage.Call("setItem", taskHistoryStorageKey, string(data))
	saveFallback(safe)
	return nil
}

func fallbackHistory() []logic.TaskHistoryEntry {
	webFallback.Lock()
	defer webFallback.Unlock()
	return safeHistory(webFallback.entries)
}
func saveFallback(entries []logic.TaskHistoryEntry) {
	webFallback.Lock()
	webFallback.entries = safeHistory(entries)
	webFallback.Unlock()
}
