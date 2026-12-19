package screens

import (
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/logic"
)

func (s *LibraryState) prepareLocateMod(mods []models.ModSummary) {
	if s.LocateModID == "" {
		return
	}
	for _, mod := range mods {
		if mod.ID != s.LocateModID {
			continue
		}
		filters := logic.PrepareLocateLibraryMod(logic.LibraryMod{
			ID: mod.ID, Name: mod.Name, Type: string(mod.Type), Enabled: mod.IsEnabled,
		}, logic.LibraryFilters{
			Search: s.Search, Status: s.Status, Type: s.Type,
		})
		s.Search = filters.Search
		s.Status = filters.Status
		s.Type = filters.Type
		s.LocateModID = filters.RevealModID
		return
	}
	// A stale palette result must not leave a request pending or disturb the
	// user's filters and selection.
	s.LocateModID = ""
}
