//go:build !js

package uiapp

import (
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

type desktopBackend struct {
	app *backend.App
	bus *EventBus
}

// NewDesktopBackend connects the shared UI contract to the Wails-bound app.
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
	return b.app.GetLibraryWorkspace()
}
func (b *desktopBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	var cursor uint64
	if b.bus != nil {
		cursor = b.bus.Cursor()
	}
	return b.app.GetCheckpointAtCursor(cursor)
}
func (b *desktopBackend) GetCheckpointAtCursor(cursor uint64) (*models.LibraryCheckpoint, error) {
	return b.app.GetCheckpointAtCursor(cursor)
}
func (b *desktopBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.app.CreateLibrary(input)
}
func (b *desktopBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.app.ActivateLibrary(input)
}
func (b *desktopBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	return b.app.RenameLibrary(input)
}
func (b *desktopBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	return b.app.DeleteLibrary(input)
}
func (b *desktopBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	return b.app.BulkUpdateMods(input)
}
func (b *desktopBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	return b.app.SyncMods(input)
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
	return b.app.SaveSettings(settings)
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
