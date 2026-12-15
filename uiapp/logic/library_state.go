package logic

import "strings"

// LibraryMod is the mod information used to recover a Locate request.
type LibraryMod struct {
	ID      string
	Name    string
	Type    string
	Enabled bool
}

// LibraryFilters contains the filters that can hide a Locate target.
type LibraryFilters struct {
	Search      string
	Status      string
	Type        string
	RevealModID string
}

// PrepareLocateLibraryMod clears only the filters that hide the requested mod.
func PrepareLocateLibraryMod(mod LibraryMod, filters LibraryFilters) LibraryFilters {
	search := strings.TrimSpace(strings.ToLower(filters.Search))
	if search != "" && !strings.Contains(strings.ToLower(mod.Name), search) {
		filters.Search = ""
	}
	if filters.Status != "" && filters.Status != "all" && mod.Enabled != (filters.Status == "enabled") {
		filters.Status = "all"
	}
	if filters.Type != "" && filters.Type != "all" && mod.Type != filters.Type {
		filters.Type = "all"
	}
	filters.RevealModID = mod.ID
	return filters
}
