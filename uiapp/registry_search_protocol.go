package uiapp

import "github.com/martes/modkeeper/backend/models"

const registrySearchScopeChangedErrorCode = "RegistrySearchScopeChanged"

// RegistryScopeRefresher revalidates page-one category metadata in the given scope.
type RegistryScopeRefresher interface {
	RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error)
}

func firstBrowseSPT(selection []string) *string {
	if len(selection) == 0 {
		return nil
	}
	return &selection[0]
}
