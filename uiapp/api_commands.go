package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

func isLongRunningCommand(name string) bool {
	switch name {
	case CommandForgeDownloadVersion, CommandSyncMods, CommandInstallModArchives, CommandRebuildLibraryCache, commandInstallHostModPaths:
		return true
	default:
		return false
	}
}

func dispatchCommand(ctx context.Context, b Backend, name string, input json.RawMessage) (json.RawMessage, error) {
	decode := func(target any) error {
		if len(input) == 0 || string(input) == "null" {
			return nil
		}
		return json.Unmarshal(input, target)
	}
	marshal := func(value any, err error) (json.RawMessage, error) {
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(value)
		return data, err
	}
	switch name {
	case CommandApplyWindowEffect:
		var arg struct {
			IsDark *bool `json:"isDark"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(nil, b.ApplyWindowEffect(arg.IsDark))
	case CommandForgeSearch:
		var arg struct {
			Query     string                      `json:"query"`
			ModPage   uint32                      `json:"modPage"`
			AddonPage uint32                      `json:"addonPage"`
			PerPage   uint32                      `json:"perPage"`
			Scope     *registrySearchScopeCommand `json:"scope,omitempty"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		if arg.Scope != nil {
			scoped, ok := b.(interface {
				ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
			})
			if !ok {
				return nil, errors.New("Registry scope binding is not available")
			}
			response, bound, err := scoped.ForgeSearchForScope(
				arg.Query, arg.ModPage, arg.AddonPage, arg.PerPage,
				arg.Scope.LibraryID, arg.Scope.SPTVersion, arg.Scope.Endpoint, arg.Scope.Token, arg.Scope.browseVersion()...,
			)
			if err != nil {
				return marshal(response, err)
			}
			if !bound {
				return nil, errors.New("Registry scope binding was not enforced")
			}
			return marshal(response, nil)
		}
		return marshal(b.ForgeSearch(arg.Query, arg.ModPage, arg.AddonPage, arg.PerPage))
	case commandRefreshForgeSearch:
		var arg registryRefreshSearchCommand
		if err := decode(&arg); err != nil {
			return nil, err
		}
		scoped, ok := b.(RegistryScopeRefresher)
		if !ok {
			return nil, errors.New("Registry scope refresh is not available")
		}
		scope := arg.Scope
		response, bound, err := scoped.RefreshForgeSearchForScope(arg.Query, arg.PerPage, scope.LibraryID, scope.SPTVersion, scope.Endpoint, scope.Token, scope.browseVersion()...)
		if err == nil && !bound {
			return nil, errors.New("Registry scope binding was not enforced")
		}
		return marshal(response, err)
	case commandForgeSPTVersions:
		provider, ok := b.(RegistrySPTVersionsProvider)
		if !ok {
			return nil, errors.New("Forge SPT version catalogue is not available")
		}
		return marshal(provider.ForgeSPTVersions())
	case CommandForgeModDetail:
		var arg struct {
			Kind string `json:"kind"`
			ID   uint32 `json:"id"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ForgeModDetail(arg.Kind, arg.ID))
	case CommandForgeModVersions:
		var arg struct {
			Kind string `json:"kind"`
			ID   uint32 `json:"id"`
			Page uint32 `json:"page"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ForgeModVersions(arg.Kind, arg.ID, arg.Page))
	case CommandForgeAddonVersions:
		var arg struct {
			ID   uint32 `json:"id"`
			Page uint32 `json:"page"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ForgeAddonVersions(arg.ID, arg.Page))
	case CommandForgeDownloadVersion:
		var arg models.ForgeDownloadVersionInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ForgeDownloadVersion(arg))
	case CommandForgeMatchInstalledMod:
		var arg models.ForgeMatchInstalledModInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ForgeMatchInstalledMod(arg))
	case CommandGetLibraryWorkspace:
		return marshal(b.GetLibraryWorkspace())
	case CommandGetCheckpoint:
		return marshal(b.GetCheckpoint())
	case CommandCreateLibrary:
		var arg models.CreateLibraryInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.CreateLibrary(arg))
	case CommandActivateLibrary:
		var arg models.ActivateLibraryInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ActivateLibrary(arg))
	case CommandRenameLibrary:
		var arg models.RenameLibraryInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.RenameLibrary(arg))
	case CommandDeleteLibrary:
		var arg models.DeleteLibraryInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.DeleteLibrary(arg))
	case CommandBulkUpdateMods:
		var arg models.BulkUpdateModsInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.BulkUpdateMods(arg))
	case CommandSyncMods:
		var arg models.SyncModsInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.SyncMods(arg))
	case CommandSetDeploymentPolicy:
		var arg models.SetDeploymentPolicyInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.SetDeploymentPolicy(arg))
	case commandListHostImportDirectory:
		var path string
		if err := decode(&path); err != nil {
			return nil, err
		}
		importer, ok := b.(HostImportBackend)
		if !ok {
			return marshal(HostImportDirectory{}, nil)
		}
		return marshal(importer.ListHostImportDirectory(ctx, path))
	case commandInstallHostModPaths:
		var input models.InstallModArchivesInput
		if err := decode(&input); err != nil {
			return nil, err
		}
		importer, ok := b.(HostImportBackend)
		if !ok {
			return nil, models.Fail(models.ParseError, "host import is not configured")
		}
		input.ExecutionID = ""
		return marshal(importer.InstallHostModPaths(input))
	case CommandInstallModArchives:
		var arg models.InstallModArchivesInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.InstallModArchives(arg))
	case CommandCancelTask:
		var arg struct {
			TaskID    string `json:"taskId"`
			LibraryID string `json:"libraryId"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(nil, b.CancelTask(arg.TaskID, arg.LibraryID))
	case CommandRebuildLibraryCache:
		var arg models.RebuildLibraryCacheInput
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.RebuildLibraryCache(arg))
	case CommandGetSettings:
		return marshal(b.GetSettings())
	case CommandSaveSettings:
		var arg config.AppSettings
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.SaveSettings(arg))
	case CommandSaveAppearance:
		var patch config.AppearancePatch
		if err := decode(&patch); err != nil {
			return nil, err
		}
		return marshal(b.SaveAppearance(patch))
	case CommandListDirectory:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var arg struct {
			Path string `json:"path"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(b.ListDirectory(arg.Path))
	case CommandHomeDirectory:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return marshal(b.HomeDirectory())
	case CommandLog:
		var arg struct {
			Message string `json:"message"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(nil, b.Log(arg.Message))
	case CommandOpenPath:
		var arg struct {
			Path string `json:"path"`
		}
		if err := decode(&arg); err != nil {
			return nil, err
		}
		return marshal(nil, b.OpenPath(arg.Path))
	default:
		return nil, fmt.Errorf("unknown command %q", name)
	}
}
