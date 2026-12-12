//go:build !js

package uiapp_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/screens"
)

// TestRegistryInspectorSectionSpacing checks the inspector's section rhythm
// for the Beta Visual Addon fixture. Absolute coordinates are deliberately not
// asserted: tester text is measured with different font metrics than the
// browser DOM. The structural gap between sections is the parity contract.
func TestRegistryInspectorSectionSpacing(t *testing.T) {
	root := t.TempDir()
	// Use fresh defaults. A developer's config file is not test fixture data.
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(root, "runtime"))
	app := backend.NewApp()
	if err := app.InitErr; err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(root, "game")
	for name, contents := range map[string]string{
		filepath.Join("SPT", "SPT.Server.exe"):                       "fixture",
		filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
		"EscapeFromTarkov.exe":                                       "fixture",
	} {
		file := filepath.Join(game, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	workspace, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: game})
	if err != nil {
		t.Fatal(err)
	}
	if workspace == nil || len(workspace.Libraries) == 0 || workspace.Libraries[0].Summary == nil {
		t.Fatal("CreateLibrary returned no fixture library")
	}
	if _, err := app.ActivateLibrary(models.ActivateLibraryInput{LibraryID: workspace.Libraries[0].Summary.ID}); err != nil {
		t.Fatal(err)
	}
	bus := uiapp.NewEventBus()
	b := uiapp.NewDesktopBackend(app, bus)

	no := false
	one := uint32(1)
	constraint := "*"
	detailURL := "http://127.0.0.1:9099/api/v0/addon/201"
	versionDescription := "Synthetic version"
	spt := "4.0.11"
	guid := "com.example.visual.alpha"
	var registry *screens.RegistryState
	uiapp.RegisterRootScreens(func(bb uiapp.Backend, bus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		registry = &screens.RegistryState{
			Backend: bb,
			Results: &models.ForgeSearchResponse{SPTVersion: spt},
			Detail: &models.ForgeDetail{
				Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon",
				FikaCompatibility: &no, IsDetached: &no, DetailURL: &detailURL,
				Parent:               &models.ForgeAddonParent{ID: 101, GUID: guid, Name: "Alpha Visual Mod"},
				ModVersionConstraint: &constraint,
			},
			Versions: &models.ForgeVersionsPage{
				Kind: models.ForgeKindAddon, ItemID: 201,
				Versions: []models.ForgeVersion{{
					Kind: models.ForgeKindAddon, ItemID: 201, ID: 501,
					Version: "1.0.0", Description: &versionDescription, ContentLength: 1024,
					SPTVersionConstraint: &spt,
				}},
				Pagination: models.ForgePageInfo{LastPage: &one},
			},
			SelectedItem: &models.ForgeSearchItem{
				Kind: models.ForgeKindAddon, ID: 201, Name: "Beta Visual Addon",
				IsDetached: &no, ParentModID: &one, ParentModGUID: &guid,
				ModVersionConstraint: &constraint,
			},
		}
		registry.OnManageLibraries = manage
		return uiapp.RootScreens{
			Registry: func(c *ui.Context, theme uiapp.Theme) { registry.Theme = theme; screens.RegistryView(c, registry) },
		}
	})

	const sectionGap = float32(20) // five shared four-pixel steps
	for _, size := range []struct {
		tag  string
		w, h int
	}{{"1200", 1200, 800}, {"560", 560, 600}} {
		tester := ui.NewTester(uiapp.NewRootView(b, bus), size.w, size.h)
		for i := 0; i < 1000; i++ {
			if tester.HasText("List view") {
				break
			}
			tester.Frame()
			time.Sleep(time.Millisecond)
		}
		if err := tester.Click("Registry"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 1000; i++ {
			if tester.HasText(locales.RegistryA11yDetailContent()) {
				break
			}
			tester.Frame()
			time.Sleep(time.Millisecond)
		}
		tester.Frame()

		rect := func(name string) ui.Rect {
			r, ok := tester.Find(name)
			if !ok {
				t.Fatalf("%s: inspector label %q missing: %q", size.tag, name, tester.Texts())
			}
			return r
		}
		parent, match, archive := rect(locales.RegistryDetailParentRequirements()), rect(locales.RegistryDetailMatchHeader()), rect(locales.RegistryDetailArchiveSafetyTitle())
		versions, row := rect(locales.RegistryDetailVersionsGroup()), rect(locales.RegistryDetailVersionGroup("1.0.0"))

		for _, gap := range []struct {
			name string
			from ui.Rect
			to   ui.Rect
		}{
			{"parent to match", parent, match},
			{"match to archive", match, archive},
		} {
			if got := gap.to.Y - (gap.from.Y + gap.from.H); got != sectionGap {
				t.Errorf("%s %s gap = %g, want %g", size.tag, gap.name, got, sectionGap)
			}
		}
		// Off-screen rects keep their Y but report zero height at 560; the
		// section gap itself is still measurable at 1200.
		if size.tag == "1200" {
			if got := versions.Y - (archive.Y + archive.H); got != sectionGap {
				t.Errorf("%s archive to versions gap = %g, want %g", size.tag, got, sectionGap)
			}
		}
		// Version rows stay inside the versions section's eight-pixel rhythm
		// instead of inheriting the wider section gap. Below the fold the
		// tester reports zero-sized rects, so check this only at 1200.
		if size.tag == "1200" {
			if got := row.Y - versions.Y; got >= 2*sectionGap+versions.H {
				t.Errorf("%s versions heading to first row = %g, want less than %g", size.tag, got, 2*sectionGap+versions.H)
			}
		}
		// Everything remains present and reachable in the scroll area at 560,
		// where the versions section starts below the fold.
		if row.Y <= 0 {
			t.Errorf("%s version row is not reachable", size.tag)
		}
	}
}
