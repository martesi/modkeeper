package uiapp

import "github.com/martes/modkeeper/backend/models"

const (
	registrySearchScopeChangedErrorCode = "RegistrySearchScopeChanged"
	commandRefreshForgeSearch           = "RefreshForgeSearch"
)

// registrySearchScopeCommand is an optional extension to ForgeSearch. Clients
// that omit it keep the legacy, unscoped command behavior.
type registrySearchScopeCommand struct {
	LibraryID  string  `json:"libraryId"`
	SPTVersion string  `json:"sptVersion"`
	Endpoint   string  `json:"endpoint"`
	Token      string  `json:"token,omitempty"`
	BrowseSPT  *string `json:"browseSpt,omitempty"`
}

type registryRefreshSearchCommand struct {
	Query   string                     `json:"query"`
	PerPage uint32                     `json:"perPage"`
	Scope   registrySearchScopeCommand `json:"scope"`
}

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

func (s registrySearchScopeCommand) browseVersion() []string {
	if s.BrowseSPT == nil {
		return nil
	}
	return []string{*s.BrowseSPT}
}
