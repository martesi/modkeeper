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

	cases := []registrySwitchStaleAccessCase{
		{"duplicate exact add-on name", ui.RoleText, registrySwitchStaleAddonName, nil},
		{"duplicate exact add-on result", ui.RoleButton, registrySwitchStaleAddonName, nil},
		{"duplicate exact version label", ui.RoleText, "v" + registrySwitchStaleVersion, nil},
		{"duplicate exact version action", ui.RoleButton, "Install " + registrySwitchStaleVersion, nil},
		{"disabled exact version action", ui.RoleButton, "Install " + registrySwitchStaleVersion, func(node *ui.AccessInfo) { node.Disabled = true }},
		{"offscreen exact version action", ui.RoleButton, "Install " + registrySwitchStaleVersion, func(node *ui.AccessInfo) { node.Offscreen = true }},
		{"version row clipped by detail scroll", ui.RoleScroll, "Registry detail content", func(node *ui.AccessInfo) { node.Bounds.H = 130 }},
		{"invalid zero-width version label", ui.RoleText, "v" + registrySwitchStaleVersion, func(node *ui.AccessInfo) { node.Bounds.W = 0 }},
		{"invalid non-finite inspector bounds", ui.RoleComplementary, "Registry details", func(node *ui.AccessInfo) { node.Bounds.X = float32(math.NaN()) }},
		{"exact add-on name outside inspector", ui.RoleText, registrySwitchStaleAddonName, func(node *ui.AccessInfo) { node.Bounds = ui.Rect{X: 30, Y: 150, W: 320, H: 24} }},
		{"exact add-on detail outside inspector", ui.RoleText, registrySwitchStaleAddonDetail, func(node *ui.AccessInfo) { node.Bounds = ui.Rect{X: 30, Y: 190, W: 360, H: 24} }},
		{"exact version label outside its row", ui.RoleText, "v" + registrySwitchStaleVersion, func(node *ui.AccessInfo) { node.Bounds.Y = 350 }},
		{"exact version action outside its row", ui.RoleButton, "Install " + registrySwitchStaleVersion, func(node *ui.AccessInfo) { node.Bounds.Y = 350 }},
		{"exact result outside Registry results", ui.RoleButton, registrySwitchStaleAddonName, func(node *ui.AccessInfo) { node.Bounds = ui.Rect{X: 500, Y: 100, W: 300, H: 36} }},
	}
	testRegistrySwitchStaleAccessCases(t, base, registrySwitchStaleAssertAddonInspector, cases)
}

func TestRegistrySwitchStaleWarningAccessEvidence(t *testing.T) {
	base := registrySwitchStaleWarningAccessFixture()
	if err := registrySwitchStaleAssertWarningAccess(base); err != nil {
		t.Fatalf("valid warning and confirmation evidence rejected: %v", err)
	}

	cases := []registrySwitchStaleAccessCase{
		{"duplicate warning text", ui.RoleText, registrySwitchStaleWarning, nil},
		{"duplicate Install anyway control", ui.RoleButton, "Install anyway", nil},
		{"disabled Install anyway control", ui.RoleButton, "Install anyway", func(node *ui.AccessInfo) { node.Disabled = true }},
		{"offscreen warning", ui.RoleText, registrySwitchStaleWarning, func(node *ui.AccessInfo) { node.Offscreen = true }},
		{"offscreen Install anyway control", ui.RoleButton, "Install anyway", func(node *ui.AccessInfo) { node.Offscreen = true }},
		{"warning overlaps detail scroll", ui.RoleScroll, "Registry detail content", func(node *ui.AccessInfo) { node.Bounds.H = 520 }},
		{"confirmation clipped by footer", ui.RoleGroup, "Compatibility warning", func(node *ui.AccessInfo) { node.Bounds.H = 50 }},
		{"invalid zero-height warning", ui.RoleText, registrySwitchStaleWarning, func(node *ui.AccessInfo) { node.Bounds.H = 0 }},
		{"invalid infinite confirmation bounds", ui.RoleButton, "Install anyway", func(node *ui.AccessInfo) { node.Bounds.Y = float32(math.Inf(1)) }},
		{"warning outside inspector", ui.RoleText, registrySwitchStaleWarning, func(node *ui.AccessInfo) { node.Bounds = ui.Rect{X: 30, Y: 500, W: 400, H: 32} }},
		{"confirmation control above warning", ui.RoleButton, "Install anyway", func(node *ui.AccessInfo) { node.Bounds.Y = 450 }},
	}
	testRegistrySwitchStaleAccessCases(t, base, registrySwitchStaleAssertWarningAccess, cases)
}

type registrySwitchStaleAccessCase struct {
	name   string
	role   ui.AccessRole
	label  string
	mutate func(*ui.AccessInfo) // nil duplicates the matching node.
}

func testRegistrySwitchStaleAccessCases(t *testing.T, base []ui.AccessInfo, validate func([]ui.AccessInfo) error, cases []registrySwitchStaleAccessCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			node := registrySwitchStaleTestAccessNode(t, nodes, tc.role, tc.label)
			if tc.mutate == nil {
				nodes = append(nodes, *node)
			} else {
				tc.mutate(node)
			}
			if err := validate(nodes); err == nil {
				t.Fatalf("invalid evidence passed validation: %+v", nodes)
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
