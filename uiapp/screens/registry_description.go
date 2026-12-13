package screens

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type forgeDescriptionFormat struct {
	link               string
	bold, italic, code bool
}

type forgeDescriptionRun struct {
	forgeDescriptionFormat
	text string
}

func renderForgeDescription(raw string, attrs ...style.Attr) {
	runs := parseForgeDescription(raw)
	if len(runs) == 0 {
		return
	}
	ui.RichText(func() {
		for _, run := range runs {
			var text ui.Element
			if run.link == "" {
				text = ui.Text(run.text)
			} else {
				text = ui.Link(run.text, run.link)
			}
			if run.bold {
				text.Style(style.FontWeight(600))
			}
			if run.italic {
				text.Style(style.Italic(true))
			}
			if run.code {
				text.Style(style.Font("monospace"))
			}
		}
	}).Style(style.Width(style.Fill), style.MinWidth(0)).Style(attrs...).Selectable()
}

func parseForgeDescription(raw string) []forgeDescriptionRun {
	if !strings.Contains(raw, "<") {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		return []forgeDescriptionRun{{text: html.UnescapeString(raw)}}
	}

	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return nil
	}
	var runs []forgeDescriptionRun
	var breaks int
	var space bool
	var bullet string
	appendText := func(text string, format forgeDescriptionFormat) {
		if text == "" {
			return
		}
		if len(runs) > 0 {
			if breaks > 0 {
				runs = append(runs, forgeDescriptionRun{text: strings.Repeat("\n", breaks)})
			} else if space {
				runs = append(runs, forgeDescriptionRun{text: " "})
			}
		}
		breaks, space = 0, false
		if bullet != "" {
			runs = append(runs, forgeDescriptionRun{text: bullet})
			bullet = ""
		}
		runs = append(runs, forgeDescriptionRun{forgeDescriptionFormat: format, text: text})
	}
	var walk func(*html.Node, forgeDescriptionFormat, int)
	walk = func(n *html.Node, format forgeDescriptionFormat, depth int) {
		switch n.Type {
		case html.TextNode:
			space = space || strings.TrimLeft(n.Data, " \t\r\n\f") != n.Data
			appendText(strings.Join(strings.FieldsFunc(n.Data, func(r rune) bool {
				return strings.ContainsRune(" \t\r\n\f", r)
			}), " "), format)
			space = strings.TrimRight(n.Data, " \t\r\n\f") != n.Data
			return
		case html.ElementNode:
			if n.Namespace != "" {
				return
			}
		default:
			return
		}

		paragraphGap := max(1, 2-depth)
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Iframe, atom.Object, atom.Embed, atom.Template, atom.Noscript, atom.Plaintext, atom.Xmp, atom.Textarea:
			return
		case atom.Br:
			breaks = min(2, breaks+1)
			return
		case atom.Ul, atom.Ol:
			breaks = max(breaks, paragraphGap)
			number := 1
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.DataAtom == atom.Li {
					marker := "• "
					if n.DataAtom == atom.Ol {
						marker = strconv.Itoa(number) + ". "
						number++
					}
					bullet = strings.Repeat("  ", depth) + marker
					for item := child.FirstChild; item != nil; item = item.NextSibling {
						walk(item, format, depth+1)
					}
					bullet = ""
					breaks = max(breaks, 1)
				}
			}
			breaks = max(breaks, paragraphGap)
			return
		case atom.P, atom.Div, atom.Blockquote:
			breaks = max(breaks, paragraphGap)
			defer func() { breaks = max(breaks, paragraphGap) }()
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
			breaks = max(breaks, paragraphGap)
			defer func() { breaks = max(breaks, paragraphGap) }()
			format.bold = true
		case atom.Strong, atom.B:
			format.bold = true
		case atom.Em, atom.I:
			format.italic = true
		case atom.Code:
			format.code = true
		case atom.A:
			for _, attr := range n.Attr {
				if attr.Namespace == "" && attr.Key == "href" && safeRegistryPage(attr.Val) {
					format.link = attr.Val
					break
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, format, depth)
		}
	}
	for _, n := range nodes {
		walk(n, forgeDescriptionFormat{}, 0)
	}
	return runs
}
