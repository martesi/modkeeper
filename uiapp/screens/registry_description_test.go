//go:build !js

package screens

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryDescriptionsRenderNatively(t *testing.T) {
	const description = `<p>Explore <strong>Night Patrol</strong> &amp; keep your kit.</p><ul><li>New routes</li><li>Night signals</li></ul><p>Read the <a href="https://example.com/guide">setup guide</a>.</p>`
	const notes = `<p><em>Release notes</em><br>Improved tracking.</p><a href="javascript:example">Unsafe link label</a><script>hidden script text</script><img src="https://example.com/tracking.png">`
	lib := "lib"
	workspace := &models.LibraryWorkspace{
		ActiveLibraryID: &lib, Settings: config.DefaultSettings(),
		Libraries: []models.LibraryEntry{models.SummaryEntry(models.LibrarySummary{ID: lib, Name: "Demo Library", SPTVersion: stringPointer("4.0.11")})},
	}
	state := registryState(&registryBackend{workspace: workspace})
	state.ShellLayout = true
	state.Detail = &models.ForgeDetail{Kind: models.ForgeKindMod, ID: 51, Name: "Night Patrol", Description: stringPointer(description)}
	state.Versions = &models.ForgeVersionsPage{
		Kind: models.ForgeKindMod, ItemID: 51,
		Versions: []models.ForgeVersion{{Kind: models.ForgeKindMod, ItemID: 51, ID: 51, Version: "1.0.0", Description: stringPointer(notes)}},
	}
	state.Results = emptyResponse("4.0.11")
	state.Results.Mods.Items = []models.ForgeSearchItem{searchItem(models.ForgeKindMod, 51, "Night Patrol")}
	bindRegistryTestResultsScope(state)
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1000, 760)
	if err := tester.Click("Choose version"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	visible := strings.Join(tester.Texts(), "")
	for _, want := range []string{"Explore Night Patrol & keep your kit.", "• New routes\n• Night signals", "Release notes\nImproved tracking.", "Unsafe link label"} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing rendered text %q in %q", want, visible)
		}
	}
	for _, unwanted := range []string{"<p>", "<li>", "hidden script text", "tracking.png"} {
		if strings.Contains(visible, unwanted) {
			t.Errorf("unwanted HTML content %q appeared", unwanted)
		}
	}
	if _, ok := tester.AccessByRole(ui.RoleLink, "Unsafe link label"); ok {
		t.Error("unsafe URL became a link")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	const address = "https://example.com/guide"
	link, ok := tester.AccessByRole(ui.RoleLink, "setup guide")
	if !ok || link.Value != address || link.Offscreen {
		t.Fatalf("safe link missing or wrong: %+v", link)
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("rendering description opened %q", urls)
	}
	tester.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	if urls := tester.OpenedURLs(); len(urls) != 1 || urls[0] != address {
		t.Errorf("link activation opened %q, want %q", urls, address)
	}
	const plain = "Explore Night Patrol & keep your kit.\n\n• New routes\n• Night signals\n\nRead the setup guide."
	body, ok := tester.Find(plain)
	if !ok {
		t.Fatal("missing assembled description text")
	}
	tester.ClickAt(ui.Point{X: body.X + 5, Y: body.Y + 5})
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Key(ui.Cmd, ui.KeyC)
	if got := tester.Clipboard(); got != plain {
		t.Errorf("copy description = %q, want %q", got, plain)
	}
}

func TestParseForgeDescriptionListParagraphs(t *testing.T) {
	const raw = `<ol><li><p>First</p><ul><li><p>Detail</p></li></ul></li><li>Second</li></ol>`
	var text strings.Builder
	blocks := parseForgeDescription(raw)
	if len(blocks) != 1 {
		t.Fatalf("list split across %d blocks", len(blocks))
	}
	for _, run := range blocks[0].runs {
		text.WriteString(run.text)
	}
	if got, want := text.String(), "1. First\n  • Detail\n2. Second"; got != want {
		t.Fatalf("formatted list = %q, want %q", got, want)
	}
}

func TestParseForgeBlocks(t *testing.T) {
	html := `<blockquote>First <em>notice</em>.</blockquote><pre><code>  one &lt; two
	three  four<br>    &#38; five</code></pre><hr><del>Removed</del> <strike>old</strike> <s>gone</s><script>secret</script><video><source src="https://example.com/video"></video>`
	blocks := parseForgeDescription(html)
	if len(blocks) != 4 || blocks[0].kind != forgeQuote || blocks[1].kind != forgeCode || blocks[2].kind != forgeRule || blocks[3].kind != forgeProse {
		t.Fatalf("block order: %+v", blocks)
	}
	if got := forgePlainText(blocks[1].runs); got != "  one < two\n\tthree  four\n    & five" {
		t.Fatalf("code changed: %q", got)
	}
	if got := forgePlainText(blocks[3].runs); got != "Removed old gone" {
		t.Fatalf("unexpected prose: %q", got)
	}
	for _, run := range blocks[3].runs {
		if run.text != " " && !run.strike {
			t.Fatalf("lost strikethrough: %+v", run)
		}
	}
	const literal = "if a < b {\n\n    print(\"<strong>literal</strong>\")\n}\n"
	blocks = parseForgeDescription("Intro\n```go\n" + literal + "```\nAfter")
	if len(blocks) != 3 || blocks[1].kind != forgeCode || forgePlainText(blocks[1].runs) != literal {
		t.Fatalf("literal code changed: %+v", blocks)
	}
	for _, raw := range []string{"```config\n   missing end", "Inline ```code```", "four\n````\n literal\n````"} {
		got := parseForgeDescription(raw)
		if len(got) != 1 || got[0].kind != forgeProse || forgePlainText(got[0].runs) != raw {
			t.Fatalf("unmatched fence changed: %q -> %+v", raw, got)
		}
	}
}

func TestForgeTableDoesNotExpandUntrustedSpans(t *testing.T) {
	for name, rows := range map[string]string{
		"colspan":    `<tr><th colspan="9999999999999">A</th><td>B</td></tr>`,
		"rowspan":    `<tr><td rowspan="0">A</td><td>B</td></tr>`,
		"ragged":     `<tr><td>A</td><td>B</td></tr><tr><td>extra</td></tr>`,
		"nested":     `<tr><td>A</td><td><table><tr><td>B</td></tr></table></td></tr>`,
		"template":   `<template><tr><td>hidden</td></tr></template><tr><td colspan="2">A</td><td>B</td></tr>`,
		"wide":       "<tr><td>A</td>" + strings.Repeat("<td>other</td>", 11) + "<td>B</td></tr>",
		"tall":       strings.Repeat("<tr><td>A</td><td>B</td></tr>", 129),
		"many cells": strings.Repeat("<tr><td>A</td><td>B</td>"+strings.Repeat("<td>Z</td>", 6)+"</tr>", 65),
	} {
		t.Run(name, func(t *testing.T) {
			blocks := parseForgeDescription("<table>" + rows + "</table><p>After</p>")
			if len(blocks) != 1 || blocks[0].kind != forgeProse {
				t.Fatal("unsupported table was laid out as a grid")
			}
			got := forgePlainText(blocks[0].runs)
			if !strings.Contains(got, "A") || !strings.Contains(got, "B") || strings.Contains(got, "AB") || strings.Contains(got, "hidden") || !strings.HasSuffix(got, "After") {
				t.Fatalf("fallback: %q", got)
			}
		})
	}
}

func TestForgeTableKeyboardOverflow(t *testing.T) {
	const url = "https://example.com/guide"
	for _, linked := range []bool{false, true} {
		cell := "Guide"
		if linked {
			cell = `<a href="` + url + `">Guide</a>`
		}
		html := `<table><caption>Paths</caption><tr><th></th><th>` + cell + `</th><th>Mode</th><th>Target</th></tr><tr><td>Row</td><td>New</td><td>Full</td><td>North</td></tr></table>`
		tt := ui.NewTester(func() {
			ui.Column().Style(style.Width(style.Fill)).Children(func() {
				ui.Button("Start")
				renderForgeDescription(html)
				ui.Button("End")
			})
		}, 225, 350)
		tt.Frame()
		if n, ok := tt.AccessByRole(ui.RoleTable, "Paths"); !ok || n.RowCount != 2 || n.ColumnCount != 4 {
			t.Fatalf("caption, row or column count lost: %+v", n)
		}
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyTab)
		role := ui.RoleText
		if linked {
			role = ui.RoleLink
		}
		if n, ok := tt.AccessByRole(role, "Guide"); !ok || !n.Focused {
			t.Fatalf("linked=%v: first usable stop missing: %+v", linked, n)
		}
		if n, _ := tt.AccessByRole(ui.RoleCell, "North"); !n.Offscreen {
			t.Fatalf("last cell isn't initially clipped: %+v", n)
		}
		for range 6 {
			tt.Key(0, ui.KeyRight)
		}
		if n, ok := tt.AccessByRole(ui.RoleCell, "North"); !ok || n.Offscreen || n.Bounds.W < 90 {
			t.Fatalf("linked=%v: trailing non-link cell not revealed: %+v", linked, n)
		}
		for range 6 {
			tt.Key(0, ui.KeyLeft)
		}
		if linked {
			tt.Key(0, ui.KeyEnter)
			if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != url {
				t.Fatalf("keyboard link activation: %q", urls)
			}
		}
		tt.Key(0, ui.KeyTab)
		if !tt.Focused("End") {
			t.Fatalf("linked=%v: extra table tab stop", linked)
		}
		if !linked {
			tt.Resize(720, 350)
			tt.Frame()
			tt.Key(ui.Shift, ui.KeyTab)
			if !tt.Focused("Start") {
				t.Fatal("fitting table retained an unnecessary keyboard stop")
			}
		}
	}
}

func TestForgeCodeAndLongCellStayInsidePanel(t *testing.T) {
	const line = "    route = north;    destination = Old Observatory;   count = 3"
	const value = "This deliberately long configuration note should wrap without clipping the next row."
	raw := "<pre>" + line + "\n\tend</pre><table><tr><th>Detail</th><th>Type</th></tr><tr><td>" + value + "</td><td>New</td></tr><tr><td>Below</td><td>Old</td></tr></table>"
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			ui.Button("Start")
			renderForgeDescription(raw)
			ui.Button("End")
		})
	}, 252, 500)
	tt.Frame()
	code := line + "\n\tend"
	before, ok := tt.Find(code)
	if !ok || before.H > 50 {
		t.Fatalf("code wrapped instead of preserving two lines: %+v", before)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyRight)
	after, _ := tt.Find(code)
	if after.X >= before.X {
		t.Fatalf("code did not scroll: %+v -> %+v", before, after)
	}
	long, _ := tt.AccessByRole(ui.RoleCell, value)
	next, _ := tt.AccessByRole(ui.RoleCell, "Below")
	if long.Bounds.H <= next.Bounds.H || long.Bounds.Y+long.Bounds.H > next.Bounds.Y+1 || long.Bounds.X+long.Bounds.W > 252 {
		t.Fatalf("long cell overflow: %+v / %+v", long, next)
	}
	tt.ClickAt(next.Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); !strings.HasPrefix(got, code) || !strings.Contains(got, value) {
		t.Fatalf("cross-block selection: %q", got)
	}
}

func TestForgeStyledLinkRemainsSelectableInline(t *testing.T) {
	const text = "Plain before read the bold guide to continue."
	const url = "https://example.com/setup"
	tester := ui.NewTester(func() {
		renderForgeDescription(`<p>Plain before <a href="` + url + `">read the <strong>bold guide</strong> to continue</a>.</p>`)
	}, 480, 300)
	paragraph, ok := tester.Find(text)
	link, linked := tester.AccessByRole(ui.RoleLink, "read the bold guide to continue")
	if !ok || !linked {
		t.Fatalf("missing paragraph or grouped link: paragraph=%+v link=%+v", paragraph, link)
	}
	y := link.Bounds.Center().Y
	tester.Drag(ui.Point{X: paragraph.X + 1, Y: y}, ui.Point{X: link.Bounds.X + link.Bounds.W - 1, Y: y})
	tester.Key(ui.Cmd, ui.KeyC)
	if copied := tester.Clipboard(); !strings.HasPrefix(copied, "Plain before") || !strings.Contains(copied, "bold guide") {
		t.Fatalf("drag across the grouped link did not copy inline text: %q", copied)
	}
	if urls := tester.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("selection unexpectedly activated the link: %q", urls)
	}
}
