// Package stager classifies and stages archive and unpacked mod layouts.
package stager

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/martes/modkeeper/backend/archive"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modfs"
	"github.com/martes/modkeeper/backend/spt"
)

type ProcessInspector interface {
	IsRunning(executables []string) bool
}
type StagedMod struct {
	Root, SourcePath, Name string
	IsStaging              bool
	FS                     modfs.ModFS
}

// Resolve stages supported archives or folders, scans their game-relative mod paths,
// and rejects unknown/ambiguous layouts.
func Resolve(inputs []string, stagingRoot, serverMods, clientPlugins string, inspector ProcessInspector) ([]StagedMod, error) {
	return ResolveContext(context.Background(), inputs, stagingRoot, serverMods, clientPlugins, inspector)
}

func ResolveContext(ctx context.Context, inputs []string, stagingRoot, serverMods, clientPlugins string, inspector ProcessInspector) ([]StagedMod, error) {
	return resolve(ctx, inputs, stagingRoot, serverMods, clientPlugins, inspector, nil)
}

// ResolveHostPath treats the selected path as relative to the configured import root.
func ResolveHostPath(ctx context.Context, hostRoot, input, stagingRoot, serverMods, clientPlugins string) ([]StagedMod, error) {
	root, err := os.OpenRoot(hostRoot)
	if err != nil {
		return nil, models.Fail(models.IOError, "host import root is unavailable")
	}
	defer root.Close()
	return resolve(ctx, []string{input}, stagingRoot, serverMods, clientPlugins, nil, root)
}

func resolve(ctx context.Context, inputs []string, stagingRoot, serverMods, clientPlugins string, inspector ProcessInspector, root *os.Root) ([]StagedMod, error) {
	var out []StagedMod
	for _, input := range inputs {
		path := filepath.Join(stagingRoot, filepath.Base(input)+"-stage")
		_ = os.RemoveAll(path)
		if err := stagePath(ctx, root, input, path, serverMods, clientPlugins); err != nil {
			_ = os.RemoveAll(path)
			return nil, err
		}
		found, err := modfs.ScanFS(ctx, os.DirFS(path), serverMods, clientPlugins)
		if err != nil || found.ModType == "unknown" {
			_ = os.RemoveAll(path)
			if err != nil {
				return nil, err
			}
			return nil, models.Fail(models.UnableToDetermineModId)
		}
		exes := make([]string, len(found.Executables))
		for i, x := range found.Executables {
			exes[i] = filepath.Join(path, x)
		}
		if inspector != nil && inspector.IsRunning(exes) {
			_ = os.RemoveAll(path)
			return nil, models.Fail(models.ProcessRunning)
		}
		name := filepath.Base(input)
		if SupportedArchive(name) {
			name = strings.TrimSuffix(name, filepath.Ext(name))
		}
		out = append(out, StagedMod{path, input, name, true, found})
	}
	return out, nil
}

func SupportedArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".7z":
		return true
	}
	return false
}

func stagePath(ctx context.Context, root *os.Root, input, destination, serverMods, clientPlugins string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var err error
	if root == nil {
		root, err = os.OpenRoot(filepath.Dir(input))
		if err != nil {
			return models.Fail(models.IOError, "import directory is unavailable")
		}
		defer root.Close()
		input = filepath.Base(input)
	}
	if input == "." || !fs.ValidPath(filepath.ToSlash(input)) {
		return models.Fail(models.ParseError, "invalid mod path")
	}
	info, err := root.Lstat(input)
	if err != nil {
		return models.Fail(models.IOError, "mod path is unavailable")
	}
	if info.IsDir() {
		source, err := root.OpenRoot(input)
		if err != nil {
			return models.Fail(models.IOError, "mod folder is unavailable")
		}
		defer source.Close()
		folder := contextFS{ctx: ctx, root: source.FS()}
		// Reject ordinary folders before walking or copying their entire tree.
		packagedServerMods, err := spt.PackageServerMods(folder, serverMods)
		if err != nil {
			return err
		}
		server, _ := fs.Stat(folder, filepath.ToSlash(packagedServerMods))
		client, _ := fs.Stat(folder, filepath.ToSlash(clientPlugins))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if (server == nil || !server.IsDir()) && (client == nil || !client.IsDir()) {
			return models.Fail(models.UnableToDetermineModId)
		}
		found, err := modfs.ScanFS(ctx, folder, serverMods, clientPlugins)
		if err != nil {
			return err
		}
		if found.ModType == "unknown" {
			return models.Fail(models.UnableToDetermineModId)
		}
		if err := os.CopyFS(destination, folder); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return models.Fail(models.IOError, "cannot copy mod folder")
		}
		return nil
	}
	if !info.Mode().IsRegular() || !SupportedArchive(input) {
		return models.Fail(models.UnhandledCompression)
	}
	file, err := root.Open(input)
	if err != nil {
		return models.Fail(models.IOError, "mod archive is unavailable")
	}
	defer file.Close()
	return archive.ExtractFileContext(ctx, file, input, destination)
}

// contextFS keeps both directory enumeration and the chunked CopyFS reads
// cancellable without changing what a rooted filesystem can expose.
type contextFS struct {
	ctx  context.Context
	root fs.FS
}

func (f contextFS) Open(name string) (fs.File, error) {
	if err := f.ctx.Err(); err != nil {
		return nil, err
	}
	file, err := f.root.Open(name)
	if err != nil {
		return nil, err
	}
	return contextFile{File: file, ctx: f.ctx}, nil
}

func (f contextFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := f.ctx.Err(); err != nil {
		return nil, err
	}
	return fs.ReadDir(f.root, name)
}

type contextFile struct {
	fs.File
	ctx context.Context
}

func (f contextFile) Read(p []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	return f.File.Read(p)
}

// CleanUp removes only a staging directory; source archive paths are never targeted.
func CleanUp(isStaging bool, sourcePath string) error {
	if !isStaging {
		return nil
	}
	info, err := os.Lstat(sourcePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("refusing to remove non-staging file")
	}
	return os.RemoveAll(sourcePath)
}
