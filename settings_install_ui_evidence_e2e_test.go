//go:build e2e && !server

package main

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func validateSettingsInstallRenderedModAccess(nodes []ui.AccessInfo, modID, modName string, viewport ui.Rect) error {
	list, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleScroll, "Mod list")
	if err != nil {
		return err
	}
	card, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleGroup, "library.card."+modID)
	if err != nil {
		return err
	}
	name, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleText, modName)
	if err != nil {
		return err
	}
	switchControl, err := uniqueSettingsInstallAccessNode(nodes, ui.RoleSwitch, "Enabled: "+modName)
	if err != nil {
		return err
	}
	if switchControl.Checked || switchControl.Mixed {
		return fmt.Errorf("installed mod switch is checked or mixed: %+v", switchControl)
	}
	if !settingsInstallAccessRectInside(list, list.Bounds, viewport) {
		return fmt.Errorf("Mod list is not visible inside the test viewport: %+v viewport=%+v", list, viewport)
	}
	if !settingsInstallAccessRectInside(card, card.Bounds, list.Bounds) || !settingsInstallAccessRectInside(card, card.Bounds, viewport) {
		return fmt.Errorf("allocated-ID card is not visible inside Mod list and test viewport: %+v list=%+v viewport=%+v", card, list.Bounds, viewport)
	}
	for label, node := range map[string]ui.AccessInfo{"fixture name text": name, "disabled switch": switchControl} {
		if !settingsInstallAccessRectInside(node, node.Bounds, card.Bounds) || !settingsInstallAccessRectInside(node, node.Bounds, list.Bounds) || !settingsInstallAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("%s is not visible inside the allocated-ID card, Mod list, and test viewport: %+v card=%+v list=%+v viewport=%+v", label, node, card.Bounds, list.Bounds, viewport)
		}
	}
	return nil
}

func uniqueSettingsInstallAccessNode(nodes []ui.AccessInfo, role ui.Role, name string) (ui.AccessInfo, error) {
	var found ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == role && node.Name == name {
			found = node
			count++
		}
	}
	if count != 1 {
		return ui.AccessInfo{}, fmt.Errorf("accessibility node %v %q count=%d; want exactly one", role, name, count)
	}
	return found, nil
}

func settingsInstallAccessRectInside(node ui.AccessInfo, bounds, parent ui.Rect) bool {
	if node.Offscreen || !settingsInstallValidAccessRect(bounds) || !settingsInstallValidAccessRect(parent) {
		return false
	}
	return bounds.X >= parent.X && bounds.Y >= parent.Y &&
		bounds.X+bounds.W <= parent.X+parent.W && bounds.Y+bounds.H <= parent.Y+parent.H
}

func settingsInstallValidAccessRect(rect ui.Rect) bool {
	values := []float32{rect.X, rect.Y, rect.W, rect.H}
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return rect.W > 0 && rect.H > 0
}

func TestSettingsInstallRenderedModAccessAssociation(t *testing.T) {
	const (
		modID   = "allocated-mod-id"
		modName = "settings-disabled-real"
	)
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	baseNodes := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Mod list", Bounds: ui.Rect{X: 20, Y: 100, W: 1160, H: 650}},
		{Role: ui.RoleGroup, Name: "library.card." + modID, Bounds: ui.Rect{X: 40, Y: 120, W: 300, H: 180}},
		{Role: ui.RoleText, Name: modName, Bounds: ui.Rect{X: 60, Y: 140, W: 160, H: 24}},
		{Role: ui.RoleSwitch, Name: "Enabled: " + modName, Bounds: ui.Rect{X: 260, Y: 150, W: 60, H: 32}},
	}
	if err := validateSettingsInstallRenderedModAccess(baseNodes, modID, modName, viewport); err != nil {
		t.Fatalf("correctly grouped visible disabled mod should pass: %v", err)
	}

	t.Run("name and switch under another card", func(t *testing.T) {
		nodes := append([]ui.AccessInfo(nil), baseNodes...)
		nodes[1].Bounds = ui.Rect{X: 40, Y: 120, W: 300, H: 180}
		nodes[2].Bounds = ui.Rect{X: 460, Y: 140, W: 160, H: 24}
		nodes[3].Bounds = ui.Rect{X: 660, Y: 150, W: 60, H: 32}
		nodes = append(nodes, ui.AccessInfo{Role: ui.RoleGroup, Name: "library.card.other-id", Bounds: ui.Rect{X: 440, Y: 120, W: 300, H: 180}})
		if err := validateSettingsInstallRenderedModAccess(nodes, modID, modName, viewport); err == nil {
			t.Fatal("separate ID and name/switch cards passed association validation")
		}
	})

	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "checked switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[3].Checked = true; return nodes }},
		{name: "mixed switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[3].Mixed = true; return nodes }},
		{name: "zero-sized name", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[2].Bounds.W = 0; return nodes }},
		{name: "offscreen name", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[2].Offscreen = true; return nodes }},
		{name: "clipped switch", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[3].Bounds.X = 300; return nodes }},
		{name: "card clipped by viewport", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo { nodes[1].Bounds.X = 1000; return nodes }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), baseNodes...)
			nodes = tc.mutate(nodes)
			if err := validateSettingsInstallRenderedModAccess(nodes, modID, modName, viewport); err == nil {
				t.Fatal("invalid rendered mod evidence passed association validation")
			}
		})
	}
}
