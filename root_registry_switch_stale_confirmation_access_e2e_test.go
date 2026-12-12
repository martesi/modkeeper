//go:build e2e && !server

package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistrySwitchStaleAddonInspectorAccessEvidence(t *testing.T) {
	base := registrySwitchStaleAddonInspectorAccessFixture()
	if err := registrySwitchStaleAssertAddonInspector(base); err != nil {
		t.Fatalf("valid exact add-on inspector evidence rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*testing.T, []ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate exact add-on name", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleAddonName))
		}},
		{name: "duplicate exact add-on result", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, registrySwitchStaleAddonName))
		}},
		{name: "duplicate exact version label", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, "v"+registrySwitchStaleVersion))
		}},
		{name: "duplicate exact version action", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install "+registrySwitchStaleVersion))
		}},
		{name: "disabled exact version action", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install "+registrySwitchStaleVersion).Disabled = true
			return nodes
		}},
		{name: "offscreen exact version action", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install "+registrySwitchStaleVersion).Offscreen = true
			return nodes
		}},
		{name: "version row clipped by detail scroll", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleScroll, "Registry detail content").Bounds.H = 130
			return nodes
		}},
		{name: "invalid zero-width version label", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, "v"+registrySwitchStaleVersion).Bounds.W = 0
			return nodes
		}},
		{name: "invalid non-finite inspector bounds", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleComplementary, "Registry details").Bounds.X = float32(math.NaN())
			return nodes
		}},
		{name: "exact add-on name outside inspector", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleAddonName).Bounds = ui.Rect{X: 30, Y: 150, W: 320, H: 24}
			return nodes
		}},
		{name: "exact add-on detail outside inspector", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleAddonDetail).Bounds = ui.Rect{X: 30, Y: 190, W: 360, H: 24}
			return nodes
		}},
		{name: "exact version label outside its row", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, "v"+registrySwitchStaleVersion).Bounds.Y = 350
			return nodes
		}},
		{name: "exact version action outside its row", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install "+registrySwitchStaleVersion).Bounds.Y = 350
			return nodes
		}},
		{name: "exact result outside Registry results", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, registrySwitchStaleAddonName).Bounds = ui.Rect{X: 500, Y: 100, W: 300, H: 36}
			return nodes
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(t, nodes)
			if err := registrySwitchStaleAssertAddonInspector(nodes); err == nil {
				t.Fatalf("invalid inspector evidence passed validation: %+v", nodes)
			}
		})
	}
}

func TestRegistrySwitchStaleWarningAccessEvidence(t *testing.T) {
	base := registrySwitchStaleWarningAccessFixture()
	if err := registrySwitchStaleAssertWarningAccess(base); err != nil {
		t.Fatalf("valid warning and confirmation evidence rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*testing.T, []ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate warning text", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleWarning))
		}},
		{name: "duplicate Install anyway control", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, *registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install anyway"))
		}},
		{name: "disabled Install anyway control", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install anyway").Disabled = true
			return nodes
		}},
		{name: "offscreen warning", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleWarning).Offscreen = true
			return nodes
		}},
		{name: "offscreen Install anyway control", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install anyway").Offscreen = true
			return nodes
		}},
		{name: "warning overlaps detail scroll", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleScroll, "Registry detail content").Bounds.H = 520
			return nodes
		}},
		{name: "confirmation clipped by footer", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleGroup, "Compatibility warning").Bounds.H = 50
			return nodes
		}},
		{name: "invalid zero-height warning", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleWarning).Bounds.H = 0
			return nodes
		}},
		{name: "invalid infinite confirmation bounds", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install anyway").Bounds.Y = float32(math.Inf(1))
			return nodes
		}},
		{name: "warning outside inspector", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleText, registrySwitchStaleWarning).Bounds = ui.Rect{X: 30, Y: 500, W: 400, H: 32}
			return nodes
		}},
		{name: "confirmation control above warning", mutate: func(t *testing.T, nodes []ui.AccessInfo) []ui.AccessInfo {
			registrySwitchStaleTestAccessNode(t, nodes, ui.RoleButton, "Install anyway").Bounds.Y = 450
			return nodes
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(t, nodes)
			if err := registrySwitchStaleAssertWarningAccess(nodes); err == nil {
				t.Fatalf("invalid warning evidence passed validation: %+v", nodes)
			}
		})
	}
}

func registrySwitchStaleAddonInspectorAccessFixture() []ui.AccessInfo {
	return []ui.AccessInfo{
		{Role: ui.RoleComplementary, Name: "Registry details", Bounds: ui.Rect{X: 450, Y: 80, W: 720, H: 680}},
		{Role: ui.RoleScroll, Name: "Registry detail content", Bounds: ui.Rect{X: 460, Y: 90, W: 700, H: 660}},
		{Role: ui.RoleScroll, Name: "Registry results", Bounds: ui.Rect{X: 20, Y: 80, W: 400, H: 680}},
		{Role: ui.RoleText, Name: "Install " + registrySwitchStaleAddonName, Bounds: ui.Rect{X: 470, Y: 100, W: 150, H: 20}},
		{Role: ui.RoleText, Name: registrySwitchStaleAddonDetail, Bounds: ui.Rect{X: 470, Y: 130, W: 550, H: 40}},
		{Role: ui.RoleText, Name: "v" + registrySwitchStaleVersion, Bounds: ui.Rect{X: 475, Y: 245, W: 80, H: 24}},
		{Role: ui.RoleGroup, Name: locales.RegistryDetailVersionGroup(registrySwitchStaleVersion), Bounds: ui.Rect{X: 460, Y: 230, W: 690, H: 110}},
		{Role: ui.RoleButton, Name: "Install " + registrySwitchStaleVersion, Bounds: ui.Rect{X: 1060, Y: 270, W: 80, H: 36}},
		{Role: ui.RoleText, Name: registrySwitchStaleAddonName, Bounds: ui.Rect{X: 510, Y: 100, W: 320, H: 30}},
		{Role: ui.RoleButton, Name: registrySwitchStaleAddonName, Bounds: ui.Rect{X: 30, Y: 100, W: 360, H: 36}},
	}
}

func registrySwitchStaleWarningAccessFixture() []ui.AccessInfo {
	return []ui.AccessInfo{
		{Role: ui.RoleComplementary, Name: "Registry details", Bounds: ui.Rect{X: 450, Y: 80, W: 720, H: 680}},
		{Role: ui.RoleScroll, Name: "Registry detail content", Bounds: ui.Rect{X: 460, Y: 90, W: 700, H: 400}},
		{Role: ui.RoleGroup, Name: "Compatibility warning", Bounds: ui.Rect{X: 460, Y: 490, W: 700, H: 110}},
		{Role: ui.RoleText, Name: registrySwitchStaleWarning, Bounds: ui.Rect{X: 470, Y: 500, W: 400, H: 32}},
		{Role: ui.RoleButton, Name: "Install anyway", Bounds: ui.Rect{X: 470, Y: 545, W: 160, H: 36}},
		{Role: ui.RoleButton, Name: "Cancel", Bounds: ui.Rect{X: 640, Y: 545, W: 70, H: 36}},
	}
}

func registrySwitchStaleTestAccessNode(t *testing.T, nodes []ui.AccessInfo, role ui.AccessRole, name string) *ui.AccessInfo {
	t.Helper()
	for i := range nodes {
		if nodes[i].Role == role && nodes[i].Name == name {
			return &nodes[i]
		}
	}
	t.Fatalf("test access fixture has no %v %q", role, name)
	return nil
}
