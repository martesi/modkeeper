//go:build js

package uiapp

import (
	"context"

	"github.com/martes/modkeeper/backend/models"
)

func (b *WebBackend) ListHostImportDirectory(ctx context.Context, path string) (HostImportDirectory, error) {
	var result HostImportDirectory
	err := b.commandContext(ctx, commandListHostImportDirectory, path, &result)
	return result, err
}

func (b *WebBackend) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(commandInstallHostModPaths, input, &result)
	return &result, err
}
