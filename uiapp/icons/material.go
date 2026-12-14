package icons

import (
	_ "embed"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Material Symbols Outlined (24 px) from https://github.com/google/material-design-icons/tree/10ecc14790612ca8fd164e3f4ffe9c16fc50d5b7/symbols/web.
// Apache-2.0; see material/LICENSE.

//go:embed material/help.svg
var help []byte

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

//go:embed material/folder_open.svg
var folder_open []byte

//go:embed material/sync.svg
var sync []byte

//go:embed material/add.svg
var add []byte

//go:embed material/create_new_folder.svg
var create_new_folder []byte

//go:embed material/open_in_full.svg
var open_in_full []byte

//go:embed material/close_fullscreen.svg
var close_fullscreen []byte

//go:embed material/expand_less.svg
var expand_less []byte

//go:embed material/expand_more.svg
var expand_more []byte

//go:embed material/check_circle.svg
var check_circle []byte

//go:embed material/cancel.svg
var cancel []byte

//go:embed material/delete.svg
var delete []byte

//go:embed material/more_vert.svg
var moreVert []byte

var (
	MaterialHelp            = ui.MustParseSVG(help)
	MaterialSort            = ui.MustParseSVG(sort)
	MaterialFilterList      = ui.MustParseSVG(filter_list)
	MaterialArrowUp         = ui.MustParseSVG(arrow_upward)
	MaterialArrowDown       = ui.MustParseSVG(arrow_downward)
	MaterialCheck           = ui.MustParseSVG(check)
	MaterialSell            = ui.MustParseSVG(sell)
	MaterialList            = ui.MustParseSVG(view_list)
	MaterialGrid            = ui.MustParseSVG(grid_view)
	MaterialPrevious        = ui.MustParseSVG(chevron_left)
	MaterialNext            = ui.MustParseSVG(chevron_right)
	MaterialExtension       = ui.MustParseSVG(extension)
	MaterialDownload        = ui.MustParseSVG(download)
	MaterialFolderOpen      = ui.MustParseSVG(folder_open)
	MaterialSync            = ui.MustParseSVG(sync)
	MaterialAdd             = ui.MustParseSVG(add)
	MaterialCreateFolder    = ui.MustParseSVG(create_new_folder)
	MaterialOpenInFull      = ui.MustParseSVG(open_in_full)
	MaterialCloseFullscreen = ui.MustParseSVG(close_fullscreen)
	MaterialExpandLess      = ui.MustParseSVG(expand_less)
	MaterialExpandMore      = ui.MustParseSVG(expand_more)
	MaterialCheckCircle     = ui.MustParseSVG(check_circle)
	MaterialCancel          = ui.MustParseSVG(cancel)
	MaterialDelete          = ui.MustParseSVG(delete)
)

var MaterialMore = ui.MustParseSVG(moreVert)

var MaterialDeleteMenuIcon = newDeleteMenuIcon()

func newDeleteMenuIcon() *mygo.MenuIcon {
	icon, err := mygo.NewMenuIconSVG(MaterialDelete, true)
	if err != nil {
		panic(err)
	}
	return icon
}
