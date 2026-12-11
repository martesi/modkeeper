//go:build !js

package uiapp

import (
	"context"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
)

// Only synchronous Forge reads inherit the request lifetime. All other
// commands use the original backend, including accepted background tasks.
type desktopRequestBackend struct {
	*desktopBackend
	ctx context.Context
}

func (b *desktopBackend) forHTTPRequest(ctx context.Context) Backend {
	return desktopRequestBackend{desktopBackend: b, ctx: ctx}
}

func (b desktopRequestBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	return backend.ForgeSearchContext(b.ctx, b.app, query, modPage, addonPage, perPage)
}

func (b desktopRequestBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return b.forgeSearchForScope(b.ctx, query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, false, firstBrowseSPT(browseSPT))
}

func (b desktopRequestBackend) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return b.forgeSearchForScope(b.ctx, query, 1, 1, perPage, libraryID, sptVersion, endpoint, token, true, firstBrowseSPT(browseSPT))
}

func (b desktopRequestBackend) ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error) {
	return backend.ForgeModDetailContext(b.ctx, b.app, kind, id)
}

func (b desktopRequestBackend) ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	return backend.ForgeVersionsContext(b.ctx, b.app, kind, id, page)
}

func (b desktopRequestBackend) ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error) {
	return backend.ForgeVersionsContext(b.ctx, b.app, "addon", id, page)
}
