//go:build e2e && !server

package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/martes/modkeeper/backend/models"
)

type registryMissingParentRequest struct {
	Method string
	Path   string
	Query  url.Values
	Status int
}

func newPrivateE2ERoot(t testing.TB, prefix string) string {
	t.Helper()
	parent, err := canonicalRegistryMissingParentTempParent(t.TempDir())
	if err != nil {
		t.Fatalf("validate canonical temporary parent for %q: %v", prefix, err)
	}
	root, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		t.Fatalf("create private test root for %q: %v", prefix, err)
	}
	if err := validateRegistryMissingParentRoot(root); err != nil {
		t.Fatalf("validate private test root for %q: %v", prefix, err)
	}
	return root
}

func canonicalRegistryMissingParentTempParent(path string) (string, error) {
	// This is only used for a test-owned temporary directory, before child setup.
	// The fixture assumes no concurrent untrusted writer during validation/use.
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", fmt.Errorf("Registry missing-parent temp parent %q must be absolute and clean", path)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolve Registry missing-parent temp parent %q: %w", path, err)
	}
	if !filepath.IsAbs(resolved) || filepath.Clean(resolved) != resolved {
		return "", fmt.Errorf("resolved Registry missing-parent temp parent %q is not absolute and clean", resolved)
	}
	if err := validateRegistryMissingParentPathAncestry(resolved, false); err != nil {
		return "", fmt.Errorf("validate Registry missing-parent temp parent ancestry: %w", err)
	}
	return resolved, nil
}

func validateRegistryMissingParentRoot(path string) error {
	return validateRegistryMissingParentPathAncestry(path, true)
}

func validateRegistryMissingParentPathAncestry(path string, requirePrivateRoot bool) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("Registry missing-parent path %q must be absolute", path)
	}
	clean := filepath.Clean(path)
	if clean != path {
		return fmt.Errorf("Registry missing-parent path %q is not clean; refusing to normalize dot or parent components", path)
	}
	volume := filepath.VolumeName(path)
	root := volume + string(os.PathSeparator)
	if path == root {
		return fmt.Errorf("Registry missing-parent path %q cannot be a filesystem root", path)
	}
	relative := strings.TrimPrefix(path, root)
	current := root
	components := strings.Split(relative, string(os.PathSeparator))
	for _, component := range components {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect Registry missing-parent path component %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("Registry missing-parent path component %q is a symlink (mode %s)", current, info.Mode())
		}
		if !info.IsDir() {
			return fmt.Errorf("Registry missing-parent path component %q is not a directory (mode %s)", current, info.Mode())
		}
		if requirePrivateRoot && current == path {
			if mode := info.Mode().Perm(); mode != 0700 {
				return fmt.Errorf("Registry missing-parent root %q has permissions %04o; want private mode 0700", current, mode)
			}
		}
	}
	return nil
}

func TestRegistryMissingParentSandboxRootValidation(t *testing.T) {
	testParent := t.TempDir()
	parent, err := canonicalRegistryMissingParentTempParent(testParent)
	if err != nil {
		t.Fatalf("canonicalize test-owned temp parent: %v", err)
	}
	resolvedParent, err := filepath.EvalSymlinks(testParent)
	if err != nil {
		t.Fatal(err)
	}
	if parent != resolvedParent {
		t.Fatalf("temp parent %q differs from its resolved real path %q", parent, resolvedParent)
	}
	private, err := os.MkdirTemp(parent, "private-")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRegistryMissingParentRoot(private); err != nil {
		t.Fatalf("accept MkdirTemp private root: %v", err)
	}

	unprivate := filepath.Join(parent, "unprivate")
	if err := os.Mkdir(unprivate, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unprivate, 0755); err != nil {
		t.Fatal(err)
	}
	if err := validateRegistryMissingParentRoot(unprivate); err == nil || !strings.Contains(err.Error(), "permissions 0755") {
		t.Fatalf("unprivate root validation error = %v; want a diagnostic with mode 0755", err)
	}

	link := filepath.Join(parent, "symlink")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	if err := validateRegistryMissingParentRoot(link); err == nil || !strings.Contains(err.Error(), "is a symlink") {
		t.Fatalf("symlink root validation error = %v; want symlink rejection", err)
	}

	missing := filepath.Join(parent, "missing")
	if err := validateRegistryMissingParentRoot(missing); err == nil || !strings.Contains(err.Error(), "inspect Registry missing-parent path component") {
		t.Fatalf("missing root validation error = %v; want component-specific Lstat error", err)
	}
	nonDirectory := filepath.Join(parent, "not-a-directory")
	if err := os.WriteFile(nonDirectory, []byte("owned test file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateRegistryMissingParentRoot(nonDirectory); err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("non-directory root error = %v; want root type rejection", err)
	}
	if err := validateRegistryMissingParentRoot(filepath.Join(nonDirectory, "child")); err == nil || !strings.Contains(err.Error(), "is not a directory") {
		t.Fatalf("non-directory ancestry error = %v; want component type rejection", err)
	}
	if err := validateRegistryMissingParentRoot(string(os.PathSeparator)); err == nil || !strings.Contains(err.Error(), "filesystem root") {
		t.Fatalf("filesystem-root validation error = %v; want root rejection", err)
	}
	nonClean := parent + string(os.PathSeparator) + ".." + string(os.PathSeparator) + filepath.Base(parent)
	if err := validateRegistryMissingParentRoot(nonClean); err == nil || !strings.Contains(err.Error(), "not clean") {
		t.Fatalf("parent-component validation error = %v; want non-clean input rejection", err)
	}

	realParent := filepath.Join(parent, "real-parent")
	if err := os.Mkdir(realParent, 0700); err != nil {
		t.Fatal(err)
	}
	aliasedParent := filepath.Join(parent, "aliased-parent")
	if err := os.Symlink(realParent, aliasedParent); err != nil {
		t.Fatal(err)
	}
	canonicalParent, err := canonicalRegistryMissingParentTempParent(aliasedParent)
	if err != nil {
		t.Fatalf("canonicalize and validate symlinked temp-parent input: %v", err)
	}
	resolvedAlias, err := filepath.EvalSymlinks(aliasedParent)
	if err != nil {
		t.Fatal(err)
	}
	if canonicalParent != resolvedAlias {
		t.Fatalf("canonical temp parent = %q, want resolved alias %q", canonicalParent, resolvedAlias)
	}
	child, err := os.MkdirTemp(canonicalParent, "child-")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(child) != canonicalParent {
		t.Fatalf("child temp parent = %q, want canonical parent %q", filepath.Dir(child), canonicalParent)
	}
	if err := validateRegistryMissingParentRoot(child); err != nil {
		t.Fatalf("accept child under canonical real parent: %v", err)
	}
	aliasedChild := filepath.Join(aliasedParent, filepath.Base(child))
	if err := validateRegistryMissingParentRoot(aliasedChild); err == nil || !strings.Contains(err.Error(), "path component") || !strings.Contains(err.Error(), "is a symlink") {
		t.Fatalf("intermediate symlink root validation error = %v; want precise component rejection", err)
	}
}

func registryMissingParentRequests(mu *sync.Mutex, requests *[]registryMissingParentRequest) []registryMissingParentRequest {
	mu.Lock()
	defer mu.Unlock()
	return append([]registryMissingParentRequest(nil), (*requests)...)
}

func assertRegistryMissingParentRequestLedger(requests []registryMissingParentRequest, expectedPaths map[string]int) error {
	counts := make(map[string]int)
	for _, request := range requests {
		if request.Method != http.MethodGet {
			return fmt.Errorf("unexpected Forge method %q for %s", request.Method, request.Path)
		}
		if request.Status != http.StatusOK {
			return fmt.Errorf("Forge request %s %s returned %d", request.Method, request.Path, request.Status)
		}
		if _, ok := expectedPaths[request.Path]; !ok {
			return fmt.Errorf("unexpected passive Forge request %s %s", request.Method, request.Path)
		}
		counts[request.Path]++
		var want url.Values
		switch request.Path {
		case "/mods":
			want = url.Values{
				"filter[spt_version]": {registryMissingParentSPT},
				"include":             {"versions"},
				"page":                {"1"},
				"per_page":            {"20"},
			}
		case "/addons":
			want = url.Values{"include": {"mod"}, "page": {"1"}, "per_page": {"20"}}
		case registryMissingParentAddonPath:
			want = url.Values{"include": {"mod"}}
		case registryMissingParentVersionsPath:
			want = registryMissingParentVersionsQuery()
		case registryMissingParentParentPath:
			want = url.Values{}
		case registryMissingParentParentVersionsPath:
			want = registryMissingParentVersionsQuery()
		case registryMissingParentDecoyPath:
			want = url.Values{}
		case registryMissingParentDecoyVersionsPath:
			want = registryMissingParentVersionsQuery()
		default:
			return fmt.Errorf("no query contract for Forge path %s", request.Path)
		}
		if !reflect.DeepEqual(request.Query, want) {
			return fmt.Errorf("Forge request %s query=%v, want exactly %v", request.Path, request.Query, want)
		}
	}
	for path, want := range expectedPaths {
		if counts[path] != want {
			return fmt.Errorf("Forge request GET %s count=%d, want exactly %d", path, counts[path], want)
		}
	}
	return nil
}

func registryMissingParentVersionsQuery() url.Values {
	return url.Values{
		"filter[spt_version]": {registryMissingParentSPT},
		"include":             {"dependencies"},
		"page":                {"1"},
		"per_page":            {"50"},
	}
}

func registryMissingParentComparableWorkspace(workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace == nil {
		return nil
	}
	copy := *workspace
	// Workspace() increments this read-generated counter on every capture; all
	// durable and user-visible fields remain in the exact comparison.
	copy.WorkspaceRevision = 0
	return &copy
}

func validateRegistryMissingParentDecoyWorkspace(workspace *models.LibraryWorkspace, libraryID, installedModID string) error {
	if workspace == nil || workspace.ActiveLibraryID == nil || *workspace.ActiveLibraryID != libraryID {
		return fmt.Errorf("active workspace/library = %+v/%v, want %q", workspace, workspaceActiveLibraryID(workspace), libraryID)
	}
	mods := workspace.ModsByLibraryID[libraryID]
	if len(mods) != 1 {
		return fmt.Errorf("installed decoy count=%d, want exactly one: %+v", len(mods), mods)
	}
	mod := mods[0]
	if mod.ID != installedModID || mod.Name != registryMissingParentParentName || mod.Source == nil || *mod.Source != models.ModSourceForge || mod.ForgeKind == nil || *mod.ForgeKind != models.ForgeKindMod || mod.ForgeID == nil || uint64(*mod.ForgeID) != registryMissingParentDecoyID || mod.ForgeGUID == nil || *mod.ForgeGUID != registryMissingParentDecoyGUID || mod.ForgeVersionID == nil || uint64(*mod.ForgeVersionID) != registryMissingParentDecoyVersionID || mod.Version == nil || *mod.Version != registryMissingParentDecoyVersion {
		return fmt.Errorf("installed same-name Forge decoy=%+v; want ID/GUID/version %d/%s/%s", mod, registryMissingParentDecoyID, registryMissingParentDecoyGUID, registryMissingParentDecoyVersion)
	}
	if uint64(*mod.ForgeID) == registryMissingParentParentID && *mod.ForgeGUID == registryMissingParentParentGUID {
		return fmt.Errorf("installed decoy accidentally satisfies required parent identity: %+v", mod)
	}
	return nil
}

func workspaceActiveLibraryID(workspace *models.LibraryWorkspace) any {
	if workspace == nil {
		return nil
	}
	return workspace.ActiveLibraryID
}

func assertRegistryMissingParentPersistedDecoy(fixtureRoot, libraryRoot, installedModID string) error {
	path := filepath.Join(libraryRoot, "manifest.toml")
	if err := requireHiddenSelectionPathWithin(fixtureRoot, path); err != nil {
		return fmt.Errorf("library manifest path: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("library manifest is not a regular owned file: %q: %v", path, err)
	}
	var manifest struct {
		Mods map[string]models.Mod `toml:"mods"`
	}
	if _, err := toml.DecodeFile(path, &manifest); err != nil {
		return fmt.Errorf("decode persisted library manifest: %w", err)
	}
	if len(manifest.Mods) != 1 {
		return fmt.Errorf("persisted library mod count=%d, want one: %+v", len(manifest.Mods), manifest.Mods)
	}
	mod, ok := manifest.Mods[installedModID]
	if !ok || mod.ID != installedModID || mod.Name != registryMissingParentParentName || mod.Source != models.ModSourceForge || mod.ForgeKind == nil || *mod.ForgeKind != models.ForgeKindMod || mod.ForgeID == nil || *mod.ForgeID != registryMissingParentDecoyID || mod.ForgeGUID == nil || *mod.ForgeGUID != registryMissingParentDecoyGUID || mod.ForgeVersionID == nil || *mod.ForgeVersionID != registryMissingParentDecoyVersionID || mod.Version == nil || *mod.Version != registryMissingParentDecoyVersion {
		return fmt.Errorf("persisted decoy manifest entry=%+v, want exact wrong Forge identity", mod)
	}
	return nil
}

func registryMissingParentFilesystemSnapshot(t *testing.T, roots map[string]string) map[string]string {
	t.Helper()
	snapshot := make(map[string]string)
	for label, root := range roots {
		if _, err := os.Lstat(root); os.IsNotExist(err) {
			snapshot[label] = "absent"
			continue
		} else if err != nil {
			t.Fatalf("inspect %s snapshot root %q: %v", label, root, err)
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			value := info.Mode().String()
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				target, err := os.Readlink(path)
				if err != nil {
					return err
				}
				value += ":" + target
			case info.Mode().IsRegular():
				contents, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				value += fmt.Sprintf(":%d:%x", info.Size(), sha256.Sum256(contents))
			case !info.IsDir():
				value += fmt.Sprintf(":%d", info.Size())
			}
			snapshot[label+":"+rel] = value
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s snapshot root %q: %v", label, root, err)
		}
	}
	return snapshot
}

func assertRegistryMissingParentSentinel(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "parent-sentinel.txt")
	info, statErr := os.Lstat(path)
	contents, readErr := os.ReadFile(path)
	if statErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || readErr != nil || string(contents) != registryMissingParentSentinel {
		t.Errorf("parent sentinel after bounded Registry child = mode %v, bytes %q, stat %v, read %v; want unchanged regular-file bytes", info, contents, statErr, readErr)
	}
}
