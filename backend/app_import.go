package backend

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/stager"
)

func hostImportHome() (root, home string, err error) {
	directory, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(directory) {
		return "", "", models.Fail(models.IOError, "host home folder is unavailable")
	}
	root = filepath.VolumeName(directory) + string(filepath.Separator)
	home, err = filepath.Rel(root, directory)
	return root, filepath.ToSlash(home), err
}

func (a *App) ListHostImportDirectory(path string) (string, string, []DirectoryEntry, error) {
	volume, home, err := hostImportHome()
	if err != nil {
		return "", "", nil, err
	}
	if path == "" {
		path = home
	}
	if !fs.ValidPath(path) || strings.Contains(path, "\\") {
		return "", "", nil, models.Fail(models.ParseError, "invalid import directory")
	}
	root, err := os.OpenRoot(volume)
	if err != nil {
		return "", "", nil, models.Fail(models.IOError, "host import root is unavailable")
	}
	defer root.Close()
	items, err := fs.ReadDir(root.FS(), path)
	if err != nil {
		return "", "", nil, models.Fail(models.IOError, "cannot read import directory")
	}
	entries := make([]DirectoryEntry, 0, len(items))
	for _, item := range items {
		if strings.Contains(item.Name(), "\\") {
			continue
		}
		if item.IsDir() || (item.Type().IsRegular() && stager.SupportedArchive(item.Name())) {
			entries = append(entries, DirectoryEntry{Name: item.Name(), IsDir: item.IsDir()})
		}
	}
	return filepath.ToSlash(volume), path, entries, nil
}

func (a *App) InstallHostModPaths(in models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	if a.Library == nil {
		return nil, a.initFailure()
	}
	for _, path := range in.ArchivePaths {
		if path == "." || !fs.ValidPath(path) || strings.Contains(path, "\\") {
			return nil, models.Fail(models.ParseError, "invalid mod path")
		}
	}
	volume, _, err := hostImportHome()
	if err != nil {
		return nil, err
	}
	return a.Library.InstallHostModPaths(in, volume)
}
