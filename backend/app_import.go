package backend

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/stager"
)

func hostImportHome() (root, home string, err error) {
	directory, err := os.UserHomeDir()
	if err != nil {
		return "", "", hostImportReadError("find host import home", "host home folder is unavailable", err)
	}
	if !filepath.IsAbs(directory) {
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
		return "", "", nil, hostImportReadError("open host import root", "host import root is unavailable", err)
	}
	defer root.Close()
	items, err := fs.ReadDir(root.FS(), path)
	if err != nil {
		return "", "", nil, hostImportReadError("list host import directory", "cannot read import directory", err)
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

func hostImportReadError(operation, message string, err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, fs.ErrInvalid) || errors.Is(err, syscall.ENOTDIR) {
		return models.Fail(models.IOError, message)
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		slog.Warn(operation, "errno", int(errno))
	} else {
		for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(err) {
			err = cause
		}
		slog.Warn(operation, "cause", fmt.Sprintf("%T", err))
	}
	return models.Fail(models.IOError, message)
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
