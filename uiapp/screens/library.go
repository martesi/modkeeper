package screens

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

type libraryReader interface {
	GetLibraryWorkspace() (*models.LibraryWorkspace, error)
}
type libraryMutator interface {
	libraryReader
	BulkUpdateMods(models.BulkUpdateModsInput) (*models.LibraryWorkspace, error)
	SyncMods(models.SyncModsInput) (*models.OperationAccepted, error)
}

type libraryScrollFilter struct{ search, status, kind string }

type librarySelectionFocus struct {
	id, libraryID string
	element       ui.Element
}

type LibraryState struct {
	lastTheme                        uiapp.Theme
	selectionFocus                   librarySelectionFocus
	Search, Status, Type, Sort, View string
	Selection                        map[string]bool
	LibraryID                        string
	ConfirmDelete                    bool
	deleteModID                      string
	ManageOpen                       bool
	TitlebarSearch                   bool
	PickModFolder                    func()
	LocateModID                      string
	filterOpen, bulkOpen             bool
	ManageState                      *ManageLibraryState
	scroll                           *ui.ScrollState
	scrollFilter                     libraryScrollFilter
	lastError                        error
	refreshRevision                  *ui.Signal[uint64]
	refresh                          func()
	completionHook                   func(string, error)
	mu                               sync.Mutex
}

func NewLibraryState() *LibraryState {
	return &LibraryState{Status: "all", Type: "all", Sort: "name-asc", View: "grid", Selection: map[string]bool{}}
}
func (s *LibraryState) SelectedIDs() []string {
	ids := make([]string, 0)
	for id, yes := range s.Selection {
		if yes {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}
func (s *LibraryState) prune(libraryID string, mods []models.ModSummary) {
	if s.LibraryID != libraryID {
		s.Selection = map[string]bool{}
		s.LibraryID = libraryID
		s.ConfirmDelete, s.deleteModID = false, ""
	}
	alive := map[string]bool{}
	for _, m := range mods {
		alive[m.ID] = true
	}
	if s.deleteModID != "" && !alive[s.deleteModID] {
		s.ConfirmDelete, s.deleteModID = false, ""
	}
	for id := range s.Selection {
		if !alive[id] {
			delete(s.Selection, id)
		}
	}
}

// SetError updates the asynchronous action message without holding the state
// mutex across an external call.
func (s *LibraryState) SetError(err error) {
	s.mu.Lock()
	s.lastError = err
	s.mu.Unlock()
	s.Refresh()
}

func (s *LibraryState) Refresh() {
	s.mu.Lock()
	refresh := s.refresh
	s.mu.Unlock()
	if refresh != nil {
		refresh()
	}
}

func (s *LibraryState) errorMessage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.lastError {
	case nil:
		return ""
	case errArchiveInstallNotAccepted:
		return locales.LibraryImportNotAccepted()
	case errInvalidArchiveInstallReceipt:
		return locales.LibraryImportInvalidReceipt()
	default:
		return manageLibraryActionMessage(s.lastError)
	}
}

var defaultLibraryState = NewLibraryState()

// LibraryView renders the active library. Import archives and Sync are explicit callbacks because
// native and browser shells provide different file pickers.
func LibraryView(backend libraryMutator, theme uiapp.Theme) {
	LibraryViewWithActions(backend, theme, defaultLibraryState, nil, nil, nil)
}
func LibraryViewWithState(backend libraryMutator, theme uiapp.Theme, state *LibraryState, onImport, onSync func()) {
	LibraryViewWithActions(backend, theme, state, nil, onImport, onSync)
}
func LibraryViewWithActions(backend libraryMutator, theme uiapp.Theme, state *LibraryState, onManage, onImport, onSync func()) {
	c := ui.Current()
	revision := ui.NewSignal(uint64(0))
	search := ui.NewSignal(state.Search)
	// A palette change can replace the shell. Preserve only a live Library checkbox.
	var restore librarySelectionFocus
	if state.lastTheme != theme && state.selectionFocus.element.Focused() {
		restore = state.selectionFocus
	}
	state.lastTheme = theme
	state.mu.Lock()
	state.refreshRevision = revision
	state.refresh = func() { c.Post(func() { revision.Set(revision.Peek() + 1) }) }
	state.mu.Unlock()
	ui.OnCleanup(func() {
		state.mu.Lock()
		if state.refreshRevision == revision {
			state.refreshRevision = nil
			state.refresh = nil
		}
		state.mu.Unlock()
	})
	windowSize := c.Size()
	ui.Dynamic(func() {
		_ = revision.Get()
		libraryContent(backend, theme, state, search, windowSize.Get().Width, onManage, onImport, onSync, restore)
		restore = librarySelectionFocus{}
	})
}

func libraryContent(backend libraryMutator, theme uiapp.Theme, state *LibraryState, search *ui.Signal[string], viewportWidth float32, onManage, onImport, onSync func(), restore librarySelectionFocus) {
	if state.View != "list" {
		state.View = "grid"
	}
	libraryPairTraceFrame(state.View)
	openManage := func() {
		if onManage != nil {
			onManage()
		} else if _, ok := backend.(libraryManager); ok {
			state.ManageOpen = true
			if state.ManageState == nil {
				state.ManageState = NewManageLibraryState()
			}
			state.ManageState.Open()
			state.Refresh()
		}
	}
	w, err := backend.GetLibraryWorkspace()
	if err != nil {
		uiapp.MKEmptyState(theme, locales.LibraryEmptyUnavailable(), manageLibraryActionMessage(err))
		return
	}
	if message := state.errorMessage(); message != "" {
		ui.Text(message)
	}
	if w == nil || w.ActiveLibraryID == nil {
		state.scroll = nil
		state.ConfirmDelete, state.deleteModID = false, ""
		state.prepareLocateMod(nil)
		empty := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(theme.SpaceUnit*3))
		empty.Children(func() {
			fontSize, textColor := libraryEmptyTitleStyle(theme)
			ui.Text(locales.LibraryEmptyActivateTitle()).Style(style.FontSize(fontSize), style.TextColor(textColor))
			ui.Text(locales.LibraryEmptyActivateBody()).Style(style.FontSize(theme.FontBody), style.TextColor(asColor(theme.MutedForeground)))
			button := ui.PrimaryButton(locales.LibraryActionsManageLibraries()).Style(style.Padding(8, 12))
			uiapp.JourneyTraceElement("library.manage", button)
			button.OnClick(func() {
				openManage()
			})
		})
		if state.ManageOpen {
			if manager, ok := backend.(libraryManager); ok {
				ManageLibraryDialog(manager, theme, &state.ManageOpen, state.ManageState)
			}
		}
		return
	}
	lid := *w.ActiveLibraryID
	mods := w.ModsByLibraryID[lid]
	uiapp.JourneyTrace("library.state", map[string]any{
		"activeLibraryId": lid, "libraryName": activeLibraryName(w, lid),
		"modCount": len(mods), "hostRuntime": activeHostRuntime(w, lid),
	})
	if state.LibraryID != lid || len(mods) == 0 {
		state.scroll = nil
	}
	state.prune(lid, mods)
	state.prepareLocateMod(mods)
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.ZIndex(1)).Style(style.Margin(0, 0, 16)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Text(locales.LibraryHeaderTitle()).Style(style.FontSize(theme.FontHeading), style.FontWeight(600))
			summary := locales.LibraryHeaderSummary(activeLibraryName(w, lid), len(mods))
			if version := activeSPTVersion(w); version != "" {
				summary = locales.LibraryHeaderSummaryVersion(activeLibraryName(w, lid), len(mods), version)
			}
			ui.Text(summary).Style(style.FontSize(theme.FontSmall), style.TextColor(style.Palette.TextMuted))
		})
		ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			manage := libraryHeaderAction(locales.LibraryManageDialogTitle(), libraryManageIcon, false, false)
			uiapp.JourneyTraceElement("library.manage", manage)
			manage.OnClick(func() {
				openManage()
			})
			sync := libraryHeaderAction(locales.LibraryActionsSync(), librarySyncIcon, false, false)
			uiapp.JourneyTraceElement("library.sync", sync)
			sync.OnClick(func() {
				if onSync != nil {
					onSync()
				} else {
					asyncLibraryMutation(state, "sync", func() error {
						_, err := backend.SyncMods(models.SyncModsInput{LibraryID: lid, TaskID: fmt.Sprintf("sync-%d", time.Now().UnixNano())})
						return err
					})
				}
			})
			libraryAddActions(onImport, state.PickModFolder)
		})
	})
	if len(mods) == 0 {
		uiapp.MKPanel(theme, func() {
			ui.Column().Style(style.Width(style.Fill), style.MinHeight(220), style.Align(style.Center), style.Justify(style.Center), style.Gap(theme.SpaceUnit*2)).Children(func() {
				ui.Text(locales.LibraryEmptyNoMods()).Style(style.FontSize(theme.FontHeading), style.FontWeight(style.Bold))
				ui.Text(locales.LibraryEmptyInstallBody()).Style(style.Width(style.Fill), style.MinWidth(0), style.TextAlign(style.Center), style.TextColor(asColor(theme.MutedForeground)))
			})
		})
		if state.ManageOpen {
			if manager, ok := backend.(libraryManager); ok {
				ManageLibraryDialog(manager, theme, &state.ManageOpen, state.ManageState)
			}
		}
		return
	}
	visible := make([]models.ModSummary, 0, len(mods))
	q := strings.ToLower(strings.TrimSpace(state.Search))
	// Keep only the session's scroll tracker, not the mounted page. A
	// different filter or a deliberate Locate must not restore old coordinates.
	filter := libraryScrollFilter{q, state.Status, state.Type}
	if state.scroll == nil || state.scrollFilter != filter || state.LocateModID != "" {
		state.scroll, state.scrollFilter = ui.NewScrollState(), filter
	}
	for _, m := range mods {
		if q != "" && !strings.Contains(strings.ToLower(m.Name), q) {
			continue
		}
		if state.Status == "enabled" && !m.IsEnabled || state.Status == "disabled" && m.IsEnabled {
			continue
		}
		if state.Type != "all" && string(m.Type) != state.Type {
			continue
		}
		visible = append(visible, m)
	}
	sortMode := ui.NewSignal(state.Sort)
	all := len(visible) > 0
	some := false
	for _, m := range visible {
		if state.Selection[m.ID] {
			some = true
		} else {
			all = false
		}
	}
	checkAll := ui.CheckOff
	if some && !all {
		checkAll = ui.CheckMixed
	} else if all {
		checkAll = ui.CheckOn
	}
	selected := state.SelectedIDs()
	hidden := 0
	visSet := map[string]bool{}
	for _, m := range visible {
		visSet[m.ID] = true
	}
	for _, id := range selected {
		if !visSet[id] {
			hidden++
		}
	}
	compactToolbar := viewportWidth < 700
	toolbar := uiapp.MKPanel(theme, func() {
		controls := ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Label(locales.LibraryToolbarControls())
		if !compactToolbar {
			controls.Style(style.Wrap(true), style.Gap(8))
		}
		controls.Children(func() {
			selectAllText := locales.LibraryToolbarSelectAll()
			if compactToolbar {
				selectAllText = ""
			}
			checkVisible := ui.NewSignal(checkAll)
			ui.CheckboxState(checkVisible, selectAllText).Label(locales.LibraryToolbarSelectAllVisible()).Disabled(len(visible) == 0).OnChange(func() {
				for _, m := range visible {
					if checkVisible.Peek() == ui.CheckOn {
						state.Selection[m.ID] = true
					} else {
						delete(state.Selection, m.ID)
					}
				}
				state.Refresh()
			})
			if len(selected) == 0 {
				state.bulkOpen = false
			} else {
				var bulk ui.Element
				if compactToolbar {
					bulk = libraryControl(locales.LibraryToolbarActionsLabel(), libraryBulkIcon, state.bulkOpen, false, false)
				} else {
					bulk = libraryHeaderAction(locales.LibraryToolbarSelectedCount(len(selected)), libraryBulkIcon, true, false).Label(locales.LibraryToolbarActionsLabel())
				}
				expanded := ui.NewSignal(state.bulkOpen)
				bulk.OnClick(func() { expanded.Set(!expanded.Peek()) })
				ui.Watch(expanded.Get, func(value, _ bool) { state.bulkOpen = value })
				ui.Popover(bulk, expanded, func(panel ui.Element) {
					panel.Style(style.MinWidth(176), style.Gap(2)).Children(func() {
						for _, action := range libraryBulkOptions() {
							libraryBulkMenuItem(action).OnClick(func() {
								expanded.Set(false)
								if action.value == models.BulkActionDelete {
									state.ConfirmDelete, state.deleteModID = true, ""
									state.Refresh()
								} else {
									runLibraryBulk(state, backend, lid, action.value, selected)
								}
							})
						}
					})
				}, ui.Placement{Side: ui.SideBottom, Align: style.End})
			}
			if state.TitlebarSearch {
				ui.Box().Style(style.Grow(1), style.MinWidth(0))
			} else {
				ui.TextInput(search).Placeholder(locales.LibraryToolbarSearchPlaceholder()).Label(locales.LibraryToolbarSearchLabel()).
					Style(style.Grow(1), style.MinWidth(96)).OnChange(func() {
					state.Search = search.Peek()
					state.Refresh()
				})
			}
			libraryRightControls(state, sortMode)
		})
	}).Style(style.Padding(8)).Style(style.Margin(0, 0, 16)).Style(style.Shrink(0)).Label(locales.LibraryToolbarPanel())
	libraryPairTrace("toolbar", toolbar)
	if hidden > 0 {
		ui.Text(locales.LibraryToolbarHiddenSelection(hidden)).Style(style.TextColor(style.Palette.TextMuted))
	}
	if state.ConfirmDelete {
		confirmDelete := ui.NewSignal(true)
		ui.Watch(confirmDelete.Get, func(open, _ bool) {
			if !open {
				state.ConfirmDelete, state.deleteModID = false, ""
			}
		})
		ui.Dialog(confirmDelete, func(panel ui.Element) {
			panel.Style(style.Width(320))
			uiapp.MKPanel(theme, func() {
				question := locales.LibraryBulkDeleteModsQuestion()
				ids := selected
				if state.deleteModID != "" {
					for _, mod := range mods {
						if mod.ID == state.deleteModID {
							question = locales.LibraryCardDeleteQuestion(mod.Name)
							break
						}
					}
					ids = []string{state.deleteModID}
				}
				ui.Text(question)
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Button(locales.LibraryBulkCancelDelete()).OnClick(func() {
						confirmDelete.Set(false)
					})
					ui.Button(locales.LibraryBulkConfirmDelete()).OnClick(func() {
						runLibraryBulk(state, backend, lid, models.BulkActionDelete, ids)
						confirmDelete.Set(false)
					})
				})
			}).Style(style.Width(320))
		})
	}
	list := ui.ScrollView().TrackScroll(state.scroll).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).Label(locales.LibraryListLabel())
	list.Children(func() {
		renderMod := func(m models.ModSummary) {
			selectMod := func() {
				chosen := ui.NewSignal(state.Selection[m.ID])
				check := ui.Checkbox(chosen, "").Label(locales.LibraryCardSelectMod(m.Name)).Style(style.NoShrink(true))
				libraryPairTrace("check."+m.Name, check)
				check.OnFocus(func(on bool) {
					if on {
						state.selectionFocus = librarySelectionFocus{m.ID, lid, check}
					} else if state.selectionFocus.element == check {
						state.selectionFocus = librarySelectionFocus{}
					}
				})
				if restore.id == m.ID && restore.libraryID == lid {
					check.AutoFocus(ui.FocusOptions{PreventScroll: true})
					restore = librarySelectionFocus{}
				}
				check.OnChange(func() {
					state.Selection[m.ID] = chosen.Peek()
					state.Refresh()
				})
			}
			enableMod := func() {
				enabled := ui.NewSignal(m.IsEnabled)
				control := ui.Switch(enabled, "").Label(locales.LibraryCardEnabledMod(m.Name)).Style(style.NoShrink(true))
				libraryPairTrace("status."+m.Name, control)
				control.OnChange(func() {
					action := models.BulkActionDisable
					if enabled.Peek() {
						action = models.BulkActionEnable
					}
					id := m.ID
					asyncLibraryMutation(state, "toggle", func() error {
						_, err := backend.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: lid, ModIDs: []string{id}, Action: action})
						return err
					})
				})
			}
			card := libraryCard(theme, m, state.View, state.Selection[m.ID], selectMod, func() {
				enableMod()
				libraryModMenu(m, func() {
					state.ConfirmDelete, state.deleteModID = true, m.ID
					state.Refresh()
				})
			}).Key(m.ID)
			if state.LocateModID == m.ID {
				card.AutoFocus()
				state.LocateModID = ""
			}
		}
		cardLayout(state.View, viewportWidth).Children(func() {
			// Rebuild just the cards when sorting. Keep the toolbar mounted so
			// the menu can return keyboard focus to its original trigger.
			ui.DynamicOn(sortMode.Get, func(mode string) {
				ordered := slices.Clone(visible)
				sort.SliceStable(ordered, func(i, j int) bool { return lessMod(ordered[i], ordered[j], mode) })
				for _, m := range ordered {
					renderMod(m)
				}
			})
		})
	})
	if state.ManageOpen {
		if manager, ok := backend.(libraryManager); ok {
			ManageLibraryDialog(manager, theme, &state.ManageOpen, state.ManageState)
		}
	}
}

func activeLibraryName(workspace *models.LibraryWorkspace, id string) string {
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == id {
			return entry.Summary.Name
		}
	}
	return ""
}

func activeHostRuntime(workspace *models.LibraryWorkspace, id string) string {
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == id {
			return entry.Summary.HostRuntime
		}
	}
	return ""
}

func runLibraryBulk(state *LibraryState, backend libraryMutator, lid string, action models.BulkAction, selected []string) {
	ids := append([]string(nil), selected...)
	asyncLibraryMutation(state, "bulk", func() error {
		_, err := backend.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: lid, ModIDs: ids, Action: action})
		return err
	})
}

func asyncLibraryMutation(state *LibraryState, operation string, action func() error) {
	go func() {
		err := action()
		state.SetError(err)
		state.notifyAsyncCompletionForTesting(operation, err)
	}()
}
