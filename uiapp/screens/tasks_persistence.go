package screens

import "github.com/martes/modkeeper/uiapp/logic"

// Protected by TaskCenter.mu. Each pending snapshot includes every mutation
// up to that point, so only the newest one needs to follow an in-flight save.
type taskHistoryPersistence struct {
	pending    []logic.TaskHistoryEntry
	dirty      bool
	done       chan struct{}
	err        error
	invalidate func()
	closed     bool
}

func (t *TaskCenter) queueHistorySaveLocked() {
	p := &t.persistence
	if p.closed {
		return
	}
	if p.invalidate != nil {
		p.invalidate()
	}
	if t.store == nil {
		return
	}
	p.pending = safeHistory(t.history)
	p.dirty = true
	if p.done == nil {
		p.done = make(chan struct{})
		go t.saveQueuedHistory()
	}
}

func (t *TaskCenter) saveQueuedHistory() {
	t.mu.Lock()
	p := &t.persistence
	for {
		entries := p.pending
		p.pending, p.dirty = nil, false
		t.mu.Unlock()

		err := t.store.Save(entries)

		t.mu.Lock()
		p.err = err
		invalidate := p.invalidate
		t.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
		t.mu.Lock()
		if !p.dirty {
			close(p.done)
			p.done = nil
			t.mu.Unlock()
			return
		}
	}
}

// Close stops new saves and waits for all accepted snapshots. Call it after
// the UI loop ends, never from a view callback.
func (t *TaskCenter) Close() error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	t.persistence.closed = true
	t.persistence.invalidate = nil
	t.mu.Unlock()
	if t.stopEvents != nil {
		t.stopEvents()
	}
	return t.waitHistorySaved()
}

func (t *TaskCenter) waitHistorySaved() error {
	t.mu.Lock()
	done := t.persistence.done
	t.mu.Unlock()
	if done != nil {
		<-done
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.persistence.err
}
