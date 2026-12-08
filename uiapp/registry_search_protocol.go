package uiapp

const registrySearchScopeChangedErrorCode = "RegistrySearchScopeChanged"

// registrySearchScopeCommand is an optional extension to ForgeSearch. Clients
// that omit it keep the legacy, unscoped command behavior.
type registrySearchScopeCommand struct {
	LibraryID  string `json:"libraryId"`
	SPTVersion string `json:"sptVersion"`
	Endpoint   string `json:"endpoint"`
	Token      string `json:"token,omitempty"`
}
