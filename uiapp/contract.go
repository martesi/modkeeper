package uiapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func backendError(message, code string, data json.RawMessage) error {
	if code == "" {
		return errors.New(message)
	}
	var value any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &value)
	}
	return codedBackendError{message: message, coded: &models.Error{Code: code, Data: value}}
}

type codedBackendError struct {
	message string
	coded   *models.Error
}

func (e codedBackendError) Error() string {
	if e.message != "" {
		return e.message
	}
	return e.coded.Error()
}
func (e codedBackendError) Unwrap() error { return e.coded }

func decodeAPIResponse(reader io.Reader) (json.RawMessage, error) {
	var wire struct {
		Result    json.RawMessage `json:"result"`
		Error     string          `json:"error"`
		ErrorCode string          `json:"errorCode"`
		ErrorData json.RawMessage `json:"errorData"`
	}
	if err := json.NewDecoder(reader).Decode(&wire); err != nil {
		return nil, err
	}
	if wire.Error != "" {
		return nil, backendError(wire.Error, wire.ErrorCode, wire.ErrorData)
	}
	return wire.Result, nil
}

// Backend is the UI boundary shared by the desktop and browser frontends.
// Keep this contract free of native window types so it also compiles to WebAssembly.
type Backend interface {
	ApplyWindowEffect(isDark *bool) error
	ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error)
	ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error)
	ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error)
	ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error)
	ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error)
	ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error)
	GetLibraryWorkspace() (*models.LibraryWorkspace, error)
	GetCheckpoint() (*models.LibraryCheckpoint, error)
	CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error)
	ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error)
	RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error)
	DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error)
	BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error)
	SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error)
	SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error)
	InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error)
	CancelTask(taskID, libraryID string) error
	RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error)
	GetSettings() (config.AppSettings, error)
	SaveSettings(settings config.AppSettings) (config.AppSettings, error)
	SaveAppearance(config.AppearancePatch) (config.AppSettings, error)
	ListDirectory(path string) ([]DirectoryEntry, error)
	HomeDirectory() (string, error)
	Log(message string) error
	OpenPath(path string) error
}

// DirectoryEntry is UI-owned so its JSON representation is portable to WASM.
type DirectoryEntry struct {
	Name  string `json:"Name"`
	IsDir bool   `json:"IsDir"`
}

const (
	CommandApplyWindowEffect      = "ApplyWindowEffect"
	CommandForgeSearch            = "ForgeSearch"
	CommandForgeModDetail         = "ForgeModDetail"
	CommandForgeModVersions       = "ForgeModVersions"
	CommandForgeAddonVersions     = "ForgeAddonVersions"
	CommandForgeDownloadVersion   = "ForgeDownloadVersion"
	CommandForgeMatchInstalledMod = "ForgeMatchInstalledMod"
	CommandGetLibraryWorkspace    = "GetLibraryWorkspace"
	CommandGetCheckpoint          = "GetCheckpoint"
	CommandCreateLibrary          = "CreateLibrary"
	CommandActivateLibrary        = "ActivateLibrary"
	CommandRenameLibrary          = "RenameLibrary"
	CommandDeleteLibrary          = "DeleteLibrary"
	CommandBulkUpdateMods         = "BulkUpdateMods"
	CommandSyncMods               = "SyncMods"
	CommandSetDeploymentPolicy    = "SetDeploymentPolicy"
	CommandInstallModArchives     = "InstallModArchives"
	CommandCancelTask             = "CancelTask"
	CommandRebuildLibraryCache    = "RebuildLibraryCache"
	CommandGetSettings            = "GetSettings"
	CommandSaveSettings           = "SaveSettings"
	CommandSaveAppearance         = "SaveAppearance"
	CommandListDirectory          = "ListDirectory"
	CommandHomeDirectory          = "HomeDirectory"
	CommandLog                    = "Log"
	CommandOpenPath               = "OpenPath"
)

const (
	EventProgress  = "progress"
	EventWorkspace = "workspace"
	EventReset     = "reset"
)

const maxReplayEvents = 4096

// Event is one ordered event-bus message. Sequence is local metadata and is
// not included in the HTTP event payload, where the cursor is the sequence.
type Event struct {
	Kind     string
	Data     json.RawMessage
	Sequence uint64
	Cursor   uint64
}

type EventSubscription struct {
	events <-chan Event
	close  func()
}

type MissingRange struct {
	From uint64 `json:"from"`
	To   uint64 `json:"to"`
}

func (s *EventSubscription) Events() <-chan Event { return s.events }
func (s *EventSubscription) Close()               { s.close() }

// EventBus stores events for cursor-based polling and notifies live desktop
// subscribers. Slow subscribers cannot block background backend operations.
type EventBus struct {
	mu           sync.Mutex
	next         uint64
	events       []Event
	subscribers  map[uint64]chan Event
	nextSub      uint64
	observers    map[uint64]func(Event)
	nextObserver uint64
	epoch        string
	session      *SessionState
}

func NewEventBus() *EventBus {
	return &EventBus{subscribers: make(map[uint64]chan Event), observers: make(map[uint64]func(Event)), epoch: newEventEpoch(), session: NewSessionState()}
}

func newEventEpoch() string {
	value, err := randomToken()
	if err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return value
}

// SessionState returns the state created with this bus, before any event can
// be published. Each event bus belongs to one window or browser session.
func (b *EventBus) SessionState() *SessionState { return b.session }

// Observe receives every published event directly, independent of journal replay
// and subscriber queue capacity. The returned function unregisters the observer.
func (b *EventBus) Observe(observer func(Event)) func() {
	b.mu.Lock()
	b.nextObserver++
	id := b.nextObserver
	b.observers[id] = observer
	b.mu.Unlock()
	return func() { b.mu.Lock(); delete(b.observers, id); b.mu.Unlock() }
}

func (b *EventBus) Subscribe() *EventSubscription {
	b.mu.Lock()
	b.nextSub++
	id := b.nextSub
	ch := make(chan Event, 64)
	b.subscribers[id] = ch
	b.mu.Unlock()
	return &EventSubscription{events: ch, close: func() {
		b.mu.Lock()
		if existing, ok := b.subscribers[id]; ok {
			delete(b.subscribers, id)
			close(existing)
		}
		b.mu.Unlock()
	}}
}

func (b *EventBus) PublishProgress(event models.TaskProgressEvent) error {
	return b.Publish(EventProgress, event)
}

func (b *EventBus) PublishWorkspace(event models.WorkspaceEvent) error {
	return b.Publish(EventWorkspace, event)
}

func (b *EventBus) Publish(kind string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return b.PublishRaw(kind, data)
}

func (b *EventBus) PublishRaw(kind string, data json.RawMessage) error {
	return b.publishRaw(kind, data, true, maxReplayEvents, 0)
}

// PublishReplayRaw appends a replay event and delivers it to live subscribers.
func (b *EventBus) PublishReplayRaw(kind string, data json.RawMessage) error {
	return b.publishRaw(kind, data, true, maxReplayEvents+1, 0)
}

func (b *EventBus) publishRaw(kind string, data json.RawMessage, notifySubscribers bool, journalLimit int, cursor uint64) error {
	if kind != EventProgress && kind != EventWorkspace && kind != EventReset {
		return &eventKindError{kind: kind}
	}
	if !json.Valid(data) {
		return &eventDataError{}
	}
	b.mu.Lock()
	b.next++
	if cursor == 0 {
		cursor = b.next
	}
	event := Event{Kind: kind, Data: append(json.RawMessage(nil), data...), Sequence: b.next, Cursor: cursor}
	b.events = append(b.events, event)
	if len(b.events) > journalLimit {
		copy(b.events, b.events[len(b.events)-journalLimit:])
		clear(b.events[journalLimit:])
		b.events = b.events[:journalLimit:journalLimit]
	}
	if notifySubscribers {
		for id, subscriber := range b.subscribers {
			select {
			case subscriber <- event:
			default:
				// A disconnect forces the consumer to recover from the replay journal.
				delete(b.subscribers, id)
				for {
					select {
					case <-subscriber:
					default:
						goto drained
					}
				}
			drained:
				resetData, _ := json.Marshal(map[string]any{"reason": "subscriber_overflow", "epoch": b.epoch})
				subscriber <- Event{Kind: EventReset, Data: resetData, Sequence: b.next}
				close(subscriber)
			}
		}
	}
	b.session.applyLiveEvent(event)
	observers := make([]func(Event), 0, len(b.observers))
	for _, observer := range b.observers {
		observers = append(observers, observer)
	}
	b.mu.Unlock()
	for _, observer := range observers {
		observer(event)
	}
	return nil
}

// publishReplay publishes replayed events before its authoritative reset. The
// reset is therefore the newest journal entry and survives bounded replay for
// consumers that start reading after the replay has completed.
func publishReplay(bus *EventBus, events []apiEvent, authoritativeReset json.RawMessage) error {
	retained := make([]Event, 0, len(events))
	for _, event := range events {
		if event.Kind == EventReset {
			continue
		}
		published := Event{Kind: event.Kind, Data: event.Data, Cursor: event.Cursor}
		retained = append(retained, published)
		if err := bus.publishRaw(event.Kind, event.Data, true, maxReplayEvents+1, event.Cursor); err != nil {
			return err
		}
	}
	if len(authoritativeReset) != 0 {
		bus.session.ApplyRetainedCompletions(retained, true)
		return bus.publishRaw(EventReset, authoritativeReset, true, maxReplayEvents+1, 0)
	}
	return nil
}

func (b *EventBus) EventsAfter(after uint64) ([]Event, uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.next
	if after > next {
		next = after
	}
	if after > b.next {
		data, _ := json.Marshal(map[string]any{"reason": "future_cursor", "epoch": b.epoch})
		return []Event{{Kind: EventReset, Data: data, Sequence: after}}, after
	}
	if len(b.events) == 0 || after >= b.events[len(b.events)-1].Sequence {
		return []Event{}, next
	}
	start := 0
	for start < len(b.events) && b.events[start].Sequence <= after {
		start++
	}
	result := append([]Event(nil), b.events[start:]...)
	if start == 0 && after+1 < b.events[0].Sequence {
		// A replay response already ends with the server's authoritative reset.
		// Adding a synthetic reset here would mark active tasks unknown before
		// retained completion events are processed.
		hasReset := false
		for _, event := range result {
			if event.Kind == EventReset {
				hasReset = true
				break
			}
		}
		if !hasReset {
			data, _ := json.Marshal(map[string]any{"reason": "replay_expired", "epoch": b.epoch})
			result = append([]Event{{Kind: EventReset, Data: data, Sequence: b.events[0].Sequence - 1}}, result...)
		}
	}
	return result, next
}

// Cursor returns the last sequence assigned by this replay journal.
func (b *EventBus) Cursor() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.next
}

func (b *EventBus) MissingRangeAfter(after uint64) *MissingRange {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 || b.events[0].Sequence == 0 || after >= b.events[0].Sequence-1 {
		return nil
	}
	return &MissingRange{From: after + 1, To: b.events[0].Sequence - 1}
}

// AtSequence runs fn while publication is paused and reports the current
// sequence. It lets consumers make admission decisions at an event boundary.
func (b *EventBus) AtSequence(fn func(uint64)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(b.next)
}

func (b *EventBus) Epoch() string { b.mu.Lock(); defer b.mu.Unlock(); return b.epoch }

func (b *EventBus) setEpoch(epoch string) {
	if epoch == "" {
		return
	}
	b.mu.Lock()
	b.epoch = epoch
	b.mu.Unlock()
}

type eventKindError struct{ kind string }

func (e *eventKindError) Error() string { return "unknown event kind: " + e.kind }

type eventDataError struct{}

func (*eventDataError) Error() string { return "event data must be valid JSON" }
