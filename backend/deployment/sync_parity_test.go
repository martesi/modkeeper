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
	owner := mod(t, l, "owner", map[string]string{"SPT/user/mods/Shared/file": "owned"})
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
	other := mod(t, l, "other", map[string]string{"SPT/user/mods/Shared/file": "foreign"})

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
	content(t, filepath.Join(target, "file"), "owned")
	content(t, sentinel, "keep")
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
	owner := mod(t, l, "owner", map[string]string{"BepInEx/plugins/a.dll": "payload"})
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
	other := mod(t, l, "other", map[string]string{"BepInEx/plugins/a.dll": "other"})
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
	content(t, filepath.Join(l.GameRoot, "BepInEx/plugins/a.dll"), "payload")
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
