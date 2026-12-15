package icons

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// Original ModKeeper artwork from public/mod_keeper.svg on main.
//
//go:embed mod_keeper.svg
var modKeeper []byte

var ModKeeper = ui.MustParseSVG(modKeeper)
