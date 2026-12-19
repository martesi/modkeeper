package screens

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryInspectorCloseBoundsAfterOpening(t *testing.T) {
	const name = "Fixture mod"
	list := &registryBackend{search: func(string, uint32, uint32, uint32) (*models.ForgeSearchResponse, error) {
		return responseWithMod(name), nil
	}}
	state := registryState(list)
	state.Backend = &registryInspectorBackend{
		registryBackend: list,
		detail: func(kind string, id uint32) (*models.ForgeDetail, error) {
			return &models.ForgeDetail{Kind: models.ForgeKind(kind), ID: id, Name: name}, nil
		},
		versions: func(kind string, id, _ uint32) (*models.ForgeVersionsPage, error) {
			return &models.ForgeVersionsPage{Kind: models.ForgeKind(kind), ItemID: id}, nil
		},
	}
	tester := ui.NewTester(func() { registryPageForTest(state) }, 800, 600)
	waitForText(t, tester, name)
	closeLabel := locales.RegistryDetailClose()
	for cycle := range 2 {
		if _, found := tester.AccessByRole(ui.RoleButton, closeLabel); found {
			t.Fatalf("cycle %d: stale close button after dismissing inspector", cycle)
		}
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
		waitForText(t, tester, closeLabel)
		closeButton, found := tester.AccessByRole(ui.RoleButton, closeLabel)
		if !found || closeButton.Bounds.W <= 0 || closeButton.Bounds.H <= 0 {
			t.Fatalf("cycle %d: inspector close button has no bounds: %+v", cycle, closeButton)
		}
		if err := tester.Click(closeLabel); err != nil {
			t.Fatal(err)
		}
	}
}
