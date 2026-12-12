package screens

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func libraryEmptyTitleStyle(theme uiapp.Theme) (float32, ui.Color) {
	return theme.FontBody, ui.Color{R: uint8(theme.MutedForeground >> 24), G: uint8(theme.MutedForeground >> 16), B: uint8(theme.MutedForeground >> 8), A: uint8(theme.MutedForeground)}
}

func lessMod(a, b models.ModSummary, sortMode string) bool {
	switch sortMode {
	case "name-desc":
		return naturalCmp(a.Name, b.Name) > 0
	case "status-asc", "status-desc":
		if a.IsEnabled != b.IsEnabled {
			return a.IsEnabled == (sortMode == "status-asc")
		}
		return naturalCmp(a.Name, b.Name) < 0
	default:
		return naturalCmp(a.Name, b.Name) < 0
	}
}

func naturalCmp(a, b string) int {
	aa, bb := strings.ToLower(a), strings.ToLower(b)
	i, j := 0, 0
	for i < len(aa) && j < len(bb) {
		if aa[i] >= '0' && aa[i] <= '9' && bb[j] >= '0' && bb[j] <= '9' {
			x, y := i, j
			for x < len(aa) && aa[x] >= '0' && aa[x] <= '9' {
				x++
			}
			for y < len(bb) && bb[y] >= '0' && bb[y] <= '9' {
				y++
			}
			an, bn := strings.TrimLeft(aa[i:x], "0"), strings.TrimLeft(bb[j:y], "0")
			if len(an) != len(bn) {
				if len(an) < len(bn) {
					return -1
				}
				return 1
			}
			if an < bn {
				return -1
			}
			if an > bn {
				return 1
			}
			i, j = x, y
			continue
		}
		if aa[i] < bb[j] {
			return -1
		}
		if aa[i] > bb[j] {
			return 1
		}
		i++
		j++
	}
	if i < len(aa) {
		return 1
	}
	if j < len(bb) {
		return -1
	}
	return 0
}
