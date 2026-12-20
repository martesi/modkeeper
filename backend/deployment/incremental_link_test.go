package deployment

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
)

func TestIncrementalLinkSyncAfterRestartAndExplicitPurge(t *testing.T) {
	l := fixture(t)
	const base = "BepInEx/plugins/Shared"
	const rel = base + "/fixture.dll"
	const gameFile = base + "/user.dll"
	write(t, filepath.Join(l.GameRoot, gameFile), "keep")
	m := mod(t, l, "fixture", map[string]string{rel: "installed"})
	ctx := context.Background()
	syncLink := func(mods ...models.Mod) {
		t.Helper()
		_, err := SyncWithMethod(ctx, l, mods, models.DeploymentMethodLink, nil)
		must(t, err)
	}
	syncLink(m)
	target := filepath.Join(l.GameRoot, rel)
	first, err := os.Lstat(target)
	must(t, err)
	if first.Mode()&os.ModeSymlink == 0 {
		t.Skip("fixture requires symlink support")
	}
	before, err := os.ReadFile(l.Paths().Deployment)
	must(t, err)
	journals, err := syncIntentJournalPaths(l)
	must(t, err)
	if len(journals) == 0 {
		t.Fatal("initial publication did not write an intent")
	}
	journalBefore, err := os.ReadFile(journals[0])
	must(t, err)

	// Updating the payload through the existing library path must not rehash
	// its bytes into a different deployment record or recreate the symlink.
	source := filepath.Join(l.Paths().Mods, m.ID, rel)
	write(t, source, "new payload at same path")
	must(t, ReleaseLibraryPins(l))
	syncLink(m)
	second, err := os.Lstat(target)
	must(t, err)
	if !os.SameFile(first, second) {
		t.Fatal("unchanged Sync recreated a healthy tracked link")
	}
	after, err := os.ReadFile(l.Paths().Deployment)
	must(t, err)
	journalAfter, err := os.ReadFile(journals[0])
	must(t, err)
	if !bytes.Equal(before, after) || !bytes.Equal(journalBefore, journalAfter) {
		t.Fatal("unchanged Sync rewrote ownership or journal state")
	}

	next := mod(t, l, "new", map[string]string{base + "/next.dll": "next"})
	syncLink(m, next)
	second, err = os.Lstat(target)
	must(t, err)
	if !os.SameFile(first, second) {
		t.Fatal("deploying another mod recreated an unchanged tracked link")
	}
	content(t, filepath.Join(l.GameRoot, base+"/next.dll"), "next")

	must(t, ReleaseLibraryPins(l))
	must(t, PurgeDeployment(l))
	absent(t, target)
	absent(t, filepath.Join(l.GameRoot, base+"/next.dll"))
	content(t, filepath.Join(l.GameRoot, gameFile), "keep")
	content(t, source, "new payload at same path")
	syncLink(m, next)
	content(t, target, "new payload at same path")
}

func TestSyncLeavesUnchangedMissingOrReplacedRecordedLinksForRepair(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		name := "missing"
		if replaced {
			name = "foreign replacement"
		}
		t.Run(name, func(t *testing.T) {
			l := fixture(t)
			const rel = "BepInEx/plugins/Shared/file"
			m := mod(t, l, "fixture", map[string]string{rel: "original"})
			guard := filepath.Join(l.GameRoot, "BepInEx/plugins/Shared/user")
			write(t, guard, "keep")
			ctx := context.Background()
			_, err := SyncWithMethod(ctx, l, []models.Mod{m}, models.DeploymentMethodLink, nil)
			must(t, err)
			state, err := LoadState(l)
			must(t, err)
			if len(state.Artifacts) != 1 || state.Artifacts[0].Kind != linker.Symlink {
				t.Skip("fixture requires symlink support")
			}
			target := filepath.Join(l.GameRoot, rel)
			must(t, os.Remove(target))
			if replaced {
				write(t, target, "foreign")
			}
			_, err = SyncWithMethod(ctx, l, []models.Mod{m}, models.DeploymentMethodLink, nil)
			must(t, err)
			if replaced {
				content(t, target, "foreign")
				m.Enabled = false
				_, err = SyncWithMethod(ctx, l, []models.Mod{m}, models.DeploymentMethodLink, nil)
				code(t, err, models.FileCollision)
				code(t, PurgeDeployment(l), models.FileCollision)
				content(t, target, "foreign")
			} else {
				absent(t, target)
				must(t, PurgeDeployment(l))
				_, err = SyncWithMethod(ctx, l, []models.Mod{m}, models.DeploymentMethodLink, nil)
				must(t, err)
				content(t, target, "original")
			}
			content(t, guard, "keep")
		})
	}
}

func TestLinkSyncProbesOnceForMultipleMods(t *testing.T) {
	l := fixture(t)
	a := mod(t, l, "a", map[string]string{"BepInEx/plugins/a/file": "a"})
	b := mod(t, l, "b", map[string]string{"BepInEx/plugins/b/file": "b"})
	policy := models.DeploymentPolicy{TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink}
	probes := 0
	report, err := syncWithPolicy(context.Background(), l, []models.Mod{a, b}, policy, nil, func(layout Layout) (linker.Capabilities, error) {
		probes++
		return probeLinkConsumer(layout)
	})
	must(t, err)
	if probes != 1 || report.Deployed != 2 {
		t.Fatalf("Sync used %d probes, result %+v; want one probe and two deployments", probes, report)
	}
}

func TestMixedLinkSyncLeavesMissingRecordedParentForExplicitRebuild(t *testing.T) {
	l := fixture(t)
	const root = "BepInEx/plugins/Shared"
	const file = root + "/first.dll"
	write(t, filepath.Join(l.GameRoot, root, "local.ini"), "synthetic local settings")
	m := mod(t, l, "first", map[string]string{file: "first"})
	ctx := context.Background()
	_, err := SyncWithMethod(ctx, l, []models.Mod{m}, models.DeploymentMethodLink, nil)
	must(t, err)
	state, err := LoadState(l)
	must(t, err)
	if len(state.Artifacts) != 1 || state.Artifacts[0].Target != file || state.Artifacts[0].Kind != linker.Symlink {
		t.Skip("fixture requires deployment as a file symlink within an existing real parent")
	}

	must(t, ReleaseLibraryPins(l))
	must(t, os.RemoveAll(filepath.Join(l.GameRoot, root)))
	const other = "BepInEx/plugins/Independent/other.dll"
	next := mod(t, l, "next", map[string]string{other: "other"})
	_, err = SyncWithMethod(ctx, l, []models.Mod{m, next}, models.DeploymentMethodLink, nil)
	must(t, err)
	absent(t, filepath.Join(l.GameRoot, root))
	content(t, filepath.Join(l.GameRoot, other), "other")

	must(t, PurgeDeployment(l))
	_, err = SyncWithMethod(ctx, l, []models.Mod{m, next}, models.DeploymentMethodLink, nil)
	must(t, err)
	content(t, filepath.Join(l.GameRoot, file), "first")
}
