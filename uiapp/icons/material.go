package icons

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// Material Symbols Outlined (24 px) from https://github.com/google/material-design-icons/tree/10ecc14790612ca8fd164e3f4ffe9c16fc50d5b7/symbols/web.
// Apache-2.0; see material/LICENSE.

//go:embed material/sort.svg
var sort []byte

//go:embed material/sell.svg
var sell []byte

//go:embed material/view_list.svg
var view_list []byte

//go:embed material/grid_view.svg
var grid_view []byte

//go:embed material/chevron_left.svg
var chevron_left []byte

//go:embed material/chevron_right.svg
var chevron_right []byte

//go:embed material/extension.svg
var extension []byte

//go:embed material/download.svg
var download []byte

//go:embed material/filter_list.svg
var filter_list []byte

//go:embed material/arrow_upward.svg
var arrow_upward []byte

//go:embed material/arrow_downward.svg
var arrow_downward []byte

//go:embed material/check.svg
var check []byte

var (
	MaterialSort       = ui.MustParseSVG(sort)
	MaterialFilterList = ui.MustParseSVG(filter_list)
	MaterialArrowUp    = ui.MustParseSVG(arrow_upward)
	MaterialArrowDown  = ui.MustParseSVG(arrow_downward)
	MaterialCheck      = ui.MustParseSVG(check)
	MaterialSell       = ui.MustParseSVG(sell)
	MaterialList       = ui.MustParseSVG(view_list)
	MaterialGrid       = ui.MustParseSVG(grid_view)
	MaterialPrevious   = ui.MustParseSVG(chevron_left)
	MaterialNext       = ui.MustParseSVG(chevron_right)
	MaterialExtension  = ui.MustParseSVG(extension)
	MaterialDownload   = ui.MustParseSVG(download)
)
