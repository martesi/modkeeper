package screens

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
)

type registryMatchOption struct{ id, text, path string }

// The backend's installed path is usually absolute. Only display the actual
// suffix below the active library, never its root or a guessed mod location.
func registryMatchPath(root string, installed *string) string {
	if installed == nil || !filepath.IsAbs(root) || !filepath.IsAbs(*installed) ||
		filepath.Clean(root) != root || filepath.Dir(root) == root || filepath.Clean(*installed) != *installed {
		return ""
	}
	rel, err := filepath.Rel(root, *installed)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return ""
	}
	rel = filepath.ToSlash(rel)
	if !fs.ValidPath(rel) || strings.ContainsAny(rel, ":\\") || strings.IndexFunc(rel, unicode.IsControl) >= 0 {
		return ""
	}
	return rel
}

// Only a staged ID still in the filtered list can be confirmed. Clearing
// the filter reveals a previous choice without selecting anything new.
func renderRegistryMatchPicker(t uiapp.MKTheme, workspace *models.LibraryWorkspace, choice *ui.Signal[string], mods []models.ModSummary) *ui.Memo[string] {
	root := ""
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == *workspace.ActiveLibraryID {
			root = entry.Summary.LibraryRoot
			break
		}
	}
	options := make([]registryMatchOption, 0, len(mods))
	for _, mod := range mods {
		label := mod.Name
		if mod.Version != nil && *mod.Version != "" {
			label = locales.RegistryDetailLocalModVersion(label, *mod.Version)
		}
		options = append(options, registryMatchOption{id: mod.ID, text: label, path: registryMatchPath(root, mod.InstalledPath)})
	}
	query := ui.NewSignal("")
	filtered := ui.NewMemoFunc(func() []registryMatchOption {
		needle := strings.ToLower(strings.TrimSpace(query.Get()))
		if needle == "" {
			return options
		}
		var matches []registryMatchOption
		for _, o := range options {
			if strings.Contains(strings.ToLower(o.text), needle) {
				matches = append(matches, o)
			}
		}
		return matches
	}, slices.Equal[[]registryMatchOption])
	label := locales.RegistryDetailMatchExistingInstallLabel()
	ui.Column().Style(style.Width(style.Fill), style.MinHeight(0), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(label).Style(style.FontSize(t.FontSmall), style.FontWeight(500))
			ui.Text(func() string { return locales.RegistryDetailMatchResultCount(len(filtered.Get())) }).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
		})
		search := ui.SearchField(query).Placeholder(locales.RegistryDetailMatchSearch())
		search.Label(locales.RegistryDetailMatchSearch()).AutoFocus().
			Style(style.Width(style.Fill), style.Height(30), style.NoShrink(true), style.FontSize(t.FontSmall), style.Radius(5))
			// The result area alone may shrink when the popup flips above a
		// version row. Its height stays stable when the filter changes.
		results := ui.Column().Role(ui.RoleGroup).Label(label).
			Style(style.Width(style.Fill), style.MinHeight(0), style.Height(min(168, len(options)*58)),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6),
				style.Background(style.Palette.Surface), style.Padding(3))
		search.Controls(results)
		results.Children(func() {
			ui.DynamicOn(query.Get, func(raw string) {
				renderRegistryMatchOptions(t, search, filtered.Peek(), raw, choice)
			})
		})
	})
	return ui.NewMemo(func() string {
		id := choice.Get()
		if id != "" && slices.ContainsFunc(filtered.Get(), func(o registryMatchOption) bool { return o.id == id }) {
			return id
		}
		return ""
	})
}

// The list keeps keyboard focus in Search so typing can refine the query
// even after moving through the results. Highlighting is not a choice.
func renderRegistryMatchOptions(t uiapp.MKTheme, search *ui.TextInputElement, options []registryMatchOption, query string, choice *ui.Signal[string]) {
	search.ActiveDescendant(ui.Element{})
	if len(options) == 0 {
		search.OnTextKey(func(k ui.TextKey) bool { return k.Key == ui.KeyEnter })
		ui.Text(locales.RegistryDetailMatchNoResults()).Role(ui.RoleStatus).Style(style.Padding(8), style.Width(style.Fill), style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
		return
	}
	staged := choice.Peek()
	if query != "" {
		staged = ""
	}
	index := slices.IndexFunc(options, func(o registryMatchOption) bool { return o.id == staged })
	active := ui.NewSignal(staged)
	list := ui.List(options, func(o registryMatchOption) string { return o.id }, func(o registryMatchOption, row ui.ListRow) {
		row.Element().OnClick(func() {
			index = row.Index()
			choice.Set(o.id)
		})
		ui.Effect(func() {
			if row.Selected() {
				search.ActiveDescendant(row.Element())
			}
		})
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(o.text).Tooltip(o.text).Style(style.FontSize(t.FontSmall), style.Width(style.Fill), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…"))
			if o.path != "" {
				row.Element().Description(o.path)
				ui.Text(o.path).Tooltip(o.path).Style(style.FontSize(t.FontSmall-1), style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"),
					style.Dynamic(func() style.Attr {
						if !row.Selected() {
							return style.TextColor(style.Palette.TextMuted)
						}
						return style.TextColor(style.Palette.Text)
					}))
			}
		})
		ui.Icon(icons.MaterialCheck).Hidden(func() bool { return choice.Get() != o.id }).
			Style(style.Width(14), style.Height(14), style.NoShrink(true))
	}).Select(active).KeepFocus().SelectionColor(style.Palette.Accent.Alpha(.10)).
		Label(locales.RegistryDetailMatchExistingInstallLabel()).Role(ui.RoleListBox).
		RowLabel(func(o registryMatchOption) string { return o.text }).
		RowStyle(style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Padding(5, 8), style.Gap(4), style.Radius(4), style.Hover(style.Background(style.Palette.SurfaceHover)))).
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
				choice.Set(options[index].id)
			} else if len(options) == 1 {
				highlight(0)
				choice.Set(options[0].id)
			} else {
				highlight(0)
			}
		default:
			return false
		}
		return true
	})
}
