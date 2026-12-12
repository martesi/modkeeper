//go:build js

package uiapp

import (
	"errors"

	"github.com/martes/modkeeper/backend/models"
)

func (b *WebBackend) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	var result models.ForgeSearchResponse
	err := b.command(commandRefreshForgeSearch, registryRefreshSearchCommand{
		Query: query, PerPage: perPage,
		Scope: registrySearchScopeCommand{LibraryID: libraryID, SPTVersion: sptVersion, Endpoint: endpoint, Token: token, BrowseSPT: firstBrowseSPT(browseSPT)},
	}, &result)
	if err != nil {
		return nil, true, err
	}
	if result.ScopeToken == "" {
		return nil, false, errors.New("server did not return a refreshed Registry scope token")
	}
	return &result, true, nil
}

func (b *WebBackend) ForgeSPTVersions() ([]string, error) {
	var versions []string
	err := b.command(commandForgeSPTVersions, nil, &versions)
	return versions, err
}
