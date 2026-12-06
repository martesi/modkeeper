// Package icons contains Lucide SVG assets, matching lucide-react 1.66.0.
// Sources: https://github.com/lucide-icons/lucide/tree/main/icons
// Lucide and Feather license notices are in LICENSE beside the assets.
package icons

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

//go:embed book-open.svg
var bookOpen []byte

//go:embed compass.svg
var compass []byte

//go:embed list-todo.svg
var listTodo []byte

//go:embed search.svg
var search []byte

//go:embed panel-left-close.svg
var panelLeftClose []byte

//go:embed panel-left-open.svg
var panelLeftOpen []byte

//go:embed settings.svg
var settings []byte

//go:embed settings-2.svg
var settings2 []byte

//go:embed refresh-cw.svg
var refreshCW []byte

var (
	BookOpen       = ui.MustParseSVG(bookOpen)
	Compass        = ui.MustParseSVG(compass)
	ListTodo       = ui.MustParseSVG(listTodo)
	Search         = ui.MustParseSVG(search)
	PanelLeftClose = ui.MustParseSVG(panelLeftClose)
	PanelLeftOpen  = ui.MustParseSVG(panelLeftOpen)
	Settings       = ui.MustParseSVG(settings)
	Settings2      = ui.MustParseSVG(settings2)
	RefreshCW      = ui.MustParseSVG(refreshCW)
)
