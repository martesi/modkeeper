package backend

import (
	"context"
	"encoding/json"

	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

// forgeResponse decodes a Forge service body into the response model that
// decodes the Forge response wire shape. Invalid input returns a coded
// ParseError instead of panicking.
func forgeResponse[T any](body json.RawMessage) (*T, error) {
	var value T
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, models.Fail(models.ParseError, "Malformed Forge response: "+err.Error())
	}
	return &value, nil
}

// ForgeSearch returns the single response object shaped like
// Wails packs multiple Go return values into an array, so the stale flag stays
// inside each response.
func (a *App) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	return ForgeSearchContext(context.Background(), a, query, modPage, addonPage, perPage)
}

// ForgeSearchContext preserves the App wire shape for cancellable HTTP reads.
func ForgeSearchContext(ctx context.Context, a *App, query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	if a.Forge == nil {
		return nil, a.initFailure()
	}
	body, err := a.Forge.SearchContext(ctx, query, int(modPage), int(addonPage), int(perPage))
	if err != nil {
		return nil, err
	}
	return forgeResponse[models.ForgeSearchResponse](body)
}

func (a *App) ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error) {
	return ForgeModDetailContext(context.Background(), a, kind, id)
}

// ForgeModDetailContext preserves the App wire shape for cancellable HTTP reads.
func ForgeModDetailContext(ctx context.Context, a *App, kind string, id uint32) (*models.ForgeDetail, error) {
	if a.Forge == nil {
		return nil, a.initFailure()
	}
	body, err := a.Forge.DetailContext(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	return forgeResponse[models.ForgeDetail](body)
}

func (a *App) ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	return ForgeVersionsContext(context.Background(), a, kind, id, page)
}

func (a *App) ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error) {
	return ForgeVersionsContext(context.Background(), a, "addon", id, page)
}

// ForgeVersionsContext preserves the App wire shape for cancellable HTTP reads.
func ForgeVersionsContext(ctx context.Context, a *App, kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	if a.Forge == nil {
		return nil, a.initFailure()
	}
	body, err := a.Forge.VersionsContext(ctx, kind, id, int(page))
	if err != nil {
		return nil, err
	}
	return forgeResponse[models.ForgeVersionsPage](body)
}

func (a *App) ForgeDownloadVersion(input forge.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	if a.Forge == nil {
		return nil, a.initFailure()
	}
	body, err := a.Forge.DownloadVersion(input)
	if err != nil {
		return nil, err
	}
	return forgeResponse[models.OperationAccepted](body)
}
func (a *App) ForgeMatchInstalledMod(input forge.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	if a.Forge == nil {
		return nil, a.initFailure()
	}
	return a.Forge.MatchInstalledMod(input)
}
