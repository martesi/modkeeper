package deployment

import (
	"fmt"
	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/spt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func targetPath(l Layout, p string) string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	if parts[0] == "SPT" || parts[0] == "SPT_Runtime" {
		return pathKey(filepath.Join(filepath.Dir(l.Rules.ServerExe), filepath.FromSlash(strings.Join(parts[1:], "/"))))
	}
	return pathKey(p)
}
func ancestors(p string) []string {
	p = pathKey(p)
	var out []string
	for p != "." && p != "" {
		out = append(out, p)
		parent := pathKey(filepath.Dir(filepath.FromSlash(p)))
		if parent == p {
			break
		}
		p = parent
	}
	return out
}
func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type sourceClaim struct {
	ModID, Relative, Target string
}

// Plan prefers copies when the source and destination support them.
func Plan(mods []models.Mod, l Layout) (DeploymentPlan, error) {
	file, directory, err := probeMethods(l)
	if err != nil {
		return DeploymentPlan{}, ioError(err)
	}
	plan, err := planWithKindsTarget(mods, l, file, directory, models.TargetWindows)
	plan.Method = models.DeploymentMethodCopyFirst
	return plan, err
}

func PlanWithMethod(mods []models.Mod, l Layout, method models.DeploymentMethod) (DeploymentPlan, error) {
	target := models.TargetWindows
	if method != models.DeploymentMethodCopyFirst {
		target = models.TargetLinux
	}
	return planWithMethod(mods, l, method, probeLinkConsumer, target)
}

func planWithMethod(mods []models.Mod, l Layout, method models.DeploymentMethod, probeLink func(Layout) (linker.Capabilities, error), targets ...models.TargetRuntime) (DeploymentPlan, error) {
	var target models.TargetRuntime
	if len(targets) > 0 {
		target = targets[0]
	}
	file, dir, err := deploymentKinds(l, method, probeLink)
	if err != nil {
		return DeploymentPlan{}, err
	}
	plan, err := planWithKindsTarget(mods, l, file, dir, target)
	plan.Method = method
	return plan, err
}

func deploymentKinds(l Layout, method models.DeploymentMethod, probeLink func(Layout) (linker.Capabilities, error)) (linker.ArtifactKind, linker.ArtifactKind, error) {
	switch method {
	case models.DeploymentMethodCopy:
		return linker.Copy, linker.Copy, nil
	case models.DeploymentMethodLink:
		kinds, err := probeLink(l)
		if err != nil {
			return "", "", ioError(err)
		}
		if kinds.File == "" {
			return "", "", models.Fail(models.ParseError, "links are not supported by the selected library and game filesystems")
		}
		return kinds.File, kinds.Directory, nil
	case models.DeploymentMethodCopyFirst:
		file, dir, err := probeMethods(l)
		return file, dir, ioError(err)
	default:
		return "", "", invalid(l, fmt.Sprintf("unknown deployment method %q", method))
	}
}

func discoverClaims(mods []models.Mod, l Layout) ([]sourceClaim, map[string]map[string]bool, map[string][]string, error) {
	owners := map[string]map[string]bool{}
	files := map[string][]string{}
	add := func(p, id string) {
		p = pathKey(p)
		if owners[p] == nil {
			owners[p] = map[string]bool{}
		}
		owners[p][id] = true
	}
	for _, root := range ProtectedPaths(l.Rules) {
		for _, p := range ancestors(root) {
			add(p, "__SYSTEM__")
		}
	}
	ids := map[string]bool{}
	var claims []sourceClaim
	// Root-only matching avoids accidentally excluding payloads inside a
	// directory that is deployed as one link.
	ignored := map[string]bool{}
	for _, name := range strings.FieldsFunc(l.IgnoredFiles, func(r rune) bool { return r == '\n' || r == ',' }) {
		name = strings.TrimSpace(name)
		if name != "" && !strings.Contains(name, "/") {
			ignored[simpleFold(name)] = true
		}
	}
	for _, mod := range mods {
		if !mod.Enabled {
			continue
		}
		if !safeRelative(mod.ID) || filepath.Base(mod.ID) != mod.ID || ids[mod.ID] {
			return nil, nil, nil, collision(mod.ID)
		}
		ids[mod.ID] = true
		sourceRoot := filepath.Join("mods", mod.ID)
		if !contained(l.LibraryRoot, sourceRoot, true) {
			return nil, nil, nil, collision(mod.ID)
		}
		root := filepath.Join(l.LibraryRoot, sourceRoot)
		if _, err := spt.PackageServerMods(os.DirFS(root), spt.LegacyServerMods); err != nil {
			return nil, nil, nil, ioError(err)
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !utf8.ValidString(path) {
				return models.Fail(models.Unexpected)
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = pathKey(rel)
			if !strings.Contains(rel, "/") && ignored[simpleFold(rel)] {
				return nil
			}
			if strings.SplitN(rel, "/", 2)[0] == "SPT_Runtime" && !strings.HasPrefix(rel, spt.RuntimeServerMods+"/") {
				return collision(rel)
			}
			target := targetPath(l, rel)
			files[mod.ID] = append(files[mod.ID], rel)
			claims = append(claims, sourceClaim{ModID: mod.ID, Relative: rel, Target: target})
			for _, p := range ancestors(target) {
				add(p, mod.ID)
			}
			return nil
		})
		if err != nil {
			return nil, nil, nil, ioError(err)
		}
	}
	return claims, owners, files, nil
}

func claimKey(p string, windows bool) string {
	p = pathKey(p)
	if windows {
		parts := strings.Split(filepath.ToSlash(p), "/")
		for i := range parts {
			parts[i] = simpleFold(parts[i])
		}
		return strings.Join(parts, "/")
	}
	return p
}

func simpleFold(s string) string {
	return strings.Map(func(r rune) rune {
		min := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < min {
				min = next
			}
		}
		return min
	}, s)
}

func claimConflicts(claims []sourceClaim, targets ...models.TargetRuntime) (map[string]string, string) {
	var target models.TargetRuntime
	if len(targets) > 0 {
		target = targets[0]
	}
	windows := runtime.GOOS == "windows" || target == models.TargetWindows
	byMod := map[string]string{}
	var operationPath string
	check := func(target bool) {
		index := map[string][]sourceClaim{}
		for _, claim := range claims {
			p := claim.Relative
			if target {
				p = claim.Target
			}
			key := claimKey(p, windows)
			index[key] = append(index[key], claim)
		}
		mark := func(entries []sourceClaim, path string) {
			ids := map[string]bool{}
			counts := map[string]int{}
			for _, entry := range entries {
				ids[entry.ModID] = true
				counts[entry.ModID]++
			}
			for _, count := range counts {
				if count > 1 && (operationPath == "" || path < operationPath) {
					operationPath = path
				}
			}
			for id := range ids {
				for other := range ids {
					if id != other && (byMod[id] == "" || path < byMod[id]) {
						byMod[id] = path
					}
				}
			}
		}
		for _, key := range sortedKeys(index) {
			entries := index[key]
			claimPath := func(entries []sourceClaim) string {
				path := ""
				for _, entry := range entries {
					p := entry.Relative
					if target {
						p = entry.Target
					}
					if path == "" || p < path {
						path = p
					}
				}
				return path
			}
			if len(entries) > 1 {
				mark(entries, claimPath(entries))
			}
			for _, parent := range ancestors(filepath.FromSlash(key))[1:] {
				if ancestors := index[claimKey(parent, windows)]; len(ancestors) > 0 {
					combined := append(append([]sourceClaim{}, entries...), ancestors...)
					mark(combined, claimPath(combined))
				}
			}
		}
		// Distinct spellings of a proper directory prefix alias on Windows, even
		// when the complete file claims differ. Exact shared directory spelling
		// remains valid. Track spelling per component prefix to catch mixed-mod
		// and same-mod aliases alike.
		prefixes := map[string]map[string]map[string]bool{}
		for _, claim := range claims {
			p := claim.Relative
			if target {
				p = claim.Target
			}
			parts := strings.Split(filepath.ToSlash(pathKey(p)), "/")
			for i := 1; i < len(parts); i++ {
				raw := strings.Join(parts[:i], "/")
				key := claimKey(raw, windows)
				if prefixes[key] == nil {
					prefixes[key] = map[string]map[string]bool{}
				}
				if prefixes[key][raw] == nil {
					prefixes[key][raw] = map[string]bool{}
				}
				prefixes[key][raw][claim.ModID] = true
			}
		}
		for _, spellings := range prefixes {
			if len(spellings) < 2 {
				continue
			}
			spellingsSorted := make([]string, 0, len(spellings))
			for spelling := range spellings {
				spellingsSorted = append(spellingsSorted, spelling)
			}
			sort.Strings(spellingsSorted)
			for i := 0; i < len(spellingsSorted); i++ {
				for j := i + 1; j < len(spellingsSorted); j++ {
					left, right := spellingsSorted[i], spellingsSorted[j]
					for id := range spellings[left] {
						if spellings[right][id] {
							if operationPath == "" || left < operationPath {
								operationPath = left
							}
						}
					}
					for id := range spellings[left] {
						for other := range spellings[right] {
							if id != other && (byMod[id] == "" || left < byMod[id]) {
								byMod[id] = left
							}
							if id != other && (byMod[other] == "" || left < byMod[other]) {
								byMod[other] = left
							}
						}
					}
				}
			}
		}
	}
	check(false)
	check(true)
	return byMod, operationPath
}

// PlanWithKinds supports the link fallback and deterministic capability tests.
func PlanWithKinds(mods []models.Mod, l Layout, fileKind, dirKind linker.ArtifactKind) (DeploymentPlan, error) {
	return planWithKindsTarget(mods, l, fileKind, dirKind, "")
}

func planWithKindsTarget(mods []models.Mod, l Layout, fileKind, dirKind linker.ArtifactKind, target models.TargetRuntime) (DeploymentPlan, error) {
	state, e := LoadState(l)
	if e != nil {
		return DeploymentPlan{}, e
	}
	return planWithRecordedState(mods, l, fileKind, dirKind, target, indexDeployment(state), false)
}

type deploymentIndex struct {
	targets     map[string]DeploymentArtifact
	dirs        map[string]bool
	linkParents map[string]bool
}

func indexDeployment(state DeploymentState) deploymentIndex {
	index := deploymentIndex{
		targets:     make(map[string]DeploymentArtifact, len(state.Artifacts)),
		dirs:        make(map[string]bool, len(state.CreatedDirs)),
		linkParents: map[string]bool{},
	}
	for _, a := range state.Artifacts {
		key := pathKey(a.Target)
		index.targets[key] = a
		if state.Method != models.DeploymentMethodLink || a.Kind != linker.Symlink && a.Kind != linker.Hardlink {
			continue
		}
		parts := strings.SplitN(pathKey(a.Source), "/", 3)
		if len(parts) == 3 && parts[0] == "mods" {
			for _, parent := range ancestors(filepath.Dir(key)) {
				index.linkParents[parent+"\x00"+parts[1]] = true
			}
		}
	}
	for _, dir := range state.CreatedDirs {
		index.dirs[pathKey(dir)] = true
	}
	return index
}

func planWithRecordedState(mods []models.Mod, l Layout, fileKind, dirKind linker.ArtifactKind, target models.TargetRuntime, index deploymentIndex, preserveLinks bool) (DeploymentPlan, error) {
	claims, owners, files, e := discoverClaims(mods, l)
	if e != nil {
		return DeploymentPlan{}, e
	}
	conflicts, operationConflict := claimConflicts(claims, target)
	if operationConflict != "" {
		return DeploymentPlan{}, collision(operationConflict)
	}
	if len(conflicts) > 0 {
		paths := make([]string, 0, len(conflicts))
		for _, path := range conflicts {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		return DeploymentPlan{}, collision(paths[0])
	}
	return planFromClaims(l, fileKind, dirKind, index, owners, files, preserveLinks)
}

func planFromClaims(l Layout, fileKind, dirKind linker.ArtifactKind, index deploymentIndex, owners map[string]map[string]bool, files map[string][]string, preserveLinks bool) (DeploymentPlan, error) {
	selected := map[string]DeploymentArtifact{}
	dirs := map[string]bool{}
	ownedDir := func(p string) bool {
		if index.dirs[p] {
			return true
		}
		if a, ok := index.targets[p]; ok {
			owned, _ := recorded(l, a)
			return owned
		}
		return false
	}
	kept := map[string]bool{}
	expand := map[string]bool{}

	for _, id := range sortedKeys(files) {
		for _, file := range files[id] {
			parts := strings.Split(file, "/")
			p := ""
			for _, part := range parts {
				p = pathKey(filepath.Join(p, part))
				target := targetPath(l, p)
				if len(owners[target]) != 1 || expand[target] {
					continue
				}
				if _, planned := selected[target]; planned {
					break
				}
				source := filepath.Join(l.Paths().Mods, id, p)
				meta, err := os.Stat(source)
				if err != nil {
					return DeploymentPlan{}, ioError(err)
				}
				kind := fileKind
				if meta.IsDir() {
					// A hardlink-only deployment keeps real directories.
					if dirKind == "" || preserveLinks && index.linkParents[target+"\x00"+id] {
						// Keep the prior file-link topology even if its shared
						// parent vanished; only an explicit purge rebuilds it.
						expand[target] = true
						continue
					}
					kind = dirKind
				}
				if old, ok := index.targets[target]; preserveLinks && ok && old.Kind == kind &&
					(old.Fingerprint == nil) == meta.IsDir() &&
					pathKey(old.Source) == pathKey(filepath.Join("mods", id, p)) {
					// Symlinks follow changes at the same source path. Hardlinks
					// only do so while the library source remains the same file.
					sameSource := kind == linker.Symlink
					if kind == linker.Hardlink && old.FileID != "" {
						id, err := fileIdentity(source)
						sameSource = err == nil && id == old.FileID
					}
					if sameSource {
						selected[target] = old
						kept[target] = true
						for _, d := range ancestors(filepath.Dir(target)) {
							dirs[d] = true
						}
						break
					}
				}
				if meta.IsDir() && (kind == linker.Copy || kind == linker.Symlink) {
					// Inspect an existing shared directory without following
					// redirects in any ancestor. The leaf itself may be a
					// valid, previously recorded directory link.
					if kind == linker.Symlink && !contained(l.GameRoot, target, false) {
						return DeploymentPlan{}, collision(target)
					}
					dest := filepath.Join(l.GameRoot, target)
					dm, err := os.Lstat(dest)
					if err != nil && !os.IsNotExist(err) {
						return DeploymentPlan{}, ioError(err)
					}
					if err == nil && !ownedDir(target) {
						if !dm.IsDir() {
							return DeploymentPlan{}, collision(target)
						}
						if kind == linker.Copy {
							// Keep Copy's existing rules for protected trees.
							for _, r := range ProtectedPaths(l.Rules) {
								if within(r, target) {
									return DeploymentPlan{}, collision(target)
								}
							}
						} else if dm.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
							return DeploymentPlan{}, collision(target)
						}
						// A real directory already in the game is not evidence
						// of ownership. Leave it in place and plan its children.
						expand[target] = true
						continue
					}
				}
				if kind == linker.Copy && meta.IsDir() {
					err = filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
						if err != nil {
							return err
						}
						rel, err := filepath.Rel(source, path)
						if err != nil {
							return err
						}
						t := pathKey(filepath.Join(target, rel))
						if d.IsDir() {
							dirs[t] = true
							return nil
						}
						if !d.Type().IsRegular() {
							return collision(path)
						}
						s, err := filepath.Rel(l.LibraryRoot, path)
						if err != nil {
							return err
						}
						h, err := fingerprint(path)
						if err != nil {
							return err
						}
						selected[t] = DeploymentArtifact{Target: t, Source: s, Kind: kind, Fingerprint: &h}
						return nil
					})
					if err != nil {
						return DeploymentPlan{}, ioError(err)
					}
				} else {
					s, err := filepath.Rel(l.LibraryRoot, source)
					if err != nil {
						return DeploymentPlan{}, ioError(err)
					}
					a := DeploymentArtifact{Target: target, Source: s, Kind: kind}
					if meta.Mode().IsRegular() {
						h, err := fingerprint(source)
						if err != nil {
							return DeploymentPlan{}, ioError(err)
						}
						a.Fingerprint = &h
					}
					selected[target] = a
				}
				for _, d := range ancestors(filepath.Dir(target)) {
					dirs[d] = true
				}
				break
			}
		}
	}
	plan := DeploymentPlan{Artifacts: []DeploymentArtifact{}, Directories: sortedKeys(dirs)}
	for _, t := range sortedKeys(selected) {
		a := selected[t]
		if kept[t] {
			plan.Artifacts = append(plan.Artifacts, a)
			continue
		}
		if !contained(l.GameRoot, t, false) {
			return plan, collision(t)
		}
		_, err := os.Lstat(filepath.Join(l.GameRoot, t))
		if err == nil {
			owned := ownedDir(t)
			for _, parent := range ancestors(filepath.Dir(t)) {
				if owned {
					break
				}
				if old, ok := index.targets[parent]; ok {
					var e error
					owned, e = recorded(l, old)
					if e != nil {
						return plan, ioError(e)
					}
				}
			}
			if !owned {
				return plan, collision(t)
			}
		} else if !os.IsNotExist(err) {
			return plan, ioError(err)
		}
		plan.Artifacts = append(plan.Artifacts, a)
	}
	return plan, nil
}
