package uiapp

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// MKAccentSwatches builds accessible circular accent choices.
func MKAccentSwatches(theme Theme, selected string, onSelect func(string)) ui.Element {
	choice := ui.NewSignal(selected)
	row := ui.Row().Style(s.Gap(theme.SpaceUnit*2), s.Align(s.Center))
	row.Children(func() {
		for _, swatch := range logic.AccentSwatches {
			value := swatch.Value
			e := ui.RadioBase(choice, value).Label(accentSwatchLabel(value)).Style(s.Width(28), s.Height(28), s.Padding(3), s.Radius(99))
			e.OnChange(func() {
				if onSelect != nil {
					onSelect(value)
				}
			})
			ui.Watch(func() bool { return choice.Get() == value }, func(_, _ bool) { e.Repaint() })
			e.Draw(func(p *ui.Painter, r ui.Rect) {
				swatchColor := color(accentSwatchColor(theme, value))
				if choice.Peek() == value {
					p.Fill(r, swatchColor, 99)
					p.Border(r, s.RGB(255, 255, 255), 2, 99)
					halo := ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}
					p.Border(halo, swatchColor, 2, 99)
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
func MKSegmented(theme Theme, options []string, index int, onSelect func(int)) ui.Element {
	return MKSegmentedWithDisabled(theme, options, index, nil, onSelect)
}

// MKSegmentedWithDisabled keeps unavailable choices visible and lets MyGo
// skip their radio buttons for pointer, keyboard and accessibility actions.
func MKSegmentedWithDisabled(theme Theme, options []string, index int, disabled func(int) bool, onSelect func(int)) ui.Element {
	choice := ui.NewSignal(index)
	parts := ui.SegmentedBase(choice)
	parts.Group.Style(s.Padding(3), s.Radius(4), s.BorderWidth(1), s.BorderColor(color(theme.Border)),
		s.Background(color(theme.Muted))).Children(func() {
		for i, option := range options {
			seg := parts.Segment().Style(s.Height(28), s.Padding(6, 12), s.Radius(3),
				s.Checked(s.Background(color(theme.Surface)), s.TextColor(color(theme.Foreground)))).Label(option)
			if disabled != nil && disabled(i) {
				seg.Disabled(true)
			}
			seg.Children(func() { ui.Text(option).Style(s.SingleLine(true)) })
		}
	}).OnChange(func() {
		if index := choice.Peek(); onSelect != nil && index >= 0 && index < len(options) {
			onSelect(index)
		}
	})
	return parts.Group
}

// MKSearchField builds a focusable search pill with a shortcut badge.
func MKSearchField(theme Theme, placeholder, shortcut string, value *string) ui.Element {
	box := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(6, 12), s.Radius(999), s.Background(color(theme.Surface)), s.BorderWidth(1), s.BorderColor(color(theme.Border)))
	box.Children(func() {
		text := ui.NewSignal(*value)
		ui.TextInputBase(text).Placeholder(placeholder).Label(placeholder).Style(s.Width(s.Fill)).
			OnChange(func() { *value = text.Peek() })
		ui.Badge(shortcut).Style(s.Padding(2, 6), s.Radius(6), s.Background(color(theme.Muted)), s.TextColor(color(theme.MutedForeground)))
	})
	return box
}

// MKNavRailItem builds a compact navigation rail row.
func MKNavRailItem(theme Theme, label string, selected bool, onClick func()) ui.Element {
	e := ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(theme.Radius))
	e.OnClick(onClick)
	e.Children(func() {
		row := ui.Row().Style(s.Gap(8), s.Align(s.Center))
		row.Children(func() {
			bar := ui.Box().Style(s.Width(3), s.Height(18), s.Radius(2))
			if selected {
				bar.Style(s.Background(color(theme.Primary)))
			}
			ui.Text("◈").Style(s.TextColor(color(theme.MutedForeground)))
			ui.Text(label).Style(s.TextColor(color(theme.Foreground)))
		})
	})
	return e
}

// MKButtonOptions controls the common disabled and busy button states.
type MKButtonOptions struct {
	Disabled bool
	Busy     bool
}

// MKButtonColorMotion applies the shared hover/press timing without moving the control.
func MKButtonColorMotion() s.Attr {
	c := ui.Current()
	return s.When(func() bool { return !c.Preferences().ReduceMotion }, ui.Animate(&mkButtonColorTransition))
}

var mkButtonColorTransition = ui.Transition{
	Colors: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut},
}

// MKPrimaryButton builds a prominent action button.
func MKPrimaryButton(theme MKTheme, label string, options MKButtonOptions) ui.Element {
	var e ui.Element
	if options.Busy {
		e = ui.PrimaryButton("").Label(label)
	} else {
		e = ui.PrimaryButton(label)
	}
	e = e.Style(s.Padding(10, 16), s.Radius(theme.Radius), s.Background(color(theme.Primary)),
		s.TextColor(color(theme.PrimaryText))).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if !options.Disabled && !options.Busy {
		hover, pressed := primaryFeedback(color(theme.Primary), color(theme.PrimaryText))
		e.Style(s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed)), MKButtonColorMotion())
	}
	if options.Busy {
		e.Children(func() {
			ui.Text(locales.CommonActionPending(label)).Style(s.SingleLine(true))
			ui.Spinner().Label(locales.CommonActionInProgress())
		})
		e.Description(locales.CommonActionInProgress())
	}
	return e
}

// MKDangerButtonStyle keeps a destructive primary action in its semantic
// color even when the toolkit applies the hover or pressed style.
func MKDangerButtonStyle(theme MKTheme) s.Attr {
	fill := color(theme.Danger)
	text := color(parseHexColor(logic.ContrastOn(hexString(theme.Danger))))
	hover, pressed := primaryFeedback(fill, text)
	return s.Of(s.Background(fill), s.TextColor(text), s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed)))
}

// MKSecondaryButton builds a neutral action button.
func MKSecondaryButton(theme MKTheme, label string, options MKButtonOptions) ui.Element {
	var e ui.Element
	if options.Busy {
		e = ui.Button("").Label(label)
	} else {
		e = ui.Button(label)
	}
	e = e.Style(s.Padding(10, 16), s.Radius(theme.Radius), s.Background(color(theme.Secondary)),
		s.TextColor(color(theme.SecondaryText)), s.BorderWidth(1), s.BorderColor(color(theme.Border))).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if !options.Disabled && !options.Busy {
		e.Style(MKButtonColorMotion())
	}
	if options.Busy {
		e.Children(func() {
			ui.Text(locales.CommonActionPending(label)).Style(s.SingleLine(true))
			ui.Spinner().Label(locales.CommonActionInProgress())
		})
		e.Description(locales.CommonActionInProgress())
	}
	return e
}

// MKIconButton builds a named icon-only button. Children supplies its visual.
func MKIconButton(theme MKTheme, accessibleName, tooltip string, options MKButtonOptions, children func()) ui.Element {
	e := ui.Button("").
		Label(accessibleName).
		Tooltip(tooltip).
		Style(s.Padding(theme.SpaceUnit*2), s.Radius(theme.Radius), s.Background(color(theme.Secondary)), s.TextColor(color(theme.SecondaryText)), s.BorderWidth(1), s.BorderColor(color(theme.Border))).
		Disabled(options.Disabled || options.Busy).
		Busy(options.Busy)
	if !options.Disabled && !options.Busy {
		e.Style(MKButtonColorMotion())
	}
	if options.Busy || children != nil {
		e.Children(func() {
			if options.Busy {
				ui.Spinner().Label(locales.CommonActionInProgress())
			} else {
				children()
			}
		})
	}
	return e
}

// MKPanel builds a themed content card.
func MKPanel(theme MKTheme, children func()) ui.Element {
	e := ui.Column().
		Style(s.Width(s.Fill), s.Gap(theme.SpaceUnit*3), s.Padding(theme.SpaceUnit*4), s.Radius(theme.Radius), s.Background(color(theme.Surface)), s.BorderWidth(1), s.BorderColor(color(theme.Border)))
	if children != nil {
		e.Children(children)
	}
	return e
}

// MKBadge builds a compact status label.
func MKBadge(theme MKTheme, label string) ui.Element {
	return ui.Badge(label).
		Style(s.Padding(theme.SpaceUnit, theme.SpaceUnit*2), s.Radius(theme.Radius), s.Background(color(theme.Muted)), s.TextColor(color(theme.Foreground)))
}

// MKFormField builds a labeled field with optional helper or error text.
func MKFormField(theme MKTheme, label, helper, problem string, control func()) ui.Element {
	if control == nil {
		control = func() {}
	}
	return ui.Field(label, control).
		Description(helper).
		Error(problem).
		Style(s.Gap(theme.SpaceUnit)).Element
}

// MKProgress builds a labeled determinate or indeterminate progress bar.
func MKProgress(theme MKTheme, label string, value float64) ui.Element {
	e := ui.ProgressBar(value).Label(label).Style(s.TextColor(color(theme.Primary)), s.Background(color(theme.Muted)))
	return e
}

// MKEmptyState builds a quiet placeholder for a screen with no content.
func MKEmptyState(theme MKTheme, title, message string) ui.Element {
	e := ui.Column().
		Style(s.Width(s.Fill), s.Gap(theme.SpaceUnit*2), s.Padding(theme.SpaceUnit*8), s.Align(s.Center), s.Justify(s.Center))
	e.Children(func() {
		ui.Text(title).Style(s.FontSize(theme.FontHeading), s.FontWeight(s.Bold), s.TextColor(color(theme.Foreground)))
		ui.Text(message).Style(s.FontSize(theme.FontBody), s.TextColor(color(theme.MutedForeground)))
	})
	return e
}

// MKSectionHeader builds a section title with optional supporting text.
func MKSectionHeader(theme MKTheme, title, subtitle string) ui.Element {
	e := ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SpaceUnit))
	e.Children(func() {
		ui.Text(title).Style(s.FontSize(theme.FontHeading), s.FontWeight(500), s.TextColor(color(theme.Foreground)))
		if subtitle != "" {
			ui.Text(subtitle).Style(s.FontSize(theme.FontBody), s.TextColor(color(theme.MutedForeground)))
		}
	})
	return e
}
