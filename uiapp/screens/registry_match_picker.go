package screens

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func renderRegistryLocalMatchSelect(t uiapp.MKTheme, choice *ui.Signal[string], mods []models.ModSummary) {
	labelFor := func(mod models.ModSummary) string {
		if mod.Version != nil && *mod.Version != "" {
			return locales.RegistryDetailLocalModVersion(mod.Name, *mod.Version)
		}
		return mod.Name
	}
	selectedLabel := func() string {
		selected := choice.Get()
		for _, mod := range mods {
			if mod.ID == selected {
				return labelFor(mod)
			}
		}
		return locales.RegistryDetailMatchSelectPlaceholder()
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		label := locales.RegistryDetailMatchExistingInstallLabel()
		ui.Text(label).Style(style.FontSize(t.FontSmall), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
		open := ui.NewSignal(false)
		selectField := ui.SelectBaseOpen(choice, open)
		selectField.Trigger.Label(label).Value(selectedLabel).
			Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10), style.Gap(8), style.Radius(6),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface),
				style.Align(style.Center), style.Justify(style.SpaceBetween), style.Focused(style.BorderColor(style.Palette.Accent))).
			Children(func() {
				ui.Text(selectedLabel).Tooltip(selectedLabel).
					Style(style.FontSize(t.FontSmall), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				ui.Icon(selectChevronIcon).
					Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
		selectField.Popup(func(panel ui.Element) {
			// The native select still handles outside press, Escape and Tab.
			panel.Role(ui.RoleGroup).Label(label).Style(style.Padding(5), style.Gap(4), style.Radius(6),
				style.Background(asColor(t.Surface|0xff)), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
			query := ui.NewSignal("")
			search := ui.SearchField(query).Placeholder(locales.RegistryDetailMatchSearch())
			search.Label(locales.RegistryDetailMatchSearch()).AutoFocus().
				Style(style.Width(style.Fill), style.Height(30), style.NoShrink(true), style.FontSize(t.FontSmall), style.Radius(5))
			stage := func(id string) {
				choice.Set(id)
				open.Set(false)
			}
			// Keep the picker and its input anchored during filtering; only
			// the result rows scroll. A new query drops the old highlight.
			results := ui.Column().Style(style.Width(style.Fill), style.MinHeight(0), style.Height(min(168, len(mods)*44)))
			search.Controls(results.Role(ui.RoleGroup).Label(label))
			results.Children(func() {
				ui.DynamicOn(query.Get, func(raw string) {
					var options []registryMatchOption
					needle := strings.ToLower(strings.TrimSpace(raw))
					for _, mod := range mods {
						text := labelFor(mod)
						if strings.Contains(strings.ToLower(text), needle) {
							options = append(options, registryMatchOption{id: mod.ID, text: text})
						}
					}
					renderRegistryMatchOptions(t, search, options, choice.Peek(), raw, stage)
				})
			})
		}, ui.Placement{MatchWidth: true, Offset: 4})
	})
}

type registryMatchOption struct{ id, text string }

// The list keeps keyboard focus in Search so typing can refine the query
// even after moving through the results. Highlighting is not a choice.
func renderRegistryMatchOptions(t uiapp.MKTheme, search *ui.TextInputElement, options []registryMatchOption, staged, query string, stage func(string)) {
	search.ActiveDescendant(ui.Element{})
	if len(options) == 0 {
		search.OnTextKey(func(k ui.TextKey) bool { return k.Key == ui.KeyEnter })
		ui.Text(locales.RegistryDetailMatchNoResults()).Role(ui.RoleStatus).Style(style.Padding(8), style.Width(style.Fill), style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
		return
	}
	if query != "" {
		staged = ""
	}
	index := slices.IndexFunc(options, func(o registryMatchOption) bool { return o.id == staged })
	active := ui.NewSignal(staged)
	list := ui.List(options, func(o registryMatchOption) string { return o.id }, func(o registryMatchOption, row ui.ListRow) {
		row.Element().OnClick(func() { stage(o.id) })
		ui.Effect(func() {
			if row.Selected() {
				search.ActiveDescendant(row.Element())
			}
		})
		ui.Text(o.text).Tooltip(o.text).Style(style.FontSize(t.FontSmall), style.Width(style.Fill), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…"))
	}).Select(active).KeepFocus().Label(locales.RegistryDetailMatchExistingInstallLabel()).Role(ui.RoleListBox).
		RowLabel(func(o registryMatchOption) string { return o.text }).
		RowStyle(style.Of(style.Padding(6, 8), style.Radius(4), style.Hover(style.Background(style.Palette.SurfaceHover)))).
		Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0))
	list.KeepScrollbars(true)
	highlight := func(i int) {
		index = max(0, min(i, len(options)-1))
		active.Set(options[index].id)
		list.ScrollTo(index, 0)
	}
	if index >= 0 {
		list.ScrollTo(index, 0)
	}
	search.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 {
			return false
		}
		if k.Text() != query {
			return k.Key == ui.KeyEnter // do not stage a row from the previous query
		}
		switch k.Key {
		case ui.KeyDown:
			highlight(index + 1)
		case ui.KeyUp:
			if index < 0 {
				highlight(len(options) - 1)
			} else {
				highlight(index - 1)
			}
		case ui.KeyPageDown:
			highlight(index + 5)
		case ui.KeyPageUp:
			highlight(index - 5)
		case ui.KeyEnd, ui.KeyHome:
			if index < 0 {
				return false
			}
			if k.Key == ui.KeyEnd {
				highlight(len(options) - 1)
			} else {
				highlight(0)
			}
		case ui.KeyEnter:
			if index >= 0 {
				stage(options[index].id)
			} else if len(options) == 1 {
				stage(options[0].id)
			} else {
				highlight(0)
			}
		default:
			return false
		}
		return true
	})
}
