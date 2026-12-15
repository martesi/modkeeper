package screens

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

type registryGrid struct {
	scroll   *ui.ScrollState
	revision uint64
}

type registryPresentation struct {
	registryDialogKey
	pending   bool
	grid      registryGrid
	workspace *models.LibraryWorkspace
}

// A no-op session refresh must not destroy a staged Match, its query or
// focus. Session snapshots are cloned per read; use the authoritative
// revision instead of pointer identity. Warning preferences and task busy
// state can change independently of that revision.
type registryDialogKey struct {
	detail                              *models.ForgeDetail
	versions                            *models.ForgeVersionsPage
	selected                            *models.ForgeVersion
	durability                          *uint64
	workspaceRevision, unversioned      uint64
	busy, warn, confirm, offline, stale bool
	rateLimitedUntil                    time.Time
	message                             string
}

func (s *RegistryState) dialogKey(w *models.LibraryWorkspace, revision uint64) registryDialogKey {
	key := registryDialogKey{
		detail: s.Detail, versions: s.Versions, selected: s.SelectedVersion, durability: s.matchDurabilityWarning,
		workspaceRevision: w.WorkspaceRevision, busy: s.BusyLibraryIDs[*w.ActiveLibraryID],
		warn: w.Settings.WarnIncompatibleForgeInstall, confirm: s.ConfirmIncompatible,
		offline: s.Offline, stale: s.Results.Mods.Stale || s.Results.Addons.Stale,
		rateLimitedUntil: s.RateLimitedUntil, message: s.Error,
	}
	if key.workspaceRevision == 0 {
		key.unversioned = revision
	}
	return key
}

// Keep the logical trigger, not an Element: returning from another route
// or installing a version may have replaced the original button.
type registryTrigger struct {
	kind    models.ForgeKind
	id      uint32
	install bool
}

func (s *RegistryState) bindRegistryTrigger(button ui.Element, item models.ForgeSearchItem, install bool) {
	trigger := registryTrigger{item.Kind, item.ID, install}
	if s.returnFocus && s.trigger == trigger {
		button.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
	button.OnClick(func() { s.change(func() { s.trigger = trigger; s.open(item) }) })
}

func (s *RegistryState) dismissInspector(escape bool) {
	s.change(func() {
		if escape && s.ConfirmIncompatible {
			s.cancelRegistryWarning()
			return
		}
		if escape && s.scroll.sheet != nil && s.scroll.sheet.Peek() {
			s.scroll.sheet.Set(false)
			return
		}
		s.returnFocus = true
		s.clearInspector()
	})
}

func (s *RegistryState) cancelRegistryWarning() {
	if s.SelectedVersion != nil {
		s.returnInstall = s.SelectedVersion.ID
	}
	s.ConfirmIncompatible = false
	s.SelectedVersion = nil
	s.PendingLibraryID = ""
}

func renderRegistryError(s *RegistryState, t uiapp.Theme) {
	message := registryErrorDetail(s.Error)
	if s.retryOperation == registryRetrySearch {
		message = registrySearchErrorDescription(s.Error)
	}
	ui.Text(message).Style(style.Width(style.Fill), style.TextColor(style.RGBA(uint8(t.Danger>>24), uint8(t.Danger>>16), uint8(t.Danger>>8), float32(uint8(t.Danger))/255)))
	retry := ui.Button(locales.CommonActionRetry()).Disabled(!s.RateLimitedUntil.IsZero() && time.Now().Before(s.RateLimitedUntil))
	retry.OnClick(func() { s.change(s.retry) })
}

// RootView remounts Registry after installing a new application theme.
// Keep the opaque surfaces and fixed spacing scoped to that mount.
func registryThemeSnapshot() *ui.Theme {
	return ui.Untrack(ui.Current().Theme)
}

// Only Registry is modal. A window-wide DialogBase would also block the
// title bar and rail, including navigation to manage the active library.
func renderRegistryOverlay(s *RegistryState, origin uiapp.ShellContentOrigin, view *ui.Signal[registryPresentation]) {
	c := ui.Current()
	surface := registryThemeSnapshot().Resolve(style.Palette.Surface)
	surface.A = 255
	motion := &ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}
	bounds := func(expanded *ui.Signal[bool]) style.Attr {
		return style.Dynamic(func() style.Attr {
			r := origin()
			left := r.X
			if expanded != nil && !expanded.Get() {
				left = max(left, c.Size().Get().Width-460)
			}
			return style.Of(style.Position(style.Absolute), style.Left(left), style.Top(r.Y), style.Right(0), style.Bottom(0))
		})
	}
	ui.Overlay(func() {
		ui.Show(func() bool { return view.Get().detail != nil }, func() {
			s.mu.Lock()
			scroll := &s.scroll
			if scroll.detail == nil || scroll.detailGeneration != s.openGeneration {
				scroll.detail, scroll.releases, scroll.detailGeneration = ui.NewScrollState(), ui.NewScrollState(), s.openGeneration
				scroll.focusSheet = s.trigger.install && s.Versions != nil && len(s.Versions.Versions) > 0
				scroll.sheet, scroll.expanded = ui.NewSignal(scroll.focusSheet), ui.NewSignal(false)
			}
			expanded := scroll.expanded
			s.mu.Unlock()
			scrim := ui.Box().Style(bounds(nil), style.Background(style.RGBA(0, 0, 0, .15)), ui.Animate(motion), style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0))).AccessHidden(true).OnClick(func() { s.dismissInspector(true) })
			ui.Column().Role(ui.RoleDialog).Label(locales.RegistryA11yDetails()).
				Style(bounds(expanded), style.Background(surface), style.BorderWidth(0, 0, 0, 1), style.BorderColor(style.Palette.Border), ui.Animate(motion), style.Enter(style.X(32)), style.Exit(style.X(32), style.Opacity(0))).
				OnPointer(func(ui.PointerEvent) {}). // Blank panel chrome is not the scrim.
				OverlayShortcut(0, ui.KeyEscape, func() { s.dismissInspector(true) }).
				Children(func() {
					ui.Column().Role(ui.RoleComplementary).Label(locales.RegistryA11yDetails()).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
						// Mount and focus Close once, not on each compatibility,
						// workspace, or install refresh inside the dialog.
						renderRegistryInspectorHeader(s, view)
						ui.DynamicOn(func() registryDialogKey { return view.Get().registryDialogKey }, func(_ registryDialogKey) { renderRegistryDialog(s, view.Peek(), scrim) })
					})
				})
		})
	})
}

func renderRegistryDialog(s *RegistryState, v registryPresentation, scrim ui.Element) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.detail == nil || s.Detail != v.detail {
		return
	}
	if s.Error != "" {
		renderRegistryError(s, s.Theme)
	}
	renderRegistryInspector(s, v.workspace, s.scroll.detail, scrim)
	s.returnInstall = 0
}
