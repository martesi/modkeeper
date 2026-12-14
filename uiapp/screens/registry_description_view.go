package screens

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderForgeDescription(raw string, attrs ...style.Attr) {
	renderForgeBlocks(parseForgeDescription(raw), attrs...)
}

func renderForgeBlocks(blocks []forgeDescriptionBlock, attrs ...style.Attr) {
	if len(blocks) == 0 {
		return
	}
	base := style.Of(style.FontSize(13), style.LineHeight(20.0/13), style.Of(attrs...))
	if len(blocks) == 1 && blocks[0].kind == forgeProse {
		forgeText(blocks[0].runs, base).Selectable()
		return
	}
	ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(12)).Selectable().Children(func() {
		for _, b := range blocks {
			switch b.kind {
			case forgeRule:
				ui.Divider().Style(style.Width(style.Fill))
			case forgeQuote:
				ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(8, 12), style.Background(style.Palette.Text.Alpha(.035)), style.BorderWidth(0, 0, 0, 2), style.BorderColor(style.Palette.Accent)).Children(func() {
					forgeText(b.runs, base).Style(style.FontSize(12), style.LineHeight(20.0/12), style.TextColor(style.Palette.TextMuted))
				})
			case forgeCode:
				scroll := ui.NewScrollState()
				ui.Column().Role(ui.RoleScroll).TrackScroll(scroll).Style(style.Width(style.Fill), style.MinWidth(0), style.Align(style.Start), style.Overflow(style.ScrollX), style.Background(style.RGB(24, 24, 27)), style.Radius(5)).KeepScrollbars(true).Children(func() {
					ui.Column().Style(style.Padding(8, 10), style.NoShrink(true), style.Align(style.Start)).Children(func() {
						text := forgeText(b.runs, style.Of(base, style.TextColor(style.RGB(244, 244, 245))),
							style.TextColor(style.RGB(147, 197, 253))).Style(style.NoWrap(true), style.TabSize(4), style.Font("monospace"), style.FontSize(12), style.LineHeight(20.0/12))
						for _, r := range b.runs {
							if r.link != nil {
								return
							}
						}
						forgeScrollKeys(scroll, text)
					})
				})
			case forgeTable:
				if len(b.runs) > 0 {
					forgeText(b.runs, base).Style(style.FontWeight(600))
				}
				renderForgeTable(b, style.Of(base, style.FontSize(12), style.LineHeight(16.0/12)))
			default:
				forgeText(b.runs, base)
			}
		}
	})
}

func (r forgeDescriptionRun) style() style.Attr {
	var a style.Attr
	if r.bold {
		a = style.FontWeight(600)
	}
	if r.heading {
		a = style.Of(a, style.FontSize(14))
	}
	if r.italic {
		a = style.Of(a, style.Italic(true))
	}
	if r.code {
		a = style.Of(a, style.Font("monospace"), style.FontSize(11), style.Background(style.Palette.Text.Alpha(.07)), style.Radius(3), style.Padding(1, 4))
	}
	if r.strike {
		a = style.Of(a, style.Strikethrough(true), style.TextColor(style.Palette.TextMuted))
	}
	return a
}

func forgeText(runs []forgeDescriptionRun, base style.Attr, linkStyle ...style.Attr) ui.Element {
	c := ui.Current()
	return ui.RichText(func() {
		for i := 0; i < len(runs); {
			run := runs[i]
			i++
			if run.link == nil {
				ui.Text(run.text).Style(run.style())
				continue
			}
			// MyGo gives spans in one inline element one accessible link.
			// Compare source identity rather than URLs: adjacent anchors can share a target.
			start := i - 1
			for i < len(runs) && runs[i].link == run.link {
				i++
			}
			if i-start == 1 {
				ui.Link(run.text, *run.link).Style(run.style()).Style(linkStyle...)
				continue
			}
			spans := make([]ui.Span, 0, i-start)
			for _, part := range runs[start:i] {
				spans = append(spans, ui.Span{Text: part.text, Style: part.style()})
			}
			url := *run.link
			// RichText exposes tooltips as the accessible description of a link.
			ui.Spans(spans).Role(ui.RoleLink).Tooltip(url).OnClick(func() { c.OpenURL(url) }).
				Style(style.TextColor(style.Palette.Accent), style.Cursor(style.CursorPointer),
					style.Hover(style.Underline(true)),
					style.When(func() bool { return c.Preferences().HighContrast }, style.Underline(true))).
				Style(linkStyle...)
		}
	}).Style(style.Width(style.Fill), style.MinWidth(0), base)
}

func forgePlainText(runs []forgeDescriptionRun) string {
	var text strings.Builder
	for _, run := range runs {
		text.WriteString(run.text)
	}
	return text.String()
}

func renderForgeTable(b forgeDescriptionBlock, base style.Attr) {
	c := ui.Current()
	// Measure once per cell, then share a bounded width down each column.
	// The table, not the inspector, scrolls when the columns do not fit.
	widths := make([]float32, len(b.rows[0]))
	for _, row := range b.rows {
		for i, cell := range row {
			spans := make([]ui.Span, 0, len(cell.runs))
			for _, r := range cell.runs {
				spans = append(spans, ui.Span{Text: r.text, Style: r.style()})
			}
			st := base
			if cell.header {
				st = style.Of(st, style.FontWeight(600))
			}
			w := c.ShapeRichText(spans, st, 0).Width
			widths[i] = max(widths[i], min(224, max(96, w+28)))
		}
	}

	scroll := ui.NewScrollState()
	var first ui.Element
	firstSet, hasLinks := false, false
	ui.Column().Role(ui.RoleScroll).TrackScroll(scroll).Style(style.Width(style.Fill), style.MinWidth(0), style.Overflow(style.ScrollX), style.Align(style.Start), style.Padding(0, 0, 5, 0)).KeepScrollbars(true).Children(func() {
		ui.Column().Role(ui.RoleTable).Label(forgePlainText(b.runs)).ColumnCount(len(widths)).RowCount(len(b.rows)).
			Style(style.NoShrink(true), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(5), style.Overflow(style.Clip)).Children(func() {
			for y, row := range b.rows {
				ui.Row().Role(ui.RoleRow).RowIndex(y + 1).Style(style.Align(style.Stretch)).Children(func() {
					for x, cell := range row {
						role := ui.RoleCell
						st := base
						if cell.header {
							st = style.Of(st, style.FontWeight(600))
							role = ui.RoleColumnHeader
							if cell.rowHeader {
								role = ui.RoleRowHeader
							}
						}
						box := ui.Column().Role(role).Label(forgePlainText(cell.runs)).ColumnIndex(x+1).RowIndex(y+1).
							Style(style.Width(widths[x]), style.NoShrink(true), style.Padding(8, 12), style.BorderColor(style.Palette.Border),
								style.BorderWidth(float32(min(1, y)), 0, 0, float32(min(1, x))))
						if cell.header {
							box.Style(style.Background(style.Palette.SurfaceHover))
						}
						box.Children(func() {
							text := forgeText(cell.runs, st)
							if !firstSet && len(cell.runs) > 0 {
								firstSet = true
								first = text
							}
							for _, r := range cell.runs {
								hasLinks = hasLinks || r.link != nil
							}
						})
					}
				})
			}
		})
	})
	if firstSet && !hasLinks {
		forgeScrollKeys(scroll, first)
	}
}

// A linked cell already receives Tab. Otherwise let the first text take
// arrow keys only on overflow. Making the containing box focusable would
// break MyGo's cross-paragraph selection scope.
func forgeScrollKeys(scroll *ui.ScrollState, first ui.Element) {
	ui.Watch(func() bool { return scroll.MaxX() > 0 }, func(over, was bool) {
		if over || was {
			first.TabStop(over)
		}
	})
}
