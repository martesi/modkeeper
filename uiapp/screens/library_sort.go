package screens

import (
	"strings"
	"time"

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
	case "updated-desc":
		cmp := compareDates(a.UpdatedAt, b.UpdatedAt)
		if cmp == 0 {
			return naturalCmp(a.Name, b.Name) < 0
		}
		return cmp > 0
	case "installed-desc", "installed-asc":
		av, bv := "", ""
		if a.InstalledAt != nil {
			av = *a.InstalledAt
		}
		if b.InstalledAt != nil {
			bv = *b.InstalledAt
		}
		cmp := compareDates(av, bv)
		if cmp == 0 {
			return naturalCmp(a.Name, b.Name) < 0
		}
		if sortMode == "installed-desc" {
			return cmp > 0
		}
		return cmp < 0
	default:
		return naturalCmp(a.Name, b.Name) < 0
	}
}

func compareDates(a, b string) int {
	ta, ea := time.Parse(time.RFC3339Nano, a)
	tb, eb := time.Parse(time.RFC3339Nano, b)
	if ea != nil && eb == nil {
		return 1
	}
	if ea == nil && eb != nil {
		return -1
	}
	if ea != nil && eb != nil {
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	}
	if ta.Before(tb) {
		return -1
	}
	if ta.After(tb) {
		return 1
	}
	return 0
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
