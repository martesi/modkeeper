//go:build !js

package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

type desktopBackend struct {
	app                *backend.App
	bus                *EventBus
	registryScopeMu    sync.RWMutex
	registryScopeToken registrySearchScopeTokenAuthority
}

// NewDesktopBackend connects the shared UI contract to the in-process app.
func NewDesktopBackend(app *backend.App, bus *EventBus) Backend {
	if bus != nil {
		app.Sink = desktopEventSink{bus: bus}
	}
	return &desktopBackend{app: app, bus: bus}
}

type desktopEventSink struct{ bus *EventBus }

func (s desktopEventSink) Progress(event models.TaskProgressEvent) error {
	return s.bus.PublishProgress(event)
}

func (s desktopEventSink) Workspace(event models.WorkspaceEvent) error {
	return s.bus.PublishWorkspace(event)
}

func (b *desktopBackend) ApplyWindowEffect(isDark *bool) error {
	return b.app.ApplyWindowEffect(isDark)
}
func (b *desktopBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	return b.app.ForgeSearch(query, modPage, addonPage, perPage)
}

// ForgeSearchForScope admits a Registry request only when the UI's planned
// scope still matches one coherent authoritative workspace snapshot. It then
// runs both category requests against that endpoint. The browse version only filters mods.
// The bool is true when this implementation enforced the scope, including
// requests rejected because the scope had changed.
func (b *desktopBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return b.forgeSearchForScope(context.Background(), query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, false, firstBrowseSPT(browseSPT))
}

func (b *desktopBackend) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	return b.forgeSearchForScope(context.Background(), query, 1, 1, perPage, libraryID, sptVersion, endpoint, token, true, firstBrowseSPT(browseSPT))
}

func (b *desktopBackend) forgeSearchForScope(ctx context.Context, query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, refreshFirstPage bool, browseSPT *string) (*models.ForgeSearchResponse, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, true, err
	}
	if b.app.Forge == nil {
		return nil, true, errors.New("Forge service is not available")
	}
	if b.app.Library == nil {
		if b.app.InitErr != nil {
			return nil, true, b.app.InitErr
		}
		return nil, true, errors.New("library service is not available")
	}
	if b.app.Forge.ActiveVersion == nil {
		return nil, true, errors.New("Forge active-version resolver is not available")
	}
	query = strings.TrimSpace(query)
	requestedScope := forgeSearchScope{
		libraryID: libraryID, sptVersion: strings.TrimSpace(sptVersion), endpoint: strings.TrimSpace(endpoint),
	}
	b.registryScopeMu.RLock()
	key, generation, err := b.registryScopeToken.snapshot()
	if err != nil {
		b.registryScopeMu.RUnlock()
		return nil, true, fmt.Errorf("initialize Registry scope token: %w", err)
	}
	workspace := b.app.Library.Workspace()
	actualScope := forgeSearchScopeForWorkspace(workspace)
	browseVersion := actualScope.sptVersion
	if browseSPT != nil {
		browseVersion = strings.TrimSpace(*browseSPT)
	}
	authoritativeVersion, err := b.app.Forge.ActiveVersion()
	if err != nil {
		b.registryScopeMu.RUnlock()
		return nil, true, err
	}
	if actualScope.libraryID != requestedScope.libraryID || actualScope.sptVersion != requestedScope.sptVersion || actualScope.endpoint != requestedScope.endpoint || actualScope.sptVersion != strings.TrimSpace(authoritativeVersion) {
		scopeErr := b.registryScopeChangedErrorLocked(workspace)
		b.registryScopeMu.RUnlock()
		return nil, true, scopeErr
	}
	if b.registryScopeToken.currentGeneration() != generation {
		scopeErr := b.registryScopeChangedErrorLocked(workspace)
		b.registryScopeMu.RUnlock()
		return nil, true, scopeErr
	}
	claims, tokenValid := decodeRegistrySearchScopeToken(key, token)
	if !tokenValid {
		scopeErr := b.registryScopeChangedErrorLocked(workspace)
		b.registryScopeMu.RUnlock()
		return nil, true, scopeErr
	}
	tokenQueryMismatch := claims.Query != query || claims.PerPage != perPage || claims.BrowseVersion != browseVersion
	if !claims.matchesScope(actualScope, generation) ||
		refreshFirstPage && (claims.AdmissionOnly || tokenQueryMismatch) {
		scopeErr := b.registryScopeChangedErrorLocked(workspace)
		b.registryScopeMu.RUnlock()
		return nil, true, scopeErr
	}
	tokenStale := !claims.AdmissionOnly && (tokenQueryMismatch || !claims.acceptsPages(modPage, addonPage))
	if claims.AdmissionOnly && !claims.acceptsPages(modPage, addonPage) {
		tokenStale = true
	}
	b.registryScopeMu.RUnlock()
	if tokenStale {
		modPage, addonPage = 1, 1
	}

	activeVersion := actualScope.sptVersion
	endpointSnapshot := actualScope.endpoint
	scoped := forge.NewService(b.app.Forge.Client, func() (string, error) { return activeVersion, nil })
	scoped.BaseURL = b.app.Forge.BaseURL
	scoped.Endpoint = func() string { return endpointSnapshot }
	body, err := scoped.SearchAtVersionContext(ctx, query, int(modPage), int(addonPage), int(perPage), browseVersion, refreshFirstPage)
	if err != nil {
		return nil, true, err
	}
	var response models.ForgeSearchResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, true, models.Fail(models.ParseError, "Malformed Forge response: "+err.Error())
	}
	b.registryScopeMu.RLock()
	currentWorkspace := b.app.Library.Workspace()
	currentScope := forgeSearchScopeForWorkspace(currentWorkspace)
	currentVersion, versionErr := b.app.Forge.ActiveVersion()
	currentGeneration := b.registryScopeToken.currentGeneration()
	if currentGeneration != generation || currentScope != actualScope || versionErr == nil && strings.TrimSpace(currentVersion) != activeVersion {
		if err := b.registryScopeTokenForWorkspaceLocked(currentWorkspace); err != nil {
			b.registryScopeMu.RUnlock()
			return nil, true, fmt.Errorf("refresh Registry scope admission token: %w", err)
		}
	}
	b.registryScopeMu.RUnlock()
	if versionErr != nil {
		return nil, true, versionErr
	}
	if currentGeneration != generation || currentScope != actualScope || strings.TrimSpace(currentVersion) != activeVersion {
		return nil, true, models.Fail(registrySearchScopeChangedErrorCode, currentWorkspace)
	}
	response.ScopeTokenStale = tokenStale
	tokenClaims := registrySearchScopeTokenClaimsFor(actualScope, query, perPage, generation, &response)
	tokenClaims.BrowseVersion = browseVersion
	response.ScopeToken, err = encodeRegistrySearchScopeToken(key, tokenClaims)
	if err != nil {
		return nil, true, fmt.Errorf("encode Registry scope token: %w", err)
	}
	return &response, true, nil
}

func (b *desktopBackend) registryWorkspaceSnapshot() *models.LibraryWorkspace {
	if b.app == nil || b.app.Library == nil {
		return nil
	}
	return b.app.Library.Workspace()
}

// registryScopeTokenForWorkspaceLocked attaches a short-lived admission proof
// to an authoritative workspace snapshot. Callers hold registryScopeMu so the
// proof and the snapshot describe the same scope generation.
func (b *desktopBackend) registryScopeTokenForWorkspaceLocked(workspace *models.LibraryWorkspace) error {
	if workspace == nil {
		return errors.New("Registry workspace is unavailable")
	}
	key, generation, err := b.registryScopeToken.snapshot()
	if err != nil {
		return err
	}
	claims := registrySearchScopeAdmissionClaimsFor(forgeSearchScopeForWorkspace(workspace), generation)
	workspace.RegistryScopeToken, err = encodeRegistrySearchScopeToken(key, claims)
	return err
}

func (b *desktopBackend) registryScopeChangedErrorLocked(workspace *models.LibraryWorkspace) error {
	if err := b.registryScopeTokenForWorkspaceLocked(workspace); err != nil {
		return fmt.Errorf("refresh Registry scope admission token: %w", err)
	}
	return models.Fail(registrySearchScopeChangedErrorCode, workspace)
}

func (b *desktopBackend) registryScopeCheckpointLocked() (*models.LibraryWorkspace, error) {
	checkpoint, err := b.app.GetCheckpointAtCursor(0)
	if err != nil {
		return nil, err
	}
	if checkpoint == nil {
		return nil, errors.New("backend returned no Registry scope checkpoint")
	}
	workspace := checkpoint.VersionedWorkspace
	if err := b.registryScopeTokenForWorkspaceLocked(&workspace); err != nil {
		return nil, err
	}
	return &workspace, nil
}

func (b *desktopBackend) publishRegistryScopeChanged(workspace *models.LibraryWorkspace) {
	if b.bus == nil || workspace == nil {
		return
	}
	if err := b.bus.PublishWorkspace(models.WorkspaceEvent{
		Type: models.WorkspaceEventRegistryScopeChanged, Workspace: *workspace,
	}); err != nil {
		log.Printf("modkeeper: publish Registry scope update: %v", err)
	}
}

func (b *desktopBackend) mutateRegistryScope(call func() (*models.LibraryWorkspace, error)) (*models.LibraryWorkspace, error) {
	var workspace, changedWorkspace *models.LibraryWorkspace
	var callErr, tokenErr error
	// Workspace readers can wait on a running Sync. Preserve the transition's
	// nonblocking busy response rather than queue behind a reader or the Sync.
	if !b.registryScopeMu.TryLock() {
		return nil, models.Fail(models.LibraryBusy)
	}
	var beforeWorkspace *models.LibraryWorkspace
	if b.app != nil && b.app.Library != nil {
		beforeWorkspace = b.app.Library.TryWorkspace()
	}
	workspace, callErr = call()
	var coded *models.Error
	if errors.As(callErr, &coded) && coded.Code == models.LibraryBusy {
		b.registryScopeMu.Unlock()
		return workspace, callErr
	}
	afterWorkspace := workspace
	if afterWorkspace == nil {
		afterWorkspace = b.registryWorkspaceSnapshot()
	}
	// If the transition raced the end of Sync, conservatively retire tokens
	// because there is no coherent before-snapshot for comparison.
	changed := afterWorkspace != nil && (beforeWorkspace == nil || forgeSearchScopeForWorkspace(afterWorkspace) != forgeSearchScopeForWorkspace(beforeWorkspace))
	if changed {
		b.registryScopeToken.invalidate()
	}
	if workspace != nil {
		tokenErr = b.registryScopeTokenForWorkspaceLocked(workspace)
	}
	if changed {
		var checkpointErr error
		changedWorkspace, checkpointErr = b.registryScopeCheckpointLocked()
		if tokenErr == nil {
			tokenErr = checkpointErr
		}
		if changedWorkspace == nil && afterWorkspace != nil {
			changedWorkspace = afterWorkspace
			if err := b.registryScopeTokenForWorkspaceLocked(changedWorkspace); err != nil && tokenErr == nil {
				tokenErr = err
			}
		}
	}
	b.registryScopeMu.Unlock()
	if changedWorkspace != nil {
		b.publishRegistryScopeChanged(changedWorkspace)
	}
	if callErr == nil && tokenErr != nil {
		callErr = fmt.Errorf("update Registry scope admission: %w", tokenErr)
	}
	return workspace, callErr
}

func (b *desktopBackend) ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error) {
	return b.app.ForgeModDetail(kind, id)
}
func (b *desktopBackend) ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	return b.app.ForgeModVersions(kind, id, page)
}
func (b *desktopBackend) ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error) {
	return b.app.ForgeAddonVersions(id, page)
}
func (b *desktopBackend) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	return b.app.ForgeDownloadVersion(forge.ForgeDownloadVersionInput(input))
}
func (b *desktopBackend) ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	return b.app.ForgeMatchInstalledMod(forge.ForgeMatchInstalledModInput(input))
}
func (b *desktopBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	b.registryScopeMu.RLock()
	defer b.registryScopeMu.RUnlock()
	workspace, err := b.app.GetLibraryWorkspace()
	if err == nil {
		err = b.registryScopeTokenForWorkspaceLocked(workspace)
	}
	return workspace, err
}
func (b *desktopBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	var cursor uint64
	if b.bus != nil {
		cursor = b.bus.Cursor()
	}
	return b.GetCheckpointAtCursor(cursor)
}
func (b *desktopBackend) GetCheckpointAtCursor(cursor uint64) (*models.LibraryCheckpoint, error) {
	b.registryScopeMu.RLock()
	defer b.registryScopeMu.RUnlock()
	checkpoint, err := b.app.GetCheckpointAtCursor(cursor)
	if err != nil || checkpoint == nil {
		return checkpoint, err
	}
	if err := b.registryScopeTokenForWorkspaceLocked(&checkpoint.VersionedWorkspace); err != nil {
		return nil, fmt.Errorf("issue Registry scope admission token: %w", err)
	}
	return checkpoint, nil
}
func (b *desktopBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateRegistryScope(func() (*models.LibraryWorkspace, error) { return b.app.CreateLibrary(input) })
}
func (b *desktopBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateRegistryScope(func() (*models.LibraryWorkspace, error) { return b.app.ActivateLibrary(input) })
}
func (b *desktopBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	return b.app.RenameLibrary(input)
}
func (b *desktopBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateRegistryScope(func() (*models.LibraryWorkspace, error) { return b.app.DeleteLibrary(input) })
}
func (b *desktopBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	return b.app.BulkUpdateMods(input)
}
func (b *desktopBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	return b.app.SyncMods(input)
}
func (b *desktopBackend) PurgeDeployment(libraryID string) (*models.LibraryWorkspace, error) {
	return b.app.PurgeDeployment(libraryID)
}

func (b *desktopBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	return b.app.SetDeploymentPolicy(input)
}
func (b *desktopBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	return b.app.InstallModArchives(input)
}
func (b *desktopBackend) CancelTask(taskID, libraryID string) error {
	return b.app.CancelTask(taskID, libraryID)
}
func (b *desktopBackend) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return b.app.RebuildLibraryCache(input)
}
func (b *desktopBackend) GetSettings() (config.AppSettings, error) { return b.app.GetSettings() }
func (b *desktopBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	var changedWorkspace *models.LibraryWorkspace
	var callErr, tokenErr error
	b.registryScopeMu.Lock()
	before := forgeSearchScopeForWorkspace(b.registryWorkspaceSnapshot())
	saved, err := b.app.SaveSettings(settings)
	callErr = err
	if forgeSearchScopeForWorkspace(b.registryWorkspaceSnapshot()) != before {
		b.registryScopeToken.invalidate()
		changedWorkspace, tokenErr = b.registryScopeCheckpointLocked()
	}
	b.registryScopeMu.Unlock()
	if changedWorkspace != nil {
		b.publishRegistryScopeChanged(changedWorkspace)
	}
	if callErr == nil && tokenErr != nil {
		callErr = fmt.Errorf("update Registry scope admission: %w", tokenErr)
	}
	return saved, callErr
}
func (b *desktopBackend) SaveAppearance(patch config.AppearancePatch) (config.AppSettings, error) {
	return b.app.SaveAppearance(patch)
}
func (b *desktopBackend) ListDirectory(path string) ([]DirectoryEntry, error) {
	entries, err := b.app.ListDirectory(path)
	if err != nil {
		return nil, err
	}
	result := make([]DirectoryEntry, len(entries))
	for i, entry := range entries {
		result[i] = DirectoryEntry{Name: entry.Name, IsDir: entry.IsDir}
	}
	return result, nil
}
func (b *desktopBackend) HomeDirectory() (string, error) { return b.app.HomeDirectory() }
func (b *desktopBackend) Log(message string) error       { return b.app.Log(message) }
func (b *desktopBackend) OpenPath(path string) error     { return b.app.OpenPath(path) }

var _ Backend = (*desktopBackend)(nil)
