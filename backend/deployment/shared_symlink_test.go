package deployment

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
)

func TestSymlinkSharedGameDataDirectoryPlanning(t *testing.T) {
	const (
		dir      = "EscapeFromTarkov_Data/Managed"
		payload  = dir + "/mod-owned.dll"
		sentinel = dir + "/game-owned.dll"
	)
	l := fixture(t)
	write(t, filepath.Join(l.GameRoot, sentinel), "owned by game")
	m := mod(t, l, "fixture", map[string]string{payload: "mod bytes"})
	plan, err := PlanWithKinds([]models.Mod{m}, l, linker.Symlink, linker.Symlink)
	must(t, err)
	if len(plan.Artifacts) != 1 || plan.Artifacts[0].Target != payload ||
		plan.Artifacts[0].Kind != linker.Symlink || plan.Artifacts[0].Fingerprint == nil {
		t.Fatalf("expected a file-level symlink plan for %s: %+v", payload, plan)
	}
	content(t, filepath.Join(l.GameRoot, sentinel), "owned by game")
	absent(t, filepath.Join(l.GameRoot, payload))
}

func TestSymlinkSharedGameDataDirectoryGuards(t *testing.T) {
	const (
		dir      = "EscapeFromTarkov_Data/Managed"
		payload  = dir + "/mod-owned.dll"
		sentinel = dir + "/game-owned.dll"
	)
	for _, tc := range []struct {
		name, errorCode string
	}{
		{"foreign file", models.FileCollision},
		{"redirected ancestor", models.FileCollision},
		{"legacy deployment", models.InvalidLibrary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := fixture(t)
			m := mod(t, l, "fixture", map[string]string{payload: "mod bytes"})
			sentinelPath := filepath.Join(l.GameRoot, sentinel)
			foreignPath := filepath.Join(l.GameRoot, payload)
			legacyPath := filepath.Join(l.LibraryRoot, legacyDeploymentFilename)
			const legacy = `created_dirs = []
[[artifacts]]
target = 'EscapeFromTarkov_Data/Managed/game-owned.dll'
source = 'mods/old/EscapeFromTarkov_Data/Managed/game-owned.dll'
kind = 'copy'
`
			if tc.name == "redirected ancestor" {
				// Redirected targets stay contained within the synthetic
				// fixture, and no real game paths participate.
				external := filepath.Join(l.GameRoot, "another-synthetic-folder")
				sentinelPath = filepath.Join(external, "game-owned.dll")
				foreignPath = filepath.Join(external, "mod-owned.dll")
				write(t, sentinelPath, "owned by game")
				link := filepath.Join(l.GameRoot, dir)
				must(t, os.MkdirAll(filepath.Dir(link), 0755))
				must(t, os.Symlink(external, link))
				t.Cleanup(func() {
					if got, err := os.Readlink(link); err != nil || got != external {
						t.Errorf("synthetic redirect changed: %q, %v", got, err)
					}
				})
			} else {
				write(t, sentinelPath, "owned by game")
			}
			if tc.name == "foreign file" {
				write(t, foreignPath, "foreign bytes")
			}
			if tc.name == "legacy deployment" {
				write(t, legacyPath, legacy)
			}
			_, err := SyncWithPolicy(context.Background(), l, []models.Mod{m}, models.DeploymentPolicy{
				TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink,
			}, nil)
			code(t, err, tc.errorCode)
			content(t, sentinelPath, "owned by game")
			if tc.name == "foreign file" {
				content(t, foreignPath, "foreign bytes")
			} else {
				absent(t, foreignPath)
			}
			if tc.name == "legacy deployment" {
				content(t, legacyPath, legacy)
			}
			absent(t, l.Paths().Deployment)
		})
	}
}
