package screens

import (
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryItemCompatibilityUsesOnlyMatchingVersionEvidence(t *testing.T) {
	item := models.ForgeSearchItem{Kind: models.ForgeKindMod, ID: 17}
	page := func(constraint *string) *models.ForgeVersionsPage {
		current, last, filtered := uint32(1), uint32(1), false
		return &models.ForgeVersionsPage{
			Kind: models.ForgeKindMod, ItemID: 17,
			Versions:           []models.ForgeVersion{{SPTVersionConstraint: constraint}},
			Pagination:         models.ForgePageInfo{CurrentPage: &current, LastPage: &last},
			SPTVersionFiltered: &filtered,
		}
	}
	mixed := &models.ForgeVersionsPage{
		Kind: models.ForgeKindMod, ItemID: 17,
		Versions: []models.ForgeVersion{
			{SPTVersionConstraint: ptr("^4.0.0")},
			{SPTVersionConstraint: nil},
		},
	}
	partial := &models.ForgeVersionsPage{
		Kind: models.ForgeKindMod, ItemID: 17,
		Versions: []models.ForgeVersion{
			{SPTVersionConstraint: ptr("^3.0.0")},
			{SPTVersionConstraint: nil},
		},
	}
	paginated := page(ptr("^3.0.0"))
	paginatedCurrent, paginatedLast := uint32(1), uint32(3)
	paginated.Pagination = models.ForgePageInfo{CurrentPage: &paginatedCurrent, LastPage: &paginatedLast}
	missingPagination := page(ptr("^3.0.0"))
	missingPagination.Pagination = models.ForgePageInfo{}
	inconsistentPagination := page(ptr("^3.0.0"))
	inconsistentCurrent, inconsistentLast := uint32(2), uint32(1)
	inconsistentPagination.Pagination = models.ForgePageInfo{CurrentPage: &inconsistentCurrent, LastPage: &inconsistentLast}
	filtered := page(ptr("^3.0.0"))
	filteredValue := true
	filtered.SPTVersionFiltered = &filteredValue
	filteredCompatible := page(ptr("^4.0.0"))
	filteredCompatible.SPTVersionFiltered = &filteredValue
	for _, test := range []struct {
		name   string
		page   *models.ForgeVersionsPage
		item   models.ForgeSearchItem
		active string
		want   string
	}{
		{name: "compatible", page: page(ptr("^4.0.0")), item: item, active: "4.0.11", want: "SPT Compatible"},
		{name: "known compatible amid unknown versions", page: mixed, item: item, active: "4.0.11", want: "SPT Compatible"},
		{name: "incompatible", page: page(ptr("^3.0.0")), item: item, active: "4.0.11", want: "SPT Incompatible"},
		{name: "incompatible but paginated", page: paginated, item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "incompatible without pagination evidence", page: missingPagination, item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "inconsistent pagination", page: inconsistentPagination, item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "filtered service cannot prove incompatible", page: filtered, item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "filtered page can prove a returned compatible version", page: filteredCompatible, item: item, active: "4.0.11", want: "SPT Compatible"},
		{name: "unknown among incompatible versions", page: partial, item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "constraint absent", page: page(nil), item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "different item", page: page(ptr("^4.0.0")), item: models.ForgeSearchItem{Kind: item.Kind, ID: 18}, active: "4.0.11", want: "Compatibility unknown"},
		{name: "stale versions", page: func() *models.ForgeVersionsPage { p := page(ptr("^4.0.0")); p.Stale = true; return p }(), item: item, active: "4.0.11", want: "Compatibility unknown"},
		{name: "active version unknown", page: page(ptr("^4.0.0")), item: item, active: "", want: "Compatibility unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := registryItemCompatibility(test.item, test.page, test.active).label(); got != test.want {
				t.Fatalf("registryItemCompatibility() = %q, want %q", got, test.want)
			}
		})
	}
}
