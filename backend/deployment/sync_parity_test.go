package deployment

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
)

func TestPublicPlanAndSyncUseMatchingLegacyTargetRules(t *testing.T) {
	for _, tc := range []struct {
		name         string
		plan         func(Layout, []models.Mod) error
		sync         func(Layout, []models.Mod) error
		wantError    bool
		caseDistinct bool
	}{
		{
			name: "copy-first defaults to Windows",
			plan: func(l Layout, mods []models.Mod) error {
				_, err := Plan(mods, l)
				return err
			},
			sync: func(l Layout, mods []models.Mod) error {
				_, err := Sync(context.Background(), l, mods, nil)
				return err
			},
			wantError: true,
		},
		{
			name: "explicit Copy defaults to Linux",
			plan: func(l Layout, mods []models.Mod) error {
				_, err := PlanWithMethod(mods, l, models.DeploymentMethodCopy)
				return err
			},
			sync: func(l Layout, mods []models.Mod) error {
				_, err := SyncWithMethod(context.Background(), l, mods, models.DeploymentMethodCopy, nil)
				return err
			},
			wantError:    runtime.GOOS == "windows",
			caseDistinct: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t)
			if tc.caseDistinct && !tc.wantError && (fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) || fixtureFilesystemCaseInsensitive(t, l.GameRoot)) {
				t.Skip("case-distinct source-claim fixture requires case-sensitive source and game filesystems")
			}
			mods := []models.Mod{
				mod(t, l, "upper", map[string]string{"BepInEx/plugins/Shared/a.dll": "a"}),
				mod(t, l, "lower", map[string]string{"BepInEx/plugins/shared/b.dll": "b"}),
			}
			planErr := tc.plan(l, mods)
			syncErr := tc.sync(l, mods)
			if tc.wantError {
				code(t, planErr, models.FileCollision)
				code(t, syncErr, models.FileCollision)
				return
			}
			if planErr != nil || syncErr != nil {
				t.Fatalf("Plan error = %v, Sync error = %v; want both to accept Linux case-distinct paths", planErr, syncErr)
			}
		})
	}
}

func TestSyncConflictPreservesAuthenticatedOwnedDirectoryLinkAndState(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux symlink fixture")
	}
	l := fixture(t)
	if fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) {
		t.Skip("source-claim fixture requires distinct case-variant source paths")
	}
	owner := mod(t, l, "owner", map[string]string{"SPT/user/mods/Shared/owned": "owned"})
	policy := models.DeploymentPolicy{TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink}
	if _, err := SyncWithPolicy(context.Background(), l, []models.Mod{owner}, policy, nil); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(l.GameRoot, "SPT/user/mods/Shared")
	linkBefore, err := os.Readlink(target)
	must(t, err)
	stateBefore, err := os.ReadFile(l.Paths().Deployment)
	must(t, err)
	sentinel := filepath.Join(l.GameRoot, "unrelated-sentinel")
	write(t, sentinel, "keep")
	// Exact-path ownership remains protected; the independent case-only source
	// prefix collision exercises source claims, not destination alias scanning.
	other := mod(t, l, "other", map[string]string{
		"SPT/user/mods/Shared/foreign": "foreign",
		"BepInEx/plugins/Case/a.dll":   "a",
		"BepInEx/plugins/case/b.dll":   "b",
	})

	_, err = SyncWithPolicy(context.Background(), l, []models.Mod{owner, other}, policy, nil)
	code(t, err, models.FileCollision)
	linkAfter, err := os.Readlink(target)
	must(t, err)
	if linkAfter != linkBefore {
		t.Fatalf("owned directory link changed: before %q, after %q", linkBefore, linkAfter)
	}
	stateAfter, err := os.ReadFile(l.Paths().Deployment)
	must(t, err)
	if string(stateAfter) != string(stateBefore) {
		t.Fatal("conflicting Sync changed deployment state")
	}
	content(t, filepath.Join(target, "owned"), "owned")
	content(t, sentinel, "keep")
}

func TestSyncSourceClaimConflictPreservesExactPathLinks(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux symlink fixture")
	}
	for _, tc := range []struct {
		name     string
		dangling bool
	}{
		{name: "foreign"},
		{name: "replaced"},
		{name: "dangling", dangling: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t)
			if fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) || fixtureFilesystemCaseInsensitive(t, l.GameRoot) {
				t.Skip("source-claim fixture requires case-sensitive source and game filesystems")
			}
			link := filepath.Join(l.GameRoot, "BepInEx/plugins/case")
			outside := filepath.Join(t.TempDir(), "foreign")
			if !tc.dangling {
				if err := os.MkdirAll(outside, 0755); err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(outside, "sentinel"), "keep")
			}
			linkTarget := outside
			if tc.dangling {
				linkTarget = filepath.Join(t.TempDir(), "missing")
			}
			if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
				t.Fatal(err)
			}
			if tc.name == "replaced" {
				previous := mod(t, l, "previous", map[string]string{"BepInEx/plugins/case/old.dll": "owned"})
				if _, err := SyncWithPolicy(context.Background(), l, []models.Mod{previous}, models.DeploymentPolicy{TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink}, nil); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
			}
			candidate := mod(t, l, "candidate", map[string]string{
				"BepInEx/plugins/case/file.dll":  "payload",
				"BepInEx/plugins/Case/other.dll": "other",
			})
			if err := os.Symlink(linkTarget, link); err != nil {
				t.Fatal(err)
			}
			stateBefore, err := os.ReadFile(l.Paths().Deployment)
			if tc.name != "replaced" && !os.IsNotExist(err) {
				t.Fatalf("unexpected deployment state before Sync: %v", err)
			}
			sentinel := filepath.Join(l.GameRoot, "sentinel")
			write(t, sentinel, "unchanged")

			_, err = SyncWithPolicy(context.Background(), l, []models.Mod{candidate}, models.DeploymentPolicy{TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodCopy}, nil)
			code(t, err, models.FileCollision)
			gotLink, err := os.Readlink(link)
			must(t, err)
			if gotLink != linkTarget {
				t.Fatalf("alias link changed: got %q, want %q", gotLink, linkTarget)
			}
			content(t, sentinel, "unchanged")
			stateAfter, err := os.ReadFile(l.Paths().Deployment)
			if tc.name == "replaced" {
				if err != nil || string(stateAfter) != string(stateBefore) {
					t.Fatalf("replaced-link conflict changed deployment state: before=%q after=%q err=%v", stateBefore, stateAfter, err)
				}
			} else if !os.IsNotExist(err) || string(stateAfter) != string(stateBefore) {
				t.Fatalf("deployment state changed: before=%q after=%q err=%v", stateBefore, stateAfter, err)
			}
			if !tc.dangling {
				content(t, filepath.Join(outside, "sentinel"), "keep")
			}
		})
	}
}

func TestSyncMixedSameAndCrossModClaimsFailBeforeMutation(t *testing.T) {
	l := fixture(t)
	if fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) || fixtureFilesystemCaseInsensitive(t, l.GameRoot) {
		t.Skip("mixed source-claim fixture requires case-sensitive source and game filesystems")
	}
	one := mod(t, l, "one", map[string]string{
		"BepInEx/plugins/Shared/a.dll": "a",
		"BepInEx/plugins/shared/b.dll": "b",
	})
	two := mod(t, l, "two", map[string]string{"BepInEx/plugins/SHARED/c.dll": "c"})
	sentinel := filepath.Join(l.GameRoot, "mutation-sentinel")
	write(t, sentinel, "unchanged")

	_, err := Sync(context.Background(), l, []models.Mod{one, two}, nil)
	code(t, err, models.FileCollision)
	content(t, sentinel, "unchanged")
	if _, err := os.Lstat(filepath.Join(l.GameRoot, "BepInEx")); !os.IsNotExist(err) {
		t.Fatalf("mixed conflicting claims mutated game tree: %v", err)
	}
	if _, err := os.Lstat(l.Paths().SyncIntent); !os.IsNotExist(err) {
		t.Fatalf("conflicting plan wrote a Sync journal: %v", err)
	}
}

func TestInterruptedAuthenticatedSyncRecoversBeforeClaimConflict(t *testing.T) {
	l := fixture(t)
	if fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) {
		t.Skip("source-claim fixture requires distinct case-variant source paths")
	}
	owner := mod(t, l, "a", map[string]string{"BepInEx/plugins/Case/a.dll": "payload"})
	killSyncChildAt(t, l, "pre-publication")
	stateBefore, err := os.ReadFile(l.Paths().Deployment)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	other := mod(t, l, "other", map[string]string{"BepInEx/plugins/case/b.dll": "other"})
	_, conflictErr := Sync(context.Background(), l, []models.Mod{owner, other}, nil)
	code(t, conflictErr, models.FileCollision)
	if err := CheckNoPendingSync(l); err != nil {
		t.Fatalf("authenticated interrupted Sync was not recovered before claim conflict: %v", err)
	}
	records, err := readSyncIntentRecords(l.Paths().SyncIntent)
	must(t, err)
	completed, err := syncJournalCompletionState(records)
	must(t, err)
	if len(completed) != 1 {
		t.Fatalf("recovered journal transactions = %v, want one completed transaction", completed)
	}
	for _, done := range completed {
		if !done {
			t.Fatal("recovery left the authenticated transaction incomplete")
		}
	}
	stateAfter, err := os.ReadFile(l.Paths().Deployment)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if string(stateAfter) != string(stateBefore) {
		t.Fatal("recovery before conflict changed persisted deployment state")
	}
	if _, err := os.Lstat(filepath.Join(l.GameRoot, "BepInEx/plugins/Case/a.dll")); !os.IsNotExist(err) {
		t.Fatalf("pre-publication interruption published destination payload: %v", err)
	}
}

func TestSyncSPTRuntimeMappingWithCopyAndLinkMethods(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux symlink fixture")
	}
	for _, tc := range []struct {
		method models.DeploymentMethod
		kind   linker.ArtifactKind
	}{
		{method: models.DeploymentMethodCopy, kind: linker.Copy},
		{method: models.DeploymentMethodLink, kind: linker.Symlink},
	} {
		for _, packageRoot := range []string{"SPT", "SPT_Runtime"} {
			t.Run(string(tc.method)+"/"+packageRoot, func(t *testing.T) {
				l := fixture(t)
				l.Rules.ServerExe = filepath.Join("SPT_Runtime", "SPT.Server.exe")
				l.Rules.ServerMods = filepath.Join("SPT_Runtime", "user", "mods")
				m := mod(t, l, "mapped", map[string]string{filepath.Join(packageRoot, "user", "mods", "A", "file"): "payload"})
				if _, err := SyncWithMethod(context.Background(), l, []models.Mod{m}, tc.method, nil); err != nil {
					t.Fatal(err)
				}
				mapped := filepath.Join(l.GameRoot, "SPT_Runtime/user/mods/A/file")
				content(t, mapped, "payload")
				absent(t, filepath.Join(l.GameRoot, "SPT/user/mods/A/file"))
				state, err := LoadState(l)
				must(t, err)
				if len(state.Artifacts) != 1 || state.Artifacts[0].Kind != tc.kind {
					t.Fatalf("mapped deployment state = %+v, want kind %q", state.Artifacts, tc.kind)
				}
				if source := state.Artifacts[0].Source; !strings.HasPrefix(source, filepath.Join("mods", "mapped", packageRoot)+string(filepath.Separator)) {
					t.Fatalf("deployment state lost the original package root: %s", source)
				}
			})
		}
	}
}

func TestSyncSPTRuntimeMappingAttributesCasePrefixAliases(t *testing.T) {
	l := fixture(t)
	if fixtureFilesystemCaseInsensitive(t, l.Paths().Mods) || fixtureFilesystemCaseInsensitive(t, l.GameRoot) {
		t.Skip("mapped source-claim fixture requires case-sensitive source and game filesystems")
	}
	l.Rules.ServerExe = filepath.Join("SPT_Runtime", "SPT.Server.exe")
	l.Rules.ServerMods = filepath.Join("SPT_Runtime", "user", "mods")
	upper := mod(t, l, "upper", map[string]string{"SPT/user/mods/Case/a.dll": "a"})
	lower := mod(t, l, "lower", map[string]string{"SPT_Runtime/user/mods/case/b.dll": "b"})
	independent := mod(t, l, "independent", map[string]string{"BepInEx/plugins/Independent/c.dll": "c"})
	report, err := SyncWithPolicy(context.Background(), l, []models.Mod{lower, independent, upper}, models.DeploymentPolicy{
		TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodCopy,
	}, nil)
	if err != nil {
		t.Fatalf("Sync() error = %v, want mapped partial conflict report", err)
	}
	if len(report.Failures) != 2 || report.Failures[0].ModID != "lower" || report.Failures[1].ModID != "upper" || report.Deployed != 1 {
		t.Fatalf("report = %+v, want both mapped alias owners failed and independent deployed", report)
	}
	absent(t, filepath.Join(l.GameRoot, "SPT_Runtime/user/mods/Case"))
	content(t, filepath.Join(l.GameRoot, "BepInEx/plugins/Independent/c.dll"), "c")
	state, err := LoadState(l)
	must(t, err)
	if len(state.Artifacts) != 1 || state.Artifacts[0].Source != filepath.Join("mods", "independent", "BepInEx", "plugins", "Independent", "c.dll") {
		t.Fatalf("deployment state = %+v, want only independent artifact", state.Artifacts)
	}
}
