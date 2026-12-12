//go:build !js

package uiapp_test

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const rootBadgeModName = "Long combined mod name with many characters"

type rootLibraryBadgeBackend struct{ uiapp.Backend }

func (b rootLibraryBadgeBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	checkpoint, err := b.Backend.GetCheckpoint()
	if err == nil && checkpoint != nil && checkpoint.VersionedWorkspace.ActiveLibraryID != nil {
		workspace := &checkpoint.VersionedWorkspace
		id, version := *workspace.ActiveLibraryID, "1.3.1"
		workspace.ModsByLibraryID = map[string][]models.ModSummary{id: {
			{ID: "mod", LibraryID: id, Name: rootBadgeModName, Type: models.ModTypeBoth, Version: &version},
		}}
	}
	return checkpoint, err
}

func TestRootLibraryCombinedTypeBadgeFitsAtNarrowWidth(t *testing.T) {
	for _, width := range []int{350, 900} {
		for _, view := range []string{"list", "grid"} {
			t.Run(fmt.Sprintf("%d/%s", width, view), func(t *testing.T) {
				fixture := testkit.NewFixture(t)
				bus := uiapp.NewEventBus()
				backend := rootLibraryBadgeBackend{uiapp.NewDesktopBackend(fixture.App, bus)}
				installRootScreens(new(uiapp.Theme))
				tester := ui.NewTester(uiapp.NewRootViewWithSystemPreference(backend, bus, false), float32(width), 800)
				waitForRoot(t, tester)
				installedLibraryState.View = view
				tester.Frame()
				waitForRootText(t, tester, rootBadgeModName)

				const fullType = "Client + Server"

				title, titleOK := tester.Find(rootBadgeModName)
				version, versionOK := tester.Find("1.3.1")
				typeLabel, hasTypeLabel := tester.AccessByRole(ui.RoleText, fullType)
				toggle, hasToggle := tester.AccessByRole(ui.RoleSwitch, "Enabled: "+rootBadgeModName)
				more, hasMore := tester.AccessByRole(ui.RoleMenuButton, "More options for "+rootBadgeModName)
				if !titleOK || !versionOK || !hasTypeLabel || !hasToggle || !hasMore {
					t.Fatalf("missing title, badge, version or actions: %q; badge: %+v", tester.Texts(), typeLabel)
				}
				if typeLabel.Description != fullType {
					t.Errorf("type tooltip = %q, want %q", typeLabel.Description, fullType)
				}
				badge := typeLabel.Bounds
				if width == 350 && badge.W > 35 || width == 900 && badge.W < 60 {
					t.Errorf("badge width %v does not match compact versus full label at %d px", badge.W, width)
				}
				if title.W < 24 || badge.W < 24 || version.W < 24 ||
					title.X+title.W > badge.X || badge.X+badge.W > version.X ||
					version.X+version.W > toggle.Bounds.X || toggle.Bounds.X+toggle.Bounds.W > more.Bounds.X ||
					more.Bounds.X+more.Bounds.W > float32(width) {
					t.Fatalf("row elements clip or overlap: title=%+v badge=%+v version=%+v switch=%+v more=%+v",
						title, badge, version, toggle.Bounds, more.Bounds)
				}
			})
		}
	}
}
