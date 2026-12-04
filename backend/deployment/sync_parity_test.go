package deployment

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
)

func TestPublicPlanAndSyncUseMatchingLegacyTargetRules(t *testing.T) {
	for _, tc := range []struct {
		name      string
		plan      func(Layout, []models.Mod) error
		sync      func(Layout, []models.Mod) error
		wantError bool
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
			wantError: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t)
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
	owner := mod(t, l, "owner", map[string]string{"SPT/user/mods/Shared/owned": "owned"})
	if _, err := SyncWithMethod(context.Background(), l, []models.Mod{owner}, models.DeploymentMethodLink, nil); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(l.GameRoot, "SPT/user/mods/Shared")
	linkBefore, err := os.Readlink(target)
	must(t, err)
	stateBefore, err := os.ReadFile(l.Paths().Deployment)
	must(t, err)
	sentinel := filepath.Join(l.GameRoot, "unrelated-sentinel")
	write(t, sentinel, "keep")
	other := mod(t, l, "other", map[string]string{"SPT/user/mods/shared/foreign": "foreign"})

	_, err = SyncWithMethod(context.Background(), l, []models.Mod{owner, other}, models.DeploymentMethodLink, nil)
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

func TestSyncCaseAliasGuardPreservesForeignAndDanglingDirectoryLinks(t *testing.T) {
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
			alias := filepath.Join(l.GameRoot, "BepInEx/plugins/case")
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
			if err := os.MkdirAll(filepath.Dir(alias), 0755); err != nil {
				t.Fatal(err)
			}
			if tc.name == "replaced" {
				previous := mod(t, l, "previous", map[string]string{"BepInEx/plugins/case/old.dll": "owned"})
				if _, err := SyncWithMethod(context.Background(), l, []models.Mod{previous}, models.DeploymentMethodLink, nil); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(alias); err != nil {
					t.Fatal(err)
				}
			}
			candidate := mod(t, l, "case", map[string]string{"BepInEx/plugins/Case/file.dll": "payload"})
			if err := os.Symlink(linkTarget, alias); err != nil {
				t.Fatal(err)
			}
			stateBefore, err := os.ReadFile(l.Paths().Deployment)
			if tc.name != "replaced" && !os.IsNotExist(err) {
				t.Fatalf("unexpected deployment state before Sync: %v", err)
			}
			sentinel := filepath.Join(l.GameRoot, "sentinel")
			write(t, sentinel, "unchanged")

			_, err = SyncWithPolicy(context.Background(), l, []models.Mod{candidate}, models.DeploymentPolicy{
				TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodCopy,
			}, nil)
			code(t, err, models.FileCollision)
			gotLink, err := os.Readlink(alias)
			must(t, err)
			if gotLink != linkTarget {
				t.Fatalf("alias link changed: got %q, want %q", gotLink, linkTarget)
			}
			content(t, sentinel, "unchanged")
			if _, err := os.Lstat(filepath.Join(l.GameRoot, "BepInEx/plugins/Case")); !os.IsNotExist(err) {
				t.Fatalf("Sync published through a case alias: %v", err)
			}
			stateAfter, err := os.ReadFile(l.Paths().Deployment)
			if !os.IsNotExist(err) || string(stateAfter) != string(stateBefore) {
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
	owner := mod(t, l, "owner", map[string]string{"BepInEx/plugins/Case/a.dll": "payload"})
	_, err := syncWithHooks(context.Background(), l, []models.Mod{owner}, nil, nil, func(boundary string) error {
		if boundary == "pre-publication" {
			return os.ErrProcessDone
		}
		return nil
	})
	if err == nil {
		t.Fatal("injected interrupted Sync unexpectedly succeeded")
	}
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
	content(t, filepath.Join(l.GameRoot, "BepInEx/plugins/Case/a.dll"), "payload")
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
		t.Run(string(tc.method), func(t *testing.T) {
			l := fixture(t)
			l.Rules.ServerExe = filepath.Join("SPT_Runtime", "SPT.Server.exe")
			l.Rules.ServerMods = filepath.Join("SPT_Runtime", "user", "mods")
			m := mod(t, l, "mapped", map[string]string{"SPT/user/mods/A/file": "payload"})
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
		})
	}
}

func TestSyncSPTRuntimeMappingAttributesCasePrefixAliases(t *testing.T) {
	l := fixture(t)
	l.Rules.ServerExe = filepath.Join("SPT_Runtime", "SPT.Server.exe")
	l.Rules.ServerMods = filepath.Join("SPT_Runtime", "user", "mods")
	upper := mod(t, l, "upper", map[string]string{"SPT/user/mods/Case/a.dll": "a"})
	lower := mod(t, l, "lower", map[string]string{"SPT/user/mods/case/b.dll": "b"})
	independent := mod(t, l, "independent", map[string]string{"BepInEx/plugins/Independent/c.dll": "c"})
	report, err := Sync(context.Background(), l, []models.Mod{lower, independent, upper}, nil)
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
