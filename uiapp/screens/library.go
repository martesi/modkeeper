package screens

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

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

type LibraryState struct {
	Search, Status, Type, Sort, View string
	Selection                        map[string]bool
	LibraryID                        string
	ConfirmDelete                    bool
	deleteModID                      string
	ManageOpen                       bool
	TitlebarSearch                   bool
	PickModFolder                    func()
	LocateModID                      string
	openMenus                        [5]bool
	ManageState                      *ManageLibraryState
	lastError                        error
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
	defer s.mu.Unlock()
	s.lastError = err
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
func LibraryView(c *ui.Context, backend libraryMutator, theme uiapp.Theme) {
	LibraryViewWithActions(c, backend, theme, defaultLibraryState, nil, nil, nil)
}
func LibraryViewWithState(c *ui.Context, backend libraryMutator, theme uiapp.Theme, state *LibraryState, onImport, onSync func()) {
	LibraryViewWithActions(c, backend, theme, state, nil, onImport, onSync)
}
func LibraryViewWithActions(c *ui.Context, backend libraryMutator, theme uiapp.Theme, state *LibraryState, onManage, onImport, onSync func()) {
	if state.View != "list" {
		state.View = "grid"
	}
	libraryPairTraceFrame(c, state.View)
	openManage := func() {
		if onManage != nil {
			onManage()
		} else if _, ok := backend.(libraryManager); ok {
			state.ManageOpen = true
			if state.ManageState == nil {
				state.ManageState = NewManageLibraryState()
			}
			state.ManageState.Open()
		}
	}
	w, err := backend.GetLibraryWorkspace()
	if err != nil {
		uiapp.MKEmptyState(c, theme, locales.LibraryEmptyUnavailable(), manageLibraryActionMessage(err))
		return
	}
	if message := state.errorMessage(); message != "" {
		ui.Text(c, message)
	}
	if w == nil || w.ActiveLibraryID == nil {
		state.ConfirmDelete, state.deleteModID = false, ""
		state.prepareLocateMod(nil)
		empty := ui.Column(c).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(theme.SpaceUnit * 3)
		empty.Children(func() {
			fontSize, textColor := libraryEmptyTitleStyle(theme)
			ui.Text(c, locales.LibraryEmptyActivateTitle()).FontSize(fontSize).TextColor(textColor)
			ui.Text(c, locales.LibraryEmptyActivateBody()).FontSize(theme.FontBody).TextColor(ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)})
			button := ui.PrimaryButton(c, locales.LibraryActionsManageLibraries()).Padding(8, 12)
			uiapp.JourneyTraceElement("library.manage", button)
			if button.Clicked() {
				openManage()
			}
		})
		if state.ManageOpen {
			if manager, ok := backend.(libraryManager); ok {
				ManageLibraryDialog(c, manager, theme, &state.ManageOpen, state.ManageState)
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
	state.prune(lid, mods)
	state.prepareLocateMod(mods)
	ui.Row(c).FillWidth().Wrap().Gap(8).Margin(0, 0, 16).AlignItems(ui.Center).Justify(ui.SpaceBetween).ZIndex(1).Children(func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.LibraryHeaderTitle()).FontSize(theme.FontHeading).FontWeight(600)
			summary := locales.LibraryHeaderSummary(activeLibraryName(w, lid), len(mods))
			if version := activeSPTVersion(w); version != "" {
				summary = locales.LibraryHeaderSummaryVersion(activeLibraryName(w, lid), len(mods), version)
			}
			ui.Text(c, summary).FontSize(theme.FontSmall).TextColor(c.Theme().TextMuted)
		})
		ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
			manage := libraryHeaderAction(c, locales.LibraryManageDialogTitle(), libraryManageIcon, false, false)
			uiapp.JourneyTraceElement("library.manage", manage)
			if manage.Clicked() {
				openManage()
			}
			sync := libraryHeaderAction(c, locales.LibraryActionsSync(), librarySyncIcon, false, false)
			uiapp.JourneyTraceElement("library.sync", sync)
			if sync.Clicked() {
				if onSync != nil {
					onSync()
				} else {
					asyncLibraryMutation(c, state, "sync", func() error {
						_, err := backend.SyncMods(models.SyncModsInput{LibraryID: lid, TaskID: fmt.Sprintf("sync-%d", time.Now().UnixNano())})
						return err
					})
				}
			}
			libraryAddActions(c, onImport, state.PickModFolder)
		})
	})
	if len(mods) == 0 {
		uiapp.MKPanel(c, theme, func() {
			ui.Column(c).FillWidth().MinHeight(220).AlignItems(ui.Center).Justify(ui.Center).Gap(theme.SpaceUnit * 2).Children(func() {
				ui.Text(c, locales.LibraryEmptyNoMods()).FontSize(theme.FontHeading).Bold()
				ui.Text(c, locales.LibraryEmptyInstallBody()).FillWidth().MinWidth(0).TextAlign(ui.Center).TextColor(asColor(theme.MutedForeground))
			})
		})
		if state.ManageOpen {
			if manager, ok := backend.(libraryManager); ok {
				ManageLibraryDialog(c, manager, theme, &state.ManageOpen, state.ManageState)
			}
		}
		return
	}
	visible := make([]models.ModSummary, 0, len(mods))
	q := strings.ToLower(strings.TrimSpace(state.Search))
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
	sort.SliceStable(visible, func(i, j int) bool { return lessMod(visible[i], visible[j], state.Sort) })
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
	viewportWidth, _ := c.Size()
	compactToolbar := viewportWidth < 700
	toolbar := uiapp.MKPanel(c, theme, func() {
		controls := ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Label(locales.LibraryToolbarControls())
		if !compactToolbar {
			controls.Wrap().Gap(8)
		}
		controls.Children(func() {
			selectAllText := locales.LibraryToolbarSelectAll()
			if compactToolbar {
				selectAllText = ""
			}
			if ui.CheckboxState(c, &checkAll, selectAllText).Label(locales.LibraryToolbarSelectAllVisible()).Disabled(len(visible) == 0).Clicked() {
				for _, m := range visible {
					if checkAll == ui.CheckOn {
						state.Selection[m.ID] = true
					} else {
						delete(state.Selection, m.ID)
					}
				}
			}
			if len(selected) == 0 {
				state.openMenus[3] = false
			} else {
				var bulk ui.Element
				if !compactToolbar {
					bulk = libraryHeaderAction(c, locales.LibraryToolbarSelectedCount(len(selected)), libraryBulkIcon, true, false).Label(locales.LibraryToolbarActionsLabel())
				} else {
					bulk = libraryControl(c, locales.LibraryToolbarActionsLabel(), libraryBulkIcon, state.openMenus[3], false, false)
				}
				if bulk.Clicked() {
					state.openMenus[3] = !state.openMenus[3]
				}
				if state.openMenus[3] {
					ui.Popover(c, bulk, &state.openMenus[3], func() {
						ui.Column(c).MinWidth(176).Gap(2).Children(func() {
							for _, action := range libraryBulkOptions() {
								if ui.Button(c, action.label).FillWidth().Clicked() {
									state.openMenus[3] = false
									if action.value == models.BulkActionDelete {
										state.ConfirmDelete, state.deleteModID = true, ""
									} else {
										runLibraryBulk(c, state, backend, lid, action.value, selected)
									}
								}
							}
						})
					})
				}
			}
			if !compactToolbar && state.TitlebarSearch {
				ui.Box(c).Grow(1).MinWidth(0)
			}
			if compactToolbar {
				overflow := libraryControl(c, locales.LibraryToolbarMoreOptions(), libraryFilterIcon, state.openMenus[4], false, false)
				if overflow.Clicked() {
					state.openMenus[4] = !state.openMenus[4]
				}
				if state.openMenus[4] {
					ui.Popover(c, overflow, &state.openMenus[4], func() {
						ui.Column(c).MinWidth(220).Gap(8).Children(func() {
							optionGroup := func(title string, current *string, options []libraryOption) {
								ui.Text(c, title).FontSize(theme.FontSmall).TextColor(c.Theme().TextMuted)
								for _, option := range options {
									if ui.RadioBase(c, current, option.value).Label(option.label).FillWidth().Padding(6, 8).Clicked() {
										state.openMenus[4] = false
									}
								}
							}
							optionGroup(locales.LibraryToolbarSortLabel(), &state.Sort, librarySortOptions())
							optionGroup(locales.LibraryToolbarStatusLabel(), &state.Status, libraryStatusOptions())
							optionGroup(locales.LibraryToolbarTypeLabel(), &state.Type, libraryTypeOptions())
						})
					})
				}
			} else {
				ui.Row(c).Gap(4).Children(func() {
					libraryOptions(c, locales.LibraryToolbarSortLabel(), librarySortIcon, &state.openMenus[0], &state.Sort, librarySortOptions())
					libraryOptions(c, locales.LibraryToolbarFilterLabel(), libraryFilterIcon, &state.openMenus[1], &state.Status, libraryStatusOptions())
					libraryOptions(c, locales.LibraryToolbarTypeFilterLabel(), libraryTypeIcon, &state.openMenus[2], &state.Type, libraryTypeOptions())
				})
			}
			if compactToolbar {
				ui.Box(c).Width(8).Shrink(0)
			}
			ui.Row(c).Padding(2).Gap(2).Radius(6).Border(1, c.Theme().Border).Children(func() {
				for _, view := range libraryViews() {
					control := libraryControl(c, view.label, view.icon, state.View == view.value, false, false).Size(28, 28)
					libraryPairTrace(c, "view."+view.value, control)
					if control.Clicked() {
						state.View = view.value
					}
				}
			})
			if !state.TitlebarSearch {
				ui.TextInput(c, &state.Search).Label(locales.LibraryToolbarSearchLabel()).Placeholder(locales.LibraryToolbarSearchPlaceholder()).Grow(1).MinWidth(144)
			}
		})
	}).Padding(8).Margin(0, 0, 16).Shrink(0).Label(locales.LibraryToolbarPanel())
	libraryPairTrace(c, "toolbar", toolbar)
	if hidden > 0 {
		ui.Text(c, locales.LibraryToolbarHiddenSelection(hidden)).TextColor(c.Theme().TextMuted)
	}
	if state.ConfirmDelete {
		ui.Modal(c, &state.ConfirmDelete, func() {
			uiapp.MKPanel(c, theme, func() {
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
				ui.Text(c, question)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, locales.LibraryBulkCancelDelete()).Clicked() {
						state.ConfirmDelete, state.deleteModID = false, ""
					}
					if ui.Button(c, locales.LibraryBulkConfirmDelete()).Clicked() {
						runLibraryBulk(c, state, backend, lid, models.BulkActionDelete, ids)
						state.ConfirmDelete, state.deleteModID = false, ""
					}
				})
			}).Width(320)
		})
	}
	list := ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label(locales.LibraryListLabel())
	list.Children(func() {
		renderMod := func(m models.ModSummary) {
			selectMod := func() {
				chosen := state.Selection[m.ID]
				check := ui.Checkbox(c, &chosen, "").Label(locales.LibraryCardSelectMod(m.Name)).Shrink(0)
				libraryPairTrace(c, "check."+m.Name, check)
				if check.Clicked() {
					state.Selection[m.ID] = chosen
				}
			}
			enableMod := func() {
				enabled := m.IsEnabled
				control := ui.Switch(c, &enabled).Label(locales.LibraryCardEnabledMod(m.Name)).Shrink(0)
				libraryPairTrace(c, "status."+m.Name, control)
				if control.Changed() {
					action := models.BulkActionDisable
					if enabled {
						action = models.BulkActionEnable
					}
					id := m.ID
					asyncLibraryMutation(c, state, "toggle", func() error {
						_, err := backend.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: lid, ModIDs: []string{id}, Action: action})
						return err
					})
				}
			}
			modContext := c.Key(m.ID)
			card := libraryCard(modContext, theme, m, state.View, state.Selection[m.ID], selectMod, func() {
				enableMod()
				libraryModMenu(modContext, m, func() {
					state.ConfirmDelete, state.deleteModID = true, m.ID
				})
			})
			if state.LocateModID == m.ID {
				card.Focus()
				state.LocateModID = ""
			}
		}
		cardLayout(c, state.View, viewportWidth).Children(func() {
			for _, m := range visible {
				renderMod(m)
			}
		})
	})
	if state.ManageOpen {
		if manager, ok := backend.(libraryManager); ok {
			ManageLibraryDialog(c, manager, theme, &state.ManageOpen, state.ManageState)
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

func runLibraryBulk(c *ui.Context, state *LibraryState, backend libraryMutator, lid string, action models.BulkAction, selected []string) {
	ids := append([]string(nil), selected...)
	asyncLibraryMutation(c, state, "bulk", func() error {
		_, err := backend.BulkUpdateMods(models.BulkUpdateModsInput{LibraryID: lid, ModIDs: ids, Action: action})
		return err
	})
}

func asyncLibraryMutation(c *ui.Context, state *LibraryState, operation string, action func() error) {
	go func() {
		err := action()
		state.SetError(err)
		if c != nil {
			c.Invalidate()
		}
		state.notifyAsyncCompletionForTesting(operation, err)
	}()
}
