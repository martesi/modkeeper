package deployment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
)

func TestExplicitLinkProbeFailureDoesNotCopyOrMutateDeployment(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{name: "no link support", code: models.ParseError},
		{name: "consumer error", err: errors.New("consumer read failed"), code: models.IOError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t)
			m := mod(t, l, "enabled", map[string]string{"SPT/user/mods/Sentinel/file.txt": "original"})
			_, err := Sync(context.Background(), l, []models.Mod{m}, nil)
			must(t, err)
			target := filepath.Join(l.GameRoot, "SPT/user/mods/Sentinel/file.txt")
			before, err := os.ReadFile(l.Paths().Deployment)
			must(t, err)
			_, err = syncWithPolicy(context.Background(), l, []models.Mod{m}, models.DeploymentPolicy{
				TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodLink,
			}, nil, func(Layout) (linker.Capabilities, error) { return linker.Capabilities{}, tc.err })
			code(t, err, tc.code)
			after, err := os.ReadFile(l.Paths().Deployment)
			must(t, err)
			if string(before) != string(after) {
				t.Fatal("deployment state changed after Link probe failure")
			}
			content(t, target, "original")
		})
	}
}

func TestExplicitLinkPublishesHardlinkWhenProbeFindsNoSymlinkSupport(t *testing.T) {
	l := fixture(t)
	const rel = "SPT/user/mods/Sentinel/file.txt"
	m := mod(t, l, "enabled", map[string]string{rel: "payload"})
	policy := models.DeploymentPolicy{TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink}
	syncHardlink := func() {
		t.Helper()
		_, err := syncWithPolicy(context.Background(), l, []models.Mod{m}, policy, nil, func(Layout) (linker.Capabilities, error) {
			return linker.Capabilities{File: linker.Hardlink}, nil
		})
		must(t, err)
	}
	syncHardlink()
	state, err := LoadState(l)
	must(t, err)
	if len(state.Artifacts) != 1 || state.Artifacts[0].Kind != linker.Hardlink {
		t.Fatalf("Link recorded %+v, want one hardlink", state.Artifacts)
	}
	sourcePath := filepath.Join(l.Paths().Mods, m.ID, rel)
	targetPath := filepath.Join(l.GameRoot, rel)
	source, err := os.Stat(sourcePath)
	must(t, err)
	target, err := os.Lstat(targetPath)
	must(t, err)
	if !os.SameFile(source, target) || target.Mode()&os.ModeSymlink != 0 {
		t.Fatal("fallback did not hardlink the actual file")
	}

	must(t, ReleaseLibraryPins(l))
	syncHardlink()
	again, err := os.Lstat(targetPath)
	must(t, err)
	if !os.SameFile(target, again) {
		t.Fatal("unchanged Sync recreated a verified hardlink")
	}

	must(t, ReleaseLibraryPins(l))
	must(t, os.Remove(sourcePath))
	write(t, sourcePath, "payload") // Same bytes but a different file object.
	syncHardlink()
	source, err = os.Stat(sourcePath)
	must(t, err)
	target, err = os.Lstat(targetPath)
	must(t, err)
	if !os.SameFile(source, target) {
		t.Fatal("changed source identity did not refresh the hardlink")
	}
}
