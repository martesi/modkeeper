//go:build js

package uiapp

import "github.com/martes/modkeeper/backend/models"

func (b *WebBackend) ListHostImportDirectory(path string) (HostImportDirectory, error) {
	var result HostImportDirectory
	err := b.command(commandListHostImportDirectory, path, &result)
	return result, err
}

func (b *WebBackend) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(commandInstallHostModPaths, input, &result)
	return &result, err
}
