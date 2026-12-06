//go:build windows

package backend

import (
	"archive/zip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
	"golang.org/x/sys/windows"
)

type windowsLinkProofSink struct {
	syncCompleted chan models.WorkspaceEvent
}

func (s *windowsLinkProofSink) Progress(models.TaskProgressEvent) error { return nil }

func (s *windowsLinkProofSink) Workspace(event models.WorkspaceEvent) error {
	if event.Type == models.WorkspaceEventSyncCompleted && event.TaskID == "windows-native-link-sync" {
		select {
		case s.syncCompleted <- event:
		default:
		}
	}
	return nil
}

func waitWindowsLinkSync(t *testing.T, events <-chan models.WorkspaceEvent) models.WorkspaceEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(30 * time.Second):
		t.Fatal("timed out waiting for real Sync completion event")
		return models.WorkspaceEvent{}
	}
}

func windowsWriteModArchive(path string, entries map[string]string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	writer := zip.NewWriter(file)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, createErr := writer.Create(name)
		if createErr != nil {
			_ = writer.Close()
			_ = file.Close()
			return createErr
		}
		if _, writeErr := entry.Write([]byte(entries[name])); writeErr != nil {
			_ = writer.Close()
			_ = file.Close()
			return writeErr
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func windowsAssertOwnedLibraryRoots(root, nonce, configPath, gameRoot, libraryRoot string) error {
	if err := windowsRequireOwnedRoot(root, nonce, true); err != nil {
		return err
	}
	for label, path := range map[string]string{
		"config file":  configPath,
		"game root":    gameRoot,
		"library root": libraryRoot,
	} {
		if err := windowsRequireNoReparseThrough(path); err != nil {
			return fmt.Errorf("%s %q has an unsafe path component: %w", label, path, err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("inspect exact %s %q: %w", label, path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || (label == "config file" && !info.Mode().IsRegular()) || (label != "config file" && !info.IsDir()) {
			return fmt.Errorf("exact %s %q has unexpected type %v", label, path, info.Mode())
		}
	}
	return nil
}

func windowsAssertEmptyRecoveryInputs(layout deployment.Layout) error {
	paths := layout.Paths()
	for _, dir := range []string{paths.Staging, paths.Backups} {
		if err := windowsRequireNoReparseThrough(dir); err != nil {
			return fmt.Errorf("recovery directory %q: %w", dir, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("read recovery directory %q: %w", dir, err)
		}
		if len(entries) != 0 {
			return fmt.Errorf("recovery directory %q contains %d entries: %v", dir, len(entries), entries)
		}
	}
	for _, path := range []string{
		paths.SyncIntent,
		filepath.Join(layout.LibraryRoot, ".deployment-policy.pending"),
		filepath.Join(layout.LibraryRoot, ".modkeeper-purge-recovery.toml"),
	} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("recovery input %q is not absent: %v", path, err)
		}
	}
	entries, err := os.ReadDir(layout.LibraryRoot)
	if err != nil {
		return fmt.Errorf("read library root for per-operation Sync journals: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".sync-intent-op-") || strings.HasPrefix(entry.Name(), ".sync-intent-retired-") || strings.HasPrefix(entry.Name(), ".mkp-") {
			return fmt.Errorf("orphaned Sync or purge recovery input remains: %q", filepath.Join(layout.LibraryRoot, entry.Name()))
		}
	}
	mods, err := os.ReadDir(paths.Mods)
	if err != nil {
		return fmt.Errorf("read mod root: %w", err)
	}
	for _, mod := range mods {
		if strings.HasPrefix(mod.Name(), ".modkeeper-tmp-") {
			return fmt.Errorf("mod recovery temporary remains: %q", filepath.Join(paths.Mods, mod.Name()))
		}
		if mod.Type()&os.ModeSymlink != 0 || !mod.IsDir() {
			return fmt.Errorf("unexpected non-directory mod root entry %q (%v)", mod.Name(), mod.Type())
		}
		if err := windowsRequireNoReparseThrough(filepath.Join(paths.Mods, mod.Name())); err != nil {
			return fmt.Errorf("mod source root %q: %w", mod.Name(), err)
		}
	}
	return nil
}

func windowsFindSourceMod(t *testing.T, libraryRoot, relative, expected string) string {
	t.Helper()
	modsRoot := filepath.Join(libraryRoot, "mods")
	entries, err := os.ReadDir(modsRoot)
	if err != nil {
		t.Fatal(err)
	}
	var matches []string
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		path := filepath.Join(modsRoot, entry.Name(), filepath.FromSlash(relative))
		data, readErr := os.ReadFile(path)
		if readErr == nil && string(data) == expected {
			matches = append(matches, entry.Name())
		} else if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			t.Fatalf("read candidate installed source %q: %v", path, readErr)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("source %q matched mod roots %v; want exactly one", relative, matches)
	}
	return matches[0]
}

func windowsAssertLink(t *testing.T, linkPath, sourcePath string, directory bool) {
	t.Helper()
	if err := windowsRequireNoReparseThrough(filepath.Dir(linkPath)); err != nil {
		t.Fatalf("link parent must be an owned ordinary directory %q: %v", linkPath, err)
	}
	if err := windowsRequireNoReparseThrough(sourcePath); err != nil {
		t.Fatalf("link source must be an owned ordinary path %q: %v", sourcePath, err)
	}
	info, err := os.Lstat(linkPath)
	if err != nil {
		t.Fatalf("Lstat actual deployment link %q: %v", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("deployment target %q is mode %v, want an actual Windows symbolic link", linkPath, info.Mode())
	}
	attrs, tag, err := windowsAttributes(linkPath)
	if err != nil {
		t.Fatalf("inspect actual Windows reparse type at %q: %v", linkPath, err)
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 || tag != windows.IO_REPARSE_TAG_SYMLINK {
		t.Fatalf("deployment target %q has reparse attributes/tag %#x/%#x, want symbolic-link tag %#x", linkPath, attrs, tag, windows.IO_REPARSE_TAG_SYMLINK)
	}
	targetInfo, err := os.Stat(linkPath)
	if err != nil {
		t.Fatalf("follow actual deployment link %q: %v", linkPath, err)
	}
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil || !os.SameFile(targetInfo, sourceInfo) {
		t.Fatalf("deployment link %q resolves to source %q: same=%v statErr=%v", linkPath, sourcePath, err == nil && os.SameFile(targetInfo, sourceInfo), err)
	}
	if directory && !targetInfo.IsDir() {
		t.Fatalf("directory link %q resolves to non-directory %q", linkPath, sourcePath)
	}
	if !directory && !targetInfo.Mode().IsRegular() {
		t.Fatalf("file link %q resolves to non-regular file %q", linkPath, sourcePath)
	}
}

func windowsAssertDeploymentArtifacts(t *testing.T, layout deployment.Layout, fileLink, fileSource, directoryLink, directorySource string) {
	t.Helper()
	state, err := deployment.LoadState(layout)
	if err != nil {
		t.Fatalf("load actual persisted deployment state: %v", err)
	}
	for _, expected := range []struct {
		target, source string
	}{
		{target: filepath.ToSlash(strings.TrimPrefix(fileLink, layout.GameRoot+string(filepath.Separator))), source: filepath.ToSlash(strings.TrimPrefix(fileSource, layout.LibraryRoot+string(filepath.Separator)))},
		{target: filepath.ToSlash(strings.TrimPrefix(directoryLink, layout.GameRoot+string(filepath.Separator))), source: filepath.ToSlash(strings.TrimPrefix(directorySource, layout.LibraryRoot+string(filepath.Separator)))},
	} {
		count := 0
		for _, artifact := range state.Artifacts {
			if strings.EqualFold(filepath.ToSlash(artifact.Target), expected.target) {
				count++
				if artifact.Kind != linker.Symlink || !strings.EqualFold(filepath.ToSlash(artifact.Source), expected.source) {
					t.Fatalf("deployment artifact = %+v, want exact symlink target/source %q/%q", artifact, expected.target, expected.source)
				}
			}
		}
		if count != 1 {
			t.Fatalf("deployment state has %d records for target %q, want exactly one", count, expected.target)
		}
	}
}

func windowsAssertWorkspacePolicy(t *testing.T, workspace *models.LibraryWorkspace, libraryID, libraryRoot, gameRoot string) {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		t.Fatalf("active library after policy reopen = %+v, want %q", workspace, libraryID)
	}
	for _, entry := range workspace.Libraries {
		if entry.Summary == nil || entry.Summary.ID != libraryID {
			continue
		}
		if !windowsSamePath(entry.Summary.LibraryRoot, libraryRoot) || !windowsSamePath(entry.Summary.GameRoot, gameRoot) || entry.Summary.TargetRuntime != models.TargetWindows || entry.Summary.DeploymentMethod != models.DeploymentMethodLink || entry.Summary.PolicyUncertain {
			t.Fatalf("real workspace roots/policy = %+v, want game=%q library=%q Windows/link", entry.Summary, gameRoot, libraryRoot)
		}
		return
	}
	t.Fatalf("workspace does not contain real library %q: %+v", libraryID, workspace.Libraries)
}

func windowsAssertNoDeploymentState(layout deployment.Layout) error {
	path := layout.Paths().Deployment
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deployment state %q must be absent before the first real Sync: %v", path, err)
	}
	return nil
}

func windowsAssertPersistedPolicy(t *testing.T, manifest []byte) {
	t.Helper()
	var policy struct {
		TargetRuntime    models.TargetRuntime    `toml:"targetRuntime"`
		DeploymentMethod models.DeploymentMethod `toml:"deploymentMethod"`
	}
	if _, err := toml.Decode(string(manifest), &policy); err != nil {
		t.Fatalf("decode actual library manifest policy: %v", err)
	}
	if policy.TargetRuntime != models.TargetWindows || policy.DeploymentMethod != models.DeploymentMethodLink {
		t.Fatalf("persisted policy = %q/%q, want windows/link", policy.TargetRuntime, policy.DeploymentMethod)
	}
}

func windowsAssertSentinel(path string) error {
	if err := windowsRequireNoReparseThrough(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("parent sentinel changed type: %v", info.Mode())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(data) != windowsLinkSentinel {
		return fmt.Errorf("parent sentinel bytes changed to %q", data)
	}
	return nil
}

func windowsRequireOwnedRoot(root, nonce string, requireMarker bool) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return fmt.Errorf("fixture root is not a clean absolute path: %q", root)
	}
	if err := windowsRequireNoReparseThrough(root); err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("fixture root is not a real directory: %v %v", info, err)
	}
	if !requireMarker {
		return nil
	}
	marker := filepath.Join(root, ".windows-link-proof-nonce")
	if err := windowsRequireNoReparseThrough(marker); err != nil {
		return err
	}
	markerInfo, err := os.Lstat(marker)
	if err != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("fixture nonce marker is not a regular file: %v %v", markerInfo, err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || nonce == "" || string(data) != nonce {
		return fmt.Errorf("fixture nonce mismatch at %q: %v", marker, err)
	}
	return nil
}

func windowsRequireFreshOwnedPath(root, path string) error {
	if err := windowsRequireOwnedPathAncestors(root, path); err != nil {
		return err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("expected fresh absent fixture path %q: %v", path, err)
	}
	return nil
}

func windowsRequireOwnedPathAncestors(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("path %q is outside owned fixture root %q", path, root)
	}
	if err := windowsRequireNoReparseThrough(filepath.Dir(path)); err != nil {
		return fmt.Errorf("parent path for %q: %w", path, err)
	}
	return nil
}

func windowsRequireNoReparseThrough(path string) error {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return err
	}
	volume := filepath.VolumeName(absolute)
	if volume == "" {
		return fmt.Errorf("path has no native Windows volume: %q", absolute)
	}
	current := volume + string(filepath.Separator)
	if err := windowsRejectReparse(current); err != nil {
		return fmt.Errorf("inspect volume root %q: %w", current, err)
	}
	rest := strings.TrimLeft(strings.TrimPrefix(absolute, volume), `\/`)
	if rest == "" {
		return nil
	}
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' })
	for index, part := range parts {
		current = filepath.Join(current, part)
		if _, err := os.Lstat(current); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return fmt.Errorf("inspect path component %q: %w", current, err)
		}
		attrs, err := windowsAttributes(current)
		if err != nil {
			return fmt.Errorf("inspect native attributes for %q: %w", current, err)
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("reparse-point ancestor is not allowed: %q", current)
		}
		if index < len(parts)-1 && attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return fmt.Errorf("non-directory path component %q", current)
		}
	}
	return nil
}

func windowsRejectReparse(path string) error {
	attrs, _, err := windowsAttributes(path)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("reparse-point volume root is not allowed: %q", path)
	}
	return nil
}

func windowsAttributes(path string) (uint32, uint32, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	handle, err := windows.CreateFile(
		name, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0,
	)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseHandle(handle)
	var tag struct{ attributes, reparseTag uint32 }
	if err := windows.GetFileInformationByHandleEx(handle, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&tag)), uint32(unsafe.Sizeof(tag))); err != nil {
		return 0, 0, err
	}
	return tag.attributes, tag.reparseTag, nil
}

func windowsSamePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func windowsLinkHelperEnvironment(environment []string, values map[string]string) []string {
	keys := make(map[string]bool, len(values))
	for key := range values {
		keys[strings.ToUpper(key)] = true
	}
	result := make([]string, 0, len(environment)+len(values))
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		if !keys[strings.ToUpper(key)] {
			result = append(result, entry)
		}
	}
	for key, value := range values {
		result = append(result, key+"="+value)
	}
	return result
}
