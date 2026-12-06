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
	"github.com/martes/modkeeper/uiapp/logic"
)

func libraryAvatar(c *ui.Context, name string, size float32) ui.Element {
	letter := "?"
	if runes := []rune(name); len(runes) > 0 {
		letter = strings.ToUpper(string(runes[0]))
	}
	theme := c.Theme()
	return ui.Box(c).Size(size, size).Shrink(0).Radius(4).Background(theme.SurfaceHover).Center().Label("avatar." + name).Children(func() {
		ui.Text(c, letter).FontSize(size * .58).TextColor(theme.TextMuted)
	})
}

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
	ManageOpen                       bool
	TitlebarSearch                   bool
	LocateModID                      string
	openMenus                        [5]bool
	ManageState                      *ManageLibraryState
	Error                            string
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
	}
	alive := map[string]bool{}
	for _, m := range mods {
		alive[m.ID] = true
	}
	for id := range s.Selection {
		if !alive[id] {
			delete(s.Selection, id)
		}
	}
}

func (s *LibraryState) prepareLocateMod(mods []models.ModSummary) {
	if s.LocateModID == "" {
		return
	}
	for _, mod := range mods {
		if mod.ID != s.LocateModID {
			continue
		}
		filters := logic.PrepareLocateLibraryMod(logic.LibraryMod{
			ID: mod.ID, Name: mod.Name, Type: string(mod.Type), Enabled: mod.IsEnabled,
		}, logic.LibraryFilters{
			Search: s.Search, Status: s.Status, Type: s.Type,
		})
		s.Search = filters.Search
		s.Status = filters.Status
		s.Type = filters.Type
		s.LocateModID = filters.RevealModID
		return
	}
	// A stale palette result must not leave a request pending or disturb the
	// user's filters and selection.
	s.LocateModID = ""
}

// SetError updates the asynchronous action message without holding the state
// mutex across an external call.
func (s *LibraryState) SetError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.Error = ""
		return
	}
	s.Error = err.Error()
}

func (s *LibraryState) errorMessage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Error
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
		uiapp.MKEmptyState(c, theme, "Library unavailable", err.Error())
		return
	}
	if message := state.errorMessage(); message != "" {
		ui.Text(c, message)
	}
	if w == nil || w.ActiveLibraryID == nil {
		state.prepareLocateMod(nil)
		empty := ui.Column(c).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Center).Justify(ui.Center).Gap(theme.SpaceUnit * 3)
		empty.Children(func() {
			fontSize, textColor := libraryEmptyTitleStyle(theme)
			ui.Text(c, "Activate a library").FontSize(fontSize).TextColor(textColor)
			ui.Text(c, "Create or select a modding profile to start managing installed mods.").FontSize(theme.FontBody).TextColor(ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)})
			button := ui.PrimaryButton(c, "Manage libraries").Padding(8, 12)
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
	ui.Row(c).FillWidth().Margin(0, 0, 12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		ui.Text(c, fmt.Sprintf("%d mods installed", len(mods))).FontSize(theme.FontBody).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			manage := libraryControl(c, "Manage Library", libraryManageIcon, false, false, false)
			uiapp.JourneyTraceElement("library.manage", manage)
			if manage.Clicked() {
				openManage()
			}
			sync := libraryControl(c, "Sync", librarySyncIcon, false, false, false)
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
			if libraryControl(c, "Import archives", libraryAddIcon, false, true, onImport == nil).Clicked() && onImport != nil {
				onImport()
			}
		})
	})
	if len(mods) == 0 {
		uiapp.MKPanel(c, theme, func() {
			ui.Column(c).FillWidth().MinHeight(220).AlignItems(ui.Center).Justify(ui.Center).Gap(theme.SpaceUnit * 2).Children(func() {
				ui.Text(c, "No mods installed").FontSize(theme.FontHeading).Bold()
				ui.Text(c, "Import mod archives or Sync to discover mods.").TextColor(ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)})
				if ui.PrimaryButton(c, "Select archives").Disabled(onImport == nil).Clicked() && onImport != nil {
					onImport()
				}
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
		controls := ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Label("Library controls")
		if !compactToolbar {
			controls.Wrap().Gap(8)
		}
		controls.Children(func() {
			selectAllText := "Select all"
			if compactToolbar {
				selectAllText = ""
			}
			if ui.CheckboxState(c, &checkAll, selectAllText).Label("Select all visible").Disabled(len(visible) == 0).Clicked() {
				for _, m := range visible {
					if checkAll == ui.CheckOn {
						state.Selection[m.ID] = true
					} else {
						delete(state.Selection, m.ID)
					}
				}
			}
			if compactToolbar {
				overflow := libraryControl(c, "More library options", libraryFilterIcon, state.openMenus[4], false, false)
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
							optionGroup("Sort", &state.Sort, librarySortOptions)
							optionGroup("Status", &state.Status, libraryStatusOptions)
							optionGroup("Type", &state.Type, libraryTypeOptions)
						})
					})
				}
			} else {
				ui.Row(c).Gap(4).Children(func() {
					libraryOptions(c, "Sort", librarySortIcon, &state.openMenus[0], &state.Sort, librarySortOptions)
					libraryOptions(c, "Filter", libraryFilterIcon, &state.openMenus[1], &state.Status, libraryStatusOptions)
					libraryOptions(c, "Mod type", libraryTypeIcon, &state.openMenus[2], &state.Type, libraryTypeOptions)
				})
			}
			bulk := libraryControl(c, "Bulk actions", libraryBulkIcon, state.openMenus[3], false, len(selected) == 0)
			if bulk.Clicked() {
				state.openMenus[3] = !state.openMenus[3]
			}
			if state.openMenus[3] {
				ui.Popover(c, bulk, &state.openMenus[3], func() {
					ui.Column(c).MinWidth(176).Gap(2).Children(func() {
						for _, action := range libraryBulkOptions {
							if ui.Button(c, action.label).FillWidth().Clicked() {
								state.openMenus[3] = false
								if action.value == models.BulkActionDelete {
									state.ConfirmDelete = true
								} else {
									runLibraryBulk(c, state, backend, lid, action.value, selected)
								}
							}
						}
					})
				})
			}
			if compactToolbar {
				ui.Box(c).Width(8).Shrink(0)
			}
			ui.Row(c).Padding(2).Gap(2).Margin(0, -5, 0, 0).Radius(6).Border(1, c.Theme().Border).Children(func() {
				for _, view := range libraryViews {
					control := libraryControl(c, view.label, view.icon, state.View == view.value, false, false)
					libraryPairTrace(c, "view."+view.value, control)
					if control.Clicked() {
						state.View = view.value
					}
				}
			})
			if !state.TitlebarSearch {
				ui.TextInput(c, &state.Search).Label("Search mods").Placeholder("Search mods…").Grow(1).MinWidth(144)
			}
		})
	}).Padding(8).Margin(0, 0, 12).Shrink(0).Label("library.toolbar.panel")
	libraryPairTrace(c, "toolbar", toolbar)
	if hidden > 0 {
		ui.Text(c, fmt.Sprintf("%d hidden selections remain included in bulk actions", hidden)).TextColor(c.Theme().TextMuted)
	}
	if state.ConfirmDelete {
		ui.Modal(c, &state.ConfirmDelete, func() {
			uiapp.MKPanel(c, theme, func() {
				ui.Text(c, "Delete selected mods?")
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "Cancel delete").Clicked() {
						state.ConfirmDelete = false
					}
					if ui.Button(c, "Confirm delete").Clicked() {
						runLibraryBulk(c, state, backend, lid, models.BulkActionDelete, selected)
						state.ConfirmDelete = false
					}
				})
			}).Width(320)
		})
	}
	if state.View == "list" {
		header := ui.Row(c).FillWidth().Padding(4, 0).Gap(8).AlignItems(ui.Center).Label("mod-list-header")
		header.Children(func() {
			ui.Box(c).Width(16).Shrink(0)
			ui.Box(c).Width(24).Shrink(0)
			name := ui.Text(c, "Name").FontSize(theme.FontSmall).Grow(1).MinWidth(0).TextColor(c.Theme().TextMuted)
			libraryPairTrace(c, "header.name", name)
			typeHeader := ui.Text(c, "Type").FontSize(theme.FontSmall).Width(110).Shrink(0).TextColor(c.Theme().TextMuted)
			libraryPairTrace(c, "header.type", typeHeader)
			statusHeader := ui.Text(c, "Enabled").FontSize(theme.FontSmall).Width(70).Shrink(0).TextColor(c.Theme().TextMuted)
			libraryPairTrace(c, "header.status", statusHeader)
		})
		libraryPairTrace(c, "list.header", header)
	}
	list := ui.Scroll(c).Grow(1).FillWidth().MinHeight(0).Label("Mod list")
	list.Children(func() {
		renderMod := func(m models.ModSummary) {
			selectMod := func() {
				chosen := state.Selection[m.ID]
				check := ui.Checkbox(c, &chosen, "").Label("Select " + m.Name).Shrink(0)
				libraryPairTrace(c, "check."+m.Name, check)
				if check.Clicked() {
					state.Selection[m.ID] = chosen
				}
			}
			showMod := func() {
				ui.Text(c, m.Name).SingleLine()
				ui.Text(c, string(m.Type)).SingleLine().FontSize(theme.FontSmall).TextColor(ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)})
			}
			enableMod := func() {
				enabled := m.IsEnabled
				control := ui.Switch(c, &enabled).Label("Enabled: " + m.Name).Shrink(0)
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
			focusLocate := func(e ui.Element) {
				if state.LocateModID == m.ID {
					e.Focus()
					state.LocateModID = ""
				}
			}
			if state.View == "icons" {
				ui.Column(c).FillWidth().Gap(6).Padding(34, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					libraryAvatar(c, m.Name, 64)
					ui.Text(c, m.Name).SingleLine().FillWidth().TextAlign(ui.Center)
				})
				ui.Box(c).Absolute().Left(6).Top(6).Children(selectMod)
				ui.Box(c).Absolute().Right(6).Top(6).Children(enableMod)
				return
			}
			if state.View == "list" {
				row := ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Label("mod." + m.ID)
				row.Children(func() {
					selectMod()
					avatar := libraryAvatar(c, m.Name, 24)
					libraryPairTrace(c, "avatar."+m.Name, avatar)
					name := ui.Text(c, m.Name).FontSize(theme.FontBody).SingleLine().Grow(1).MinWidth(0)
					libraryPairTrace(c, "name."+m.Name, name)
					typeLabel := ui.Text(c, string(m.Type)).FontSize(theme.FontSmall).Width(110).Shrink(0).TextColor(c.Theme().TextMuted)
					libraryPairTrace(c, "type."+m.Name, typeLabel)
					ui.Box(c).Width(70).Shrink(0).Padding(0, 0, 0, 8).Children(enableMod)
				})
				libraryPairTrace(c, "row."+m.Name, row)
				focusLocate(row)
				return
			}
			row := ui.Row(c).FillWidth().Gap(theme.SpaceUnit * 2).AlignItems(ui.Center)
			row.Children(func() {
				selectMod()
				libraryAvatar(c, m.Name, 48)
				ui.Column(c).Grow(1).MinWidth(0).Children(showMod)
				enableMod()
			})
			focusLocate(row)
		}
		switch state.View {
		case "list":
			for _, m := range visible {
				renderMod(m)
			}
		case "icons":
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				for _, m := range visible {
					card := uiapp.MKPanel(c, theme, func() { renderMod(m) }).Width(142).Height(142).Shrink(0).Padding(8).Label("library.card." + m.ID)
					if state.LocateModID == m.ID {
						card.Focus()
						state.LocateModID = ""
					}
				}
			})
		default:
			width, _ := c.Size()
			width -= 216                          // 184 px navigation and two 16 px Library margins.
			columns := max(1, int((width+8)/228)) // 220 px minimum card width plus an 8 px gap.
			ui.Grid(c).Columns(columns).Gap(8).Children(func() {
				for _, m := range visible {
					uiapp.MKPanel(c, theme, func() { renderMod(m) }).Height(70).Padding(12).Label("library.card." + m.ID)
				}
			})
		}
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
