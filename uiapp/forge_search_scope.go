package uiapp

import (
	"strings"

	"github.com/martes/modkeeper/backend/models"
)

type forgeSearchScope struct {
	serverEpoch, libraryID, sptVersion, endpoint string
}

func forgeSearchScopeForWorkspace(workspace *models.LibraryWorkspace) forgeSearchScope {
	if workspace == nil {
		return forgeSearchScope{}
	}
	libraryID, sptVersion := activeForgeSearchScope(workspace)
	return forgeSearchScope{
		serverEpoch: workspace.ServerEpoch,
		libraryID:   libraryID,
		sptVersion:  strings.TrimSpace(sptVersion),
		endpoint:    strings.TrimSpace(workspace.Settings.ForgeEndpoint),
	}
}

func activeForgeSearchScope(workspace *models.LibraryWorkspace) (libraryID, sptVersion string) {
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return "", ""
	}
	libraryID = *workspace.ActiveLibraryID
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == libraryID && library.Summary.SPTVersion != nil {
			return libraryID, strings.TrimSpace(*library.Summary.SPTVersion)
		}
	}
	return libraryID, ""
}

func forgeSearchScopeMatches(workspace *models.LibraryWorkspace, libraryID, sptVersion, endpoint string) bool {
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return false
	}
	actualLibraryID, actualSPTVersion := activeForgeSearchScope(workspace)
	return actualLibraryID == libraryID && actualSPTVersion == strings.TrimSpace(sptVersion) &&
		strings.TrimSpace(workspace.Settings.ForgeEndpoint) == strings.TrimSpace(endpoint)
}
