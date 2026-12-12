package logic

import (
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// LibraryViewMode names the supported library presentations.
type LibraryViewMode string

const (
	LibraryViewList  LibraryViewMode = "list"
	LibraryViewGrid  LibraryViewMode = "grid"
	LibraryViewIcons LibraryViewMode = "icons"
)

// LibraryMod is the presentation subset needed for view filtering and sorting.
type LibraryMod struct {
	ID          string
	Name        string
	Type        string
	Enabled     bool
	InstalledAt string
	UpdatedAt   string
}

// LibraryFilters composes search, status/type filters, and sort order.
type LibraryFilters struct {
	Search      string
	Status      string
	Type        string
	Sort        string
	SelectedIDs []string
	RevealModID string
}

// LibraryRecoveryState contains durable view filters and selected IDs.
type LibraryRecoveryState struct {
	Search      string
	Status      string
	Type        string
	SelectedIDs []string
	RevealModID string
}

const TaskProgressLogTailLimit = 20
const taskProgressMessageLimit = 500
const taskProgressCodeLimit = 80

type PendingTask struct {
	TaskID       string
	LibraryID    string
	Operation    string
	Stage        string
	Percent      *float64
	LogTail      []TaskProgressLog
	LastSequence int64
	Terminal     bool
}

type TaskProgressEvent struct {
	TaskID    string
	LibraryID string
	Operation string
	Sequence  int64
	Kind      string
	Stage     string
	Percent   *float64
	Log       *TaskProgressLog
}

// PendingTaskState accepts only ordered events routed to their task and library.
type PendingTaskState struct{ tasks []PendingTask }

func NewPendingTaskState() *PendingTaskState { return &PendingTaskState{} }

func (s *PendingTaskState) Add(task PendingTask) {
	task.LogTail = append([]TaskProgressLog(nil), task.LogTail...)
	s.tasks = append(s.tasks, task)
}

func (s *PendingTaskState) Apply(event TaskProgressEvent) bool {
	if event.Sequence < 0 || event.Sequence > 9007199254740991 {
		return false
	}
	for i := range s.tasks {
		task := &s.tasks[i]
		if task.TaskID != event.TaskID || task.LibraryID != event.LibraryID || task.Terminal || event.Sequence <= task.LastSequence {
			continue
		}
		task.Operation, task.Stage, task.LastSequence = event.Operation, event.Stage, event.Sequence
		if event.Percent != nil && *event.Percent >= 0 && *event.Percent <= 100 {
			task.Percent = floatPtrValue(*event.Percent)
		} else {
			task.Percent = nil
		}
		if event.Log != nil {
			log := *event.Log
			log.Code = truncateUTF16(log.Code, taskProgressCodeLimit)
			log.Message = truncateUTF16(log.Message, taskProgressMessageLimit)
			task.LogTail = append(task.LogTail, log)
			if len(task.LogTail) > TaskProgressLogTailLimit {
				task.LogTail = append([]TaskProgressLog(nil), task.LogTail[len(task.LogTail)-TaskProgressLogTailLimit:]...)
			}
		}
		task.Terminal = event.Kind == "completed"
		return true
	}
	return false
}

func (s *PendingTaskState) Get(id string) (PendingTask, bool) {
	for _, task := range s.tasks {
		if task.TaskID == id {
			copied := task
			copied.LogTail = append([]TaskProgressLog(nil), task.LogTail...)
			return copied, true
		}
	}
	return PendingTask{}, false
}

func floatPtrValue(value float64) *float64 { return &value }

func truncateUTF16(value string, maxUnits int) string {
	units := 0
	for index, r := range value {
		width := len(utf16.Encode([]rune{r}))
		if units+width > maxUnits {
			return value[:index]
		}
		units += width
	}
	return value
}

// VisibleLibraryMods applies status, type, case-insensitive search, then stable sorting.
func VisibleLibraryMods(mods []LibraryMod, filters LibraryFilters) []LibraryMod {
	search := strings.ToLower(strings.TrimSpace(filters.Search))
	out := make([]LibraryMod, 0, len(mods))
	for _, m := range mods {
		if filters.Status != "" && filters.Status != "all" && m.Enabled != (filters.Status == "enabled") {
			continue
		}
		if filters.Type != "" && filters.Type != "all" && m.Type != filters.Type {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(m.Name), search) {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch filters.Sort {
		case "installed-desc", "installed-asc":
			return compareInstall(a, b, filters.Sort == "installed-desc") < 0
		case "updated-desc":
			if a.UpdatedAt == "" {
				return false
			}
			if b.UpdatedAt == "" {
				return true
			}
			return a.UpdatedAt > b.UpdatedAt
		case "name-desc":
			return naturalCompare(a.Name, b.Name) > 0
		default:
			return naturalCompare(a.Name, b.Name) < 0
		}
	})
	return out
}
func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, e := time.Parse(time.RFC3339Nano, s)
	return t, e == nil
}
func compareInstall(a, b LibraryMod, newest bool) int {
	at, aok := parseTime(a.InstalledAt)
	bt, bok := parseTime(b.InstalledAt)
	if !aok {
		if bok {
			return 1
		}
		return naturalCompare(a.Name, b.Name)
	}
	if !bok {
		return -1
	}
	if at.Equal(bt) {
		return naturalCompare(a.Name, b.Name)
	}
	if newest {
		if at.After(bt) {
			return -1
		}
		return 1
	}
	if at.Before(bt) {
		return -1
	}
	return 1
}

func naturalCompare(a, b string) int {
	// Intl.Collator('en', {numeric:true}) is the frontend ordering contract.
	// Numeric collation avoids integer overflow for digit runs and Unicode collation
	// places accented Latin letters with their base character.
	libraryNameCollatorMu.Lock()
	defer libraryNameCollatorMu.Unlock()
	return libraryNameCollator.CompareString(a, b)
}

var libraryNameCollator = collate.New(language.AmericanEnglish, collate.Numeric, collate.IgnoreCase, collate.IgnoreDiacritics)
var libraryNameCollatorMu sync.Mutex

// PrepareLocateLibraryMod clears only the filters that hide the requested mod.
func PrepareLocateLibraryMod(mod LibraryMod, filters LibraryFilters) LibraryFilters {
	search := strings.TrimSpace(strings.ToLower(filters.Search))
	if search != "" && !strings.Contains(strings.ToLower(mod.Name), search) {
		filters.Search = ""
	}
	if filters.Status != "" && filters.Status != "all" && mod.Enabled != (filters.Status == "enabled") {
		filters.Status = "all"
	}
	if filters.Type != "" && filters.Type != "all" && mod.Type != filters.Type {
		filters.Type = "all"
	}
	filters.RevealModID = mod.ID
	return filters
}

// ClearLibrarySearch clears search without changing filters or selection.
func ClearLibrarySearch(state LibraryRecoveryState) LibraryRecoveryState {
	state.Search = ""
	return state
}

// ClearLibraryFilters resets status and type filters without changing search or selection.
func ClearLibraryFilters(state LibraryRecoveryState) LibraryRecoveryState {
	state.Status = "all"
	state.Type = "all"
	return state
}

// PruneLibrarySelection removes IDs that no longer exist after workspace refresh.
func PruneLibrarySelection(selected []string, mods []LibraryMod) []string {
	alive := map[string]bool{}
	for _, m := range mods {
		alive[m.ID] = true
	}
	out := make([]string, 0, len(selected))
	for _, id := range selected {
		if alive[id] {
			out = append(out, id)
		}
	}
	return out
}
