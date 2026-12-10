//go:build !js

package uiapp

import (
	"context"

	"github.com/martes/modkeeper/backend/models"
)

func (b *desktopBackend) ListHostImportDirectory(ctx context.Context, path string) (HostImportDirectory, error) {
	if err := ctx.Err(); err != nil {
		return HostImportDirectory{}, err
	}
	root, current, entries, err := b.app.ListHostImportDirectory(path)
	result := HostImportDirectory{Available: err == nil, Root: root, Path: current}
	for _, entry := range entries {
		result.Entries = append(result.Entries, DirectoryEntry{Name: entry.Name, IsDir: entry.IsDir})
	}
	return result, err
}

func (b *desktopBackend) InstallHostModPaths(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	return b.app.InstallHostModPaths(input)
}
