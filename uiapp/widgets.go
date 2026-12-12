package uiapp

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// MKAccentSwatches builds accessible circular accent choices.
func MKAccentSwatches(c *ui.Context, theme Theme, selected string, onSelect func(string)) ui.Element {
	row := ui.Row(c).Gap(theme.SpaceUnit * 2).AlignItems(ui.Center)
	row.Children(func() {
		for _, swatch := range logic.AccentSwatches {
			value := swatch.Value
			e := ui.RadioBase(c, &selected, value).Label(accentSwatchLabel(value)).Width(28).Height(28).Padding(3).Radius(99)
			if e.Changed() && onSelect != nil {
				onSelect(value)
			}
			e.Draw(func(p *ui.Painter, r ui.Rect) {
				swatchColor := color(accentSwatchColor(theme, value))
				if selected == value {
					p.Fill(r, swatchColor, 99)
					p.Stroke(r, ui.Color{R: 255, G: 255, B: 255, A: 255}, 99, 2)
					halo := ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}
					p.Stroke(halo, swatchColor, 99, 2)
				} else {
					swatchColor.A = 140
					p.Fill(r, swatchColor, 99)
				}
			})
		}
	})
	return row
}

// MKSegmented builds a compact, accessible segmented radio group.
func MKSegmented(c *ui.Context, theme Theme, options []string, index int, onSelect func(int)) ui.Element {
	parts := ui.SegmentedBase(c, &index, len(options))
	parts.Track.Padding(3).Radius(4).Border(1, color(theme.Border)).Background(color(theme.Muted)).Children(func() {
		for i, option := range options {
			seg := parts.Segment(i).Height(28).Padding(6, 12).Radius(3).Label(option)
			if i == index {
				seg.Background(color(theme.Surface)).TextColor(color(theme.Foreground))
			}
			seg.Children(func() { ui.Text(c, option).SingleLine() })
		}
	})
	if parts.Track.Changed() && onSelect != nil && index >= 0 && index < len(options) {
		onSelect(index)
	}
	return parts.Track
}

// MKSearchField builds a focusable search pill with a shortcut badge.
func MKSearchField(c *ui.Context, theme Theme, placeholder, shortcut string, value *string) ui.Element {
	box := ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 12).Radius(999).Background(color(theme.Surface)).Border(1, color(theme.Border))
	box.Children(func() {
		input := ui.TextInputBase(c, value).Label(placeholder).Placeholder(placeholder).FillWidth()
		_ = input
		ui.Badge(c, shortcut).Padding(2, 6).Radius(6).Background(color(theme.Muted)).TextColor(color(theme.MutedForeground))
	})
	return box
}

// MKNavRailItem builds a compact navigation rail row.
func MKNavRailItem(c *ui.Context, theme Theme, label string, selected bool, onClick func()) ui.Element {
	e := ui.ButtonBase(c).Label(label).FillWidth().Padding(8, 10).Radius(theme.Radius)
	if e.Clicked() && onClick != nil {
		onClick()
	}
	e.Children(func() {
		row := ui.Row(c).Gap(8).AlignItems(ui.Center)
		row.Children(func() {
			bar := ui.Box(c).Width(3).Height(18).Radius(2)
			if selected {
				bar.Background(color(theme.Primary))
			}
			ui.Text(c, "◈").TextColor(color(theme.MutedForeground))
			ui.Text(c, label).TextColor(color(theme.Foreground))
		})
	})
	return e
}

// MKButtonOptions controls the common disabled and busy button states.
type MKButtonOptions struct {
	Disabled bool
	Busy     bool
}

// MKPrimaryButton builds a prominent action button.
func MKPrimaryButton(c *ui.Context, theme MKTheme, label string, options MKButtonOptions) ui.Element {
	var e ui.Element
	if options.Busy {
		e = ui.PrimaryButton(c, "").Label(label)
	} else {
		e = ui.PrimaryButton(c, label)
	}
	e = e.
		Padding(10, 16).
		Radius(theme.Radius).
		Background(color(theme.Primary)).
		TextColor(color(theme.PrimaryText)).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if options.Busy {
		e.Children(func() {
			ui.Text(c, locales.CommonActionPending(label)).SingleLine()
			ui.Spinner(c).Label(locales.CommonActionInProgress())
		})
		e.Description(locales.CommonActionInProgress())
	}
	return e
}

// MKSecondaryButton builds a neutral action button.
func MKSecondaryButton(c *ui.Context, theme MKTheme, label string, options MKButtonOptions) ui.Element {
	var e ui.Element
	if options.Busy {
		e = ui.Button(c, "").Label(label)
	} else {
		e = ui.Button(c, label)
	}
	e = e.
		Padding(10, 16).
		Radius(theme.Radius).
		Background(color(theme.Secondary)).
		TextColor(color(theme.SecondaryText)).
		Border(1, color(theme.Border)).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if options.Busy {
		e.Children(func() {
			ui.Text(c, locales.CommonActionPending(label)).SingleLine()
			ui.Spinner(c).Label(locales.CommonActionInProgress())
		})
		e.Description(locales.CommonActionInProgress())
	}
	return e
}

// MKIconButton builds a named icon-only button. Children supplies its visual.
func MKIconButton(c *ui.Context, theme MKTheme, accessibleName, tooltip string, options MKButtonOptions, children func()) ui.Element {
	e := ui.Button(c, "").
		Label(accessibleName).
		Tooltip(tooltip).
		Padding(theme.SpaceUnit*2).
		Radius(theme.Radius).
		Background(color(theme.Secondary)).
		TextColor(color(theme.SecondaryText)).
		Border(1, color(theme.Border)).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if options.Busy || children != nil {
		e.Children(func() {
			if options.Busy {
				ui.Spinner(c).Label(locales.CommonActionInProgress())
			} else {
				children()
			}
		})
	}
	return e
}

// MKPanel builds a themed content card.
func MKPanel(c *ui.Context, theme MKTheme, children func()) ui.Element {
	e := ui.Column(c).
		FillWidth().
		Gap(theme.SpaceUnit*3).
		Padding(theme.SpaceUnit*4).
		Radius(theme.Radius).
		Background(color(theme.Surface)).
		Border(1, color(theme.Border))
	if children != nil {
		e.Children(children)
	}
	return e
}

// MKBadge builds a compact status label.
func MKBadge(c *ui.Context, theme MKTheme, label string) ui.Element {
	return ui.Badge(c, label).
		Padding(theme.SpaceUnit, theme.SpaceUnit*2).
		Radius(theme.Radius).
		Background(color(theme.Muted)).
		TextColor(color(theme.Foreground))
}

// MKFormField builds a labeled field with optional helper or error text.
func MKFormField(c *ui.Context, theme MKTheme, label, helper, problem string, control func()) ui.Element {
	if control == nil {
		control = func() {}
	}
	return ui.Field(c, label, control).
		Description(helper).
		Error(problem).
		Gap(theme.SpaceUnit)
}

// MKProgress builds a labeled determinate or indeterminate progress bar.
func MKProgress(c *ui.Context, theme MKTheme, label string, value float64) ui.Element {
	e := ui.Progress(c, value).Label(label).TextColor(color(theme.Primary)).Background(color(theme.Muted))
	return e
}

// MKEmptyState builds a quiet placeholder for a screen with no content.
func MKEmptyState(c *ui.Context, theme MKTheme, title, message string) ui.Element {
	e := ui.Column(c).
		FillWidth().
		Gap(theme.SpaceUnit * 2).
		Padding(theme.SpaceUnit * 8).
		AlignItems(ui.Center).
		Justify(ui.Center)
	e.Children(func() {
		ui.Text(c, title).FontSize(theme.FontHeading).Bold().TextColor(color(theme.Foreground))
		ui.Text(c, message).FontSize(theme.FontBody).TextColor(color(theme.MutedForeground))
	})
	return e
}

// MKSectionHeader builds a section title with optional supporting text.
func MKSectionHeader(c *ui.Context, theme MKTheme, title, subtitle string) ui.Element {
	e := ui.Column(c).FillWidth().Gap(theme.SpaceUnit)
	e.Children(func() {
		ui.Text(c, title).FontSize(theme.FontHeading).FontWeight(500).TextColor(color(theme.Foreground))
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(theme.FontBody).TextColor(color(theme.MutedForeground))
		}
	})
	return e
}
