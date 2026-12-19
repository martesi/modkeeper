package screens

import (
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type forgeDescriptionFormat struct {
	link                                *string // One accepted URL value per source anchor.
	bold, italic, code, strike, heading bool
}

type forgeDescriptionRun struct {
	forgeDescriptionFormat
	text string
}

type forgeBlockKind uint8

const (
	forgeProse forgeBlockKind = iota
	forgeCode
	forgeQuote
	forgeRule
	forgeTable
)

type forgeDescriptionBlock struct {
	kind forgeBlockKind
	runs []forgeDescriptionRun
	rows [][]forgeTableCell
}

type forgeTableCell struct {
	runs              []forgeDescriptionRun
	header, rowHeader bool
}

func parseForgeDescription(raw string) []forgeDescriptionBlock {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	if strings.Contains(raw, "```") {
		if blocks := forgeFences(raw); len(blocks) > 0 {
			return blocks
		}
	}
	if !strings.Contains(raw, "<") {
		return []forgeDescriptionBlock{{runs: []forgeDescriptionRun{{text: html.UnescapeString(raw)}}}}
	}
	nodes, err := html.ParseFragment(strings.NewReader(raw), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return nil
	}
	var p forgeDescriptionParser
	for _, n := range nodes {
		p.walk(n, forgeDescriptionFormat{}, 0)
	}
	p.flush()
	return p.blocks
}

// Forge usually sends HTML. In a plain description, also recognize paired
// triple-backtick lines without interpreting the rest as Markdown.
func forgeFences(raw string) []forgeDescriptionBlock {
	var blocks []forgeDescriptionBlock
	add := func(kind forgeBlockKind, text string) {
		if text != "" {
			blocks = append(blocks, forgeDescriptionBlock{kind: kind, runs: []forgeDescriptionRun{{text: text}}})
		}
	}
	const fence = "```"
	start, open, body := 0, -1, 0
	for at := 0; at < len(raw); {
		line, _, _ := strings.Cut(raw[at:], "\n")
		end := min(len(raw), at+len(line)+1)
		if open < 0 && strings.HasPrefix(line, fence) && !strings.Contains(line[3:], "`") {
			open, body = at, end
		} else if open >= 0 && strings.TrimSpace(line) == fence {
			if strings.Contains(raw[start:open], "<") {
				return nil
			}
			add(forgeProse, html.UnescapeString(strings.TrimSuffix(raw[start:open], "\n")))
			add(forgeCode, raw[body:at])
			start, open = end, -1
		}
		at = end
	}
	if len(blocks) == 0 || strings.Contains(raw[start:], "<") {
		return nil
	}
	add(forgeProse, html.UnescapeString(raw[start:]))
	return blocks
}

type forgeDescriptionParser struct {
	blocks      []forgeDescriptionBlock
	runs        []forgeDescriptionRun
	breaks      int
	space       bool
	bullet      string
	inline, pre bool
	cells       int
}

func (p *forgeDescriptionParser) flush() {
	if len(p.runs) > 0 {
		p.blocks = append(p.blocks, forgeDescriptionBlock{runs: p.runs})
	}
	p.runs = nil
	p.space, p.breaks = false, 0
}

func (p *forgeDescriptionParser) appendText(text string, format forgeDescriptionFormat) {
	if text == "" {
		return
	}
	if len(p.runs) > 0 {
		separator := forgeDescriptionRun{}
		if p.runs[len(p.runs)-1].link == format.link {
			separator.link = format.link
		}
		if p.breaks > 0 {
			separator.text = strings.Repeat("\n", p.breaks)
			p.runs = append(p.runs, separator)
		} else if p.space {
			separator.text = " "
			p.runs = append(p.runs, separator)
		}
	}
	p.breaks, p.space = 0, false
	if p.bullet != "" {
		p.runs = append(p.runs, forgeDescriptionRun{text: p.bullet})
		p.bullet = ""
	}
	p.runs = append(p.runs, forgeDescriptionRun{forgeDescriptionFormat: format, text: text})
}

func forgeInline(n *html.Node, format forgeDescriptionFormat, pre bool) []forgeDescriptionRun {
	p := forgeDescriptionParser{inline: true, pre: pre}
	for child := range n.ChildNodes() {
		p.walk(child, format, 0)
	}
	return p.runs
}

func (p *forgeDescriptionParser) walk(n *html.Node, format forgeDescriptionFormat, depth int) {
	switch n.Type {
	case html.TextNode:
		if p.pre {
			p.appendText(n.Data, format)
			return
		}
		p.space = p.space || strings.TrimLeft(n.Data, " \t\r\n\f") != n.Data
		p.appendText(strings.Join(strings.FieldsFunc(n.Data, func(r rune) bool {
			return strings.ContainsRune(" \t\r\n\f", r)
		}), " "), format)
		p.space = strings.TrimRight(n.Data, " \t\r\n\f") != n.Data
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
		if p.pre {
			p.appendText("\n", format)
			return
		}
		p.breaks = min(2, p.breaks+1)
		return
	case atom.Ul, atom.Ol:
		p.breaks = max(p.breaks, paragraphGap)
		number := 1
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.DataAtom == atom.Li {
				marker := "• "
				if n.DataAtom == atom.Ol {
					marker = strconv.Itoa(number) + ". "
					number++
				}
				p.bullet = strings.Repeat("  ", depth) + marker
				for item := child.FirstChild; item != nil; item = item.NextSibling {
					p.walk(item, format, depth+1)
				}
				p.bullet = ""
				p.breaks = max(p.breaks, 1)
			}
		}
		p.breaks = max(p.breaks, paragraphGap)
		return
	case atom.Table:
		if !p.inline && p.table(n, format) {
			return
		}
		// Unsupported or oversized tables stay readable in document
		// order. Do not guess the grid or expand untrusted spans.
		inline := p.inline
		p.inline = true
		p.breaks = max(p.breaks, paragraphGap)
		defer func() { p.inline = inline; p.breaks = paragraphGap }()
	case atom.Tr, atom.Caption:
		p.breaks = max(1, p.breaks)
		defer func() { p.breaks = max(1, p.breaks) }()
	case atom.Th, atom.Td:
		if len(p.runs) > 0 && p.breaks == 0 {
			p.space = false
			p.appendText(" | ", forgeDescriptionFormat{})
		}
		format.bold = format.bold || n.DataAtom == atom.Th
	case atom.Hr:
		if !p.inline {
			p.flush()
			p.blocks = append(p.blocks, forgeDescriptionBlock{kind: forgeRule})
		} else {
			p.breaks = 1
		}
		return
	case atom.Pre, atom.Blockquote:
		if !p.inline {
			p.flush()
			kind := forgeQuote
			if n.DataAtom == atom.Pre {
				kind = forgeCode
			}
			if runs := forgeInline(n, format, kind == forgeCode); len(runs) > 0 {
				p.blocks = append(p.blocks, forgeDescriptionBlock{kind: kind, runs: runs})
			}
			return
		}
		fallthrough
	case atom.P, atom.Div:
		p.breaks = max(p.breaks, paragraphGap)
		defer func() { p.breaks = max(p.breaks, paragraphGap) }()
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		p.breaks = max(p.breaks, paragraphGap)
		defer func() { p.breaks = max(p.breaks, paragraphGap) }()
		format.bold, format.heading = true, true
	case atom.Strong, atom.B:
		format.bold = true
	case atom.Em, atom.I:
		format.italic = true
	case atom.Del, atom.S, atom.Strike:
		format.strike = true
	case atom.Code:
		format.code = !p.pre
	case atom.A:
		for _, attr := range n.Attr {
			if attr.Namespace == "" && attr.Key == "href" && safeRegistryPage(attr.Val) {
				href := attr.Val
				format.link = &href
				break
			}
		}
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		p.walk(child, format, depth)
	}
}

// Bound native layout work per description, not merely per row. No
// colspan/rowspan is ever used as an allocation or loop count.
func (p *forgeDescriptionParser) table(n *html.Node, format forgeDescriptionFormat) bool {
	const maxRows, maxColumns, maxCells = 128, 12, 512
	var rows [][]forgeTableCell
	var caption []forgeDescriptionRun
	count := p.cells
	for node := range n.Descendants() {
		if node.Type != html.ElementNode || node.Namespace != "" {
			continue
		}
		switch node.DataAtom {
		case atom.Table:
			return false
		case atom.Caption:
			if node.Parent != n || caption != nil {
				return false
			}
			caption = forgeInline(node, format, false)
		case atom.Tr:
			// Never take rows from templates or nested/foreign content.
			if node.Parent != n && (node.Parent.Parent != n || (node.Parent.DataAtom != atom.Thead && node.Parent.DataAtom != atom.Tbody && node.Parent.DataAtom != atom.Tfoot)) {
				return false
			}
			if len(rows) >= maxRows {
				return false
			}
			var row []forgeTableCell
			dataRow := false
			for c := range node.ChildNodes() {
				if c.DataAtom == atom.Td {
					dataRow = true
					break
				}
			}
			for child := range node.ChildNodes() {
				if child.Type != html.ElementNode || child.Namespace != "" || (child.DataAtom != atom.Th && child.DataAtom != atom.Td) {
					continue
				}
				if len(row) >= maxColumns || count >= maxCells {
					return false
				}
				header := child.DataAtom == atom.Th
				rowHeader := header && dataRow && len(row) == 0
				for _, a := range child.Attr {
					switch a.Key {
					case "colspan", "rowspan":
						if strings.TrimSpace(a.Val) != "1" {
							return false
						}
					case "scope":
						rowHeader = header && strings.EqualFold(a.Val, "row")
					}
				}
				row = append(row, forgeTableCell{runs: forgeInline(child, format, false), header: header, rowHeader: rowHeader})
				count++
			}
			if len(row) == 0 || len(rows) > 0 && len(row) != len(rows[0]) {
				return false
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return false
	}
	p.cells = count
	p.flush()
	p.blocks = append(p.blocks, forgeDescriptionBlock{kind: forgeTable, rows: rows, runs: caption})
	return true
}
