// Package archive safely and transactionally extracts mod archives.
package archive

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/martes/modkeeper/backend/models"
)

type entry struct {
	name string
	dir  bool
	mode os.FileMode
	open func() (io.ReadCloser, error)
}

func Extract(archivePath, destination string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fail("UnhandledCompression", err)
	}
	defer f.Close()
	return ExtractFile(f, archivePath, destination)
}

// ExtractFile extracts an already-open archive, including one opened through a rooted filesystem.
func ExtractFile(f *os.File, name, destination string) error {
	return ExtractFileContext(context.Background(), f, name, destination)
}

// ExtractFileContext is cancellable during archive reads and staging copies.
func ExtractFileContext(ctx context.Context, f *os.File, name, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return fail("UnhandledCompression", err)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".zip" && ext != ".7z" {
		return fail("UnhandledCompression", fmt.Errorf("unsupported archive extension: %s", ext))
	}
	reader := contextReaderAt{ctx, f}
	var magic [6]byte
	n, err := reader.ReadAt(magic[:], 0)
	if err != nil && err != io.EOF {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail("UnhandledCompression", err)
	}
	// Downloads sometimes carry the wrong supported extension.
	switch {
	case n >= 4 && (string(magic[:4]) == "PK\x03\x04" || string(magic[:4]) == "PK\x05\x06"):
		ext = ".zip"
	case n == len(magic) && string(magic[:]) == "7z\xbc\xaf\x27\x1c":
		ext = ".7z"
	}
	var entries []entry
	switch ext {
	case ".zip":
		r, err := zip.NewReader(reader, info.Size())
		// ZIP flags backslash names as insecure. Normalize them, then validate
		// every entry before writing it to our extraction directory.
		if err != nil && !(r != nil && errors.Is(err, zip.ErrInsecurePath)) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fail("UnhandledCompression", err)
		}
		for _, f := range r.File {
			if err := ctx.Err(); err != nil {
				return err
			}
			f := f
			name := strings.ReplaceAll(f.Name, `\`, "/")
			if strings.HasSuffix(f.Name, `\`) && f.UncompressedSize64 != 0 {
				return fail("UnhandledCompression", fmt.Errorf("nonempty archive directory: %s", name))
			}
			entries = append(entries, entry{name, f.FileInfo().IsDir() || strings.HasSuffix(name, "/"), f.Mode(), f.Open})
		}
	case ".7z":
		r, err := sevenzip.NewReader(reader, info.Size())
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fail("UnhandledCompression", err)
		}
		for _, f := range r.File {
			if err := ctx.Err(); err != nil {
				return err
			}
			f := f
			entries = append(entries, entry{f.Name, f.FileInfo().IsDir(), f.Mode(), f.Open})
		}
	}
	parent := filepath.Dir(filepath.Clean(destination))
	tmp, err := os.MkdirTemp(parent, ".extract-*")
	if err != nil {
		return fail("IOError", err)
	}
	defer os.RemoveAll(tmp)
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.ToSlash(e.name)
		clean := filepath.Clean(filepath.FromSlash(name))
		if !filepath.IsLocal(clean) || strings.Contains(name, `\`) || (len(name) >= 2 && name[1] == ':') {
			return fail("UnhandledCompression", fmt.Errorf("unsafe archive path: %s", name))
		}
		if e.mode&os.ModeSymlink != 0 {
			return fail("UnhandledCompression", fmt.Errorf("symlink archive entry: %s", name))
		}
		out := filepath.Join(tmp, clean)
		if !within(tmp, out) {
			return fail("UnhandledCompression", fmt.Errorf("unsafe archive path: %s", name))
		}
		if e.dir {
			err = os.MkdirAll(out, 0755)
		} else if err = os.MkdirAll(filepath.Dir(out), 0755); err == nil {
			var src io.ReadCloser
			src, err = e.open()
			if err == nil {
				var dst *os.File
				dst, err = os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, e.mode.Perm()&0777)
				if err == nil {
					_, err = io.Copy(dst, contextReader{ctx, src})
					if closeErr := dst.Close(); err == nil {
						err = closeErr
					}
				}
				_ = src.Close()
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fail("UnhandledCompression", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err = os.Lstat(destination); err == nil {
		return fail("IOError", fmt.Errorf("destination already exists"))
	}
	if err = os.Rename(tmp, destination); err != nil {
		return fail("IOError", err)
	}
	return nil
}

type contextReaderAt struct {
	ctx context.Context
	src io.ReaderAt
}

func (r contextReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.ReadAt(p, off)
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func fail(code string, err error) error {
	return fmt.Errorf("%w", &models.Error{Code: code, Data: err.Error()})
}
