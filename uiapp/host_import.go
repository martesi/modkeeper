package uiapp

import "github.com/martes/modkeeper/backend/models"

const (
	commandListHostImportDirectory = "listHostImportDirectory"
	commandInstallHostModPaths     = "installHostModPaths"
)

type HostImportDirectory struct {
	Root      string           `json:"root"`
	Path      string           `json:"path"`
	Available bool             `json:"available"`
	Entries   []DirectoryEntry `json:"entries"`
}

type HostImportBackend interface {
	ListHostImportDirectory(path string) (HostImportDirectory, error)
	InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error)
}
