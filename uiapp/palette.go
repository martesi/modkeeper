package uiapp

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/icons"
)

// PaletteItem is an action shown by the command palette.
type PaletteItem struct {
	ID, Label, Hint, Group string
	OnPick                 func()
}

// Palette is the state and view for the app-wide command/search palette.
type Palette struct {
	open          bool
	query         string
	label         string
	placeholder   string
	items         []PaletteItem
	selection     int
	selectOnOpen  bool
	ensureVisible bool
	contextual    bool
	registry      bool
	OnQueryChange func(string)
	OnLocate      func(string)
}

func NewPalette() *Palette { return &Palette{} }

func (p *Palette) Open() {
	p.open = true
	p.selection = 0
	p.selectOnOpen = false
	if paletteTraceEnabled {
		paletteTrace("open", map[string]any{"query": p.query})
	}
}

// OpenForSearch opens the palette with the current query fully selected,
// matching the Ctrl+F behavior of the original frontend.
func (p *Palette) OpenForSearch(query string) {
	p.open = true
	p.query = query
	p.selection = 0
	p.selectOnOpen = true
	if paletteTraceEnabled {
		paletteTrace("open-search", map[string]any{"query": p.query})
	}
}

func (p *Palette) Close() {
	if paletteTraceEnabled {
		paletteTrace("close", map[string]any{"wasOpen": p.open})
	}
	p.open = false
}
func (p *Palette) IsOpen() bool          { return p.open }
func (p *Palette) SetQuery(query string) { p.query = query; p.selection = 0 }
func (p *Palette) Query() string         { return p.query }
func (p *Palette) SetItems(items []PaletteItem) {
	previous := p.filteredItems()
	selectedID := ""
	if p.selection >= 0 && p.selection < len(previous) {
		selectedID = previous[p.selection].ID
	}
	p.items = append(p.items[:0], items...)
	filtered := p.filteredItems()
	if selectedID != "" {
		for i, item := range filtered {
			if item.ID == selectedID {
				if i != p.selection {
					p.selection = i
					p.ensureVisible = true
				}
				return
			}
		}
		p.selection = 0
		return
	}
	if n := len(filtered); p.selection >= n {
		p.selection = max(0, n-1)
	}
}

// SetSearchContext sets the screen-specific copy shown by the shared palette.
func (p *Palette) SetSearchContext(label, placeholder string) {
	p.label, p.placeholder = label, placeholder
}

// HandleKey takes palette shortcuts and navigation keys. Text composition is
// delivered by MyGo as a separate input event, not as a Key, and is therefore
// not interpreted here.
func (p *Palette) HandleKey(mods ui.Modifiers, key ui.Key) bool {
	if !p.open {
		if mods&(ui.Ctrl|ui.Super) != 0 && (key == ui.KeyK || key == ui.KeyF) {
			p.Open()
			return true
		}
		return false
	}
	switch key {
	case ui.KeyEscape:
		p.Close()
		return true
	case ui.KeyUp:
		if p.selection > 0 {
			p.selection--
			p.ensureVisible = true
		}
		return true
	case ui.KeyDown:
		if n := len(p.filteredItems()); n > 0 && p.selection < n-1 {
			p.selection++
			p.ensureVisible = true
		}
		return true
	case ui.KeyEnter:
		items := p.filteredItems()
		if p.selection >= 0 && p.selection < len(items) {
			item := items[p.selection]
			p.Close()
			if item.OnPick != nil {
				item.OnPick()
			}
		}
		return true
	}
	return false
}

func (p *Palette) filteredItems() []PaletteItem {
	query := strings.ToLower(strings.TrimSpace(p.query))
	out := make([]PaletteItem, 0, len(p.items))
	for _, item := range p.items {
		if p.contextual && query == "" && (p.registry || item.Group != "Mods") {
			continue
		}
		matchText := item.Label
		if item.Group != "Mods" {
			matchText += " " + item.Hint
		}
		if query == "" || strings.Contains(strings.ToLower(matchText), query) {
			out = append(out, item)
		}
	}
	return out
}

// View builds the modal palette. DialogBase handles outside presses, Escape,
// and returning focus to the element that opened the dialog.
func (p *Palette) View(c *ui.Context, theme Theme) {
	if !p.open {
		if paletteTraceEnabled {
			paletteTrace("state", map[string]any{"open": false, "query": p.query})
		}
		return
	}
	ui.DialogBase(c, &p.open, func(backdrop, panel ui.Element) {
		backdrop.FillWidth().FillHeight().Background(ui.RGBA(0, 0, 0, 0.30))
		// Surface tokens may include a slight translucency for regular controls;
		// the modal panel must be opaque so page content cannot show through it.
		panelSurface := color(theme.Surface)
		panelSurface.A = 0xff
		width, height := c.Size()
		panel.Width(min(640, max(1, width-32))).MaxHeight(max(1, height-32)).Radius(theme.Radius).Background(panelSurface).Border(1, color(theme.Border)).Children(func() {
			query := p.query
			label, placeholder := p.label, p.placeholder
			if label == "" {
				label, placeholder = "Search destinations", "Search mods and commands…"
			}
			ui.Row(c).FillWidth().Height(56).Padding(0, 16).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(color(theme.Border)).Children(func() {
				ui.Icon(c, icons.Search).Size(16, 16).TextColor(color(theme.MutedForeground))
				input := ui.TextInputBase(c, &query).Label(label).Placeholder(placeholder).Grow(1).MinWidth(0).FontSize(16).
					OnTextKey(func(key ui.TextKey) bool {
						if key.Mods != 0 {
							return false
						}
						switch key.Key {
						case ui.KeyUp, ui.KeyDown, ui.KeyEnter:
							return p.HandleKey(0, key.Key)
						}
						return false
					})
				if p.selectOnOpen {
					input.SetTextSelection(0, len([]rune(p.query)))
					p.selectOnOpen = false
				}
				ui.Text(c, "Esc").Shrink(0).FontSize(10).TextColor(color(theme.MutedForeground)).
					Padding(2, 4).Radius(2).Border(1, color(theme.Border))
				close := ui.ButtonBase(c).Label("Close search").Tooltip("Close (Esc)").
					Size(32, 32).Shrink(0).Center().Radius(4)
				closeColor := theme.MutedForeground
				if close.Hovered() {
					close.Background(color(theme.SurfaceHover))
					closeColor = theme.Foreground
				}
				close.Children(func() { ui.Text(c, "×").FontSize(18).TextColor(color(closeColor)) })
				if close.Clicked() {
					p.Close()
				}
			})
			if query != p.query {
				p.query = query
				p.selection = 0
				if p.OnQueryChange != nil {
					p.OnQueryChange(query)
				}
			}
			items := p.filteredItems()
			if paletteTraceEnabled {
				bounds := panel.Bounds()
				paletteTrace("panel", map[string]any{"open": p.open, "query": p.query, "count": len(items), "x": float64(bounds.X), "y": float64(bounds.Y), "w": float64(bounds.W), "h": float64(bounds.H)})
			}
			if len(items) == 0 && p.registry && strings.TrimSpace(p.query) == "" {
				ui.Text(c, placeholder).Padding(12, 16).FontSize(12).TextColor(color(theme.MutedForeground))
			} else if len(items) == 0 {
				empty := "No results"
				if p.contextual && !p.registry {
					empty = "No matching mods"
				}
				ui.Text(c, empty).Padding(16).TextColor(color(theme.MutedForeground))
			}
			if len(items) == 0 {
				return
			}
			ui.Scroll(c).FillWidth().MaxHeight(min(320, max(1, height-112))).Padding(8).Children(func() {
				group := ""
				for i, item := range items {
					if item.Group != "" && !(p.contextual && item.Group == "Mods") && item.Group != group {
						group = item.Group
						ui.Text(c, group).FillWidth().Padding(8, 12).FontSize(theme.FontSmall).TextColor(color(theme.MutedForeground))
					}
					row := ui.ButtonBase(c).Label(item.Label).FillWidth().Height(36).Padding(0, 12).Radius(theme.Radius)
					if paletteTraceEnabled {
						bounds := row.Bounds()
						paletteTrace("row", map[string]any{"query": p.query, "count": len(items), "id": item.ID, "label": item.Label, "x": float64(bounds.X), "y": float64(bounds.Y), "w": float64(bounds.W), "h": float64(bounds.H)})
					}
					if i == p.selection && p.ensureVisible {
						row.ScrollIntoView()
						p.ensureVisible = false
					}
					if row.Clicked() {
						if paletteTraceEnabled {
							paletteTrace("row-clicked", map[string]any{"id": item.ID, "query": p.query})
						}
						p.Close()
						if item.OnPick != nil {
							if paletteTraceEnabled {
								paletteTrace("action-start", map[string]any{"id": item.ID, "open": p.open})
							}
							item.OnPick()
							if paletteTraceEnabled {
								paletteTrace("action-end", map[string]any{"id": item.ID, "open": p.open})
							}
						}
					}
					if i == p.selection || row.Hovered() {
						row.Background(color(theme.SurfaceHover))
					}
					row.Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, item.Label).Grow(1).MinWidth(0).SingleLine().TextColor(color(theme.Foreground))
							if item.Hint != "" {
								ui.Text(c, item.Hint).FontSize(theme.FontSmall).TextColor(color(theme.MutedForeground))
							}
						})
					})
				}
			})
		})
	})
	if paletteTraceEnabled {
		paletteTrace("state", map[string]any{"open": p.open, "query": p.query})
	}
}
