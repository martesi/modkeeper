//go:build e2e && !server

package main

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/screens"
)

func validateRegistryMissingParentSearchState(state *screens.RegistryState) error {
	if state == nil || state.Results == nil {
		return fmt.Errorf("Registry search state or results are nil")
	}
	if state.Loading || state.Error != "" {
		return fmt.Errorf("Registry search is loading or has an error: loading=%t error=%q", state.Loading, state.Error)
	}
	if state.Results.SPTVersion != registryMissingParentSPT {
		return fmt.Errorf("search SPT version=%q, want %q", state.Results.SPTVersion, registryMissingParentSPT)
	}
	if state.Results.Mods.Stale || state.Results.Addons.Stale {
		return fmt.Errorf("search results are stale: mods=%t addons=%t", state.Results.Mods.Stale, state.Results.Addons.Stale)
	}
	if len(state.Results.Mods.Items) != 0 {
		return fmt.Errorf("unexpected mod search results: %+v", state.Results.Mods.Items)
	}
	if len(state.Results.Addons.Items) != 1 {
		return fmt.Errorf("add-on search result count=%d, want exactly one: %+v", len(state.Results.Addons.Items), state.Results.Addons.Items)
	}
	return validateRegistryMissingParentAddonItem(state.Results.Addons.Items[0])
}

func validateRegistryMissingParentAddonItem(item models.ForgeSearchItem) error {
	if item.Kind != models.ForgeKindAddon || item.ID != registryMissingParentAddonID || item.GUID != registryMissingParentAddonGUID || item.Name != registryMissingParentAddonName {
		return fmt.Errorf("add-on result identity=%s/%d/%q/%q, want addon/%d/%q/%q", item.Kind, item.ID, item.GUID, item.Name, registryMissingParentAddonID, registryMissingParentAddonGUID, registryMissingParentAddonName)
	}
	if item.ParentModID == nil || *item.ParentModID != registryMissingParentParentID || item.ParentModGUID == nil || *item.ParentModGUID != registryMissingParentParentGUID || item.ParentModName == nil || *item.ParentModName != registryMissingParentParentName {
		return fmt.Errorf("add-on parent identity=%+v/%+v/%+v, want %d/%q/%q", item.ParentModID, item.ParentModGUID, item.ParentModName, registryMissingParentParentID, registryMissingParentParentGUID, registryMissingParentParentName)
	}
	if item.ModVersionConstraint == nil || *item.ModVersionConstraint != registryMissingParentConstraint || item.IsDetached == nil || *item.IsDetached {
		return fmt.Errorf("add-on parent constraint/detached state=%+v/%+v, want %q/false", item.ModVersionConstraint, item.IsDetached, registryMissingParentConstraint)
	}
	return nil
}

func validateRegistryMissingParentBackendState(state *screens.RegistryState, decoyModID string) error {
	if err := validateRegistryMissingParentSearchState(state); err != nil {
		return err
	}
	selected := state.SelectedItem
	if selected == nil {
		return fmt.Errorf("selected Registry item is nil")
	}
	if err := validateRegistryMissingParentAddonItem(*selected); err != nil {
		return fmt.Errorf("selected Registry item: %w", err)
	}
	searchItem := state.Results.Addons.Items[0]
	if selected.Kind != searchItem.Kind || selected.ID != searchItem.ID || selected.GUID != searchItem.GUID || selected.Name != searchItem.Name {
		return fmt.Errorf("selected Registry identity %s/%d/%q differs from loaded search result %s/%d/%q", selected.Kind, selected.ID, selected.GUID, searchItem.Kind, searchItem.ID, searchItem.GUID)
	}

	detail := state.Detail
	if detail == nil || detail.Stale {
		return fmt.Errorf("loaded add-on detail is nil or stale: %+v", detail)
	}
	if detail.Kind != models.ForgeKindAddon || detail.ID != registryMissingParentAddonID || detail.GUID != registryMissingParentAddonGUID || detail.Name != registryMissingParentAddonName {
		return fmt.Errorf("loaded detail identity=%s/%d/%q/%q, want addon/%d/%q/%q", detail.Kind, detail.ID, detail.GUID, detail.Name, registryMissingParentAddonID, registryMissingParentAddonGUID, registryMissingParentAddonName)
	}
	if detail.ParentModID == nil || *detail.ParentModID != registryMissingParentParentID || detail.Parent == nil || detail.Parent.ID != registryMissingParentParentID || detail.Parent.GUID != registryMissingParentParentGUID || detail.Parent.Name != registryMissingParentParentName || detail.ModVersionConstraint == nil || *detail.ModVersionConstraint != registryMissingParentConstraint || detail.IsDetached == nil || *detail.IsDetached {
		return fmt.Errorf("loaded add-on parent detail=%+v constraint=%+v detached=%+v, want exact required parent and constraint", detail.Parent, detail.ModVersionConstraint, detail.IsDetached)
	}

	versions := state.Versions
	if versions == nil || versions.Stale || versions.Kind != models.ForgeKindAddon || versions.ItemID != registryMissingParentAddonID || len(versions.Versions) != 1 {
		return fmt.Errorf("loaded version page=%+v, want fresh addon page for item %d with one version", versions, registryMissingParentAddonID)
	}
	version := versions.Versions[0]
	if version.Kind != models.ForgeKindAddon || version.ItemID != registryMissingParentAddonID || version.ID != registryMissingParentVersionID || version.Version != "1.0.0" {
		return fmt.Errorf("loaded version identity=%s/%d/%d/%q, want addon/%d/%d/1.0.0", version.Kind, version.ItemID, version.ID, version.Version, registryMissingParentAddonID, registryMissingParentVersionID)
	}
	compatible, known := false, false
	if version.SPTVersionConstraint != nil {
		compatible, known = logic.MatchForgeVersionConstraint(*version.SPTVersionConstraint, state.Results.SPTVersion)
	}
	if version.SPTVersionConstraint == nil || *version.SPTVersionConstraint != registryMissingParentVersionSPTConstraint || !known || !compatible {
		return fmt.Errorf("exact add-on version SPT constraint=%+v, want known-compatible %q for SPT %q", version.SPTVersionConstraint, registryMissingParentVersionSPTConstraint, state.Results.SPTVersion)
	}
	if state.Offline || !state.RateLimitedUntil.IsZero() && time.Now().Before(state.RateLimitedUntil) {
		return fmt.Errorf("install is independently blocked by Registry availability: offline=%t rateLimitedUntil=%s", state.Offline, state.RateLimitedUntil)
	}
	if state.Backend == nil {
		return fmt.Errorf("Registry backend is nil")
	}
	workspace, err := state.Backend.GetLibraryWorkspace()
	if err != nil {
		return fmt.Errorf("read active workspace to exclude unrelated install gates: %w", err)
	}
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return fmt.Errorf("active library is unavailable while checking the parent gate: %+v", workspace)
	}
	libraryID := *workspace.ActiveLibraryID
	if state.BusyLibraryIDs[libraryID] {
		return fmt.Errorf("active library %q is independently busy", libraryID)
	}
	for _, library := range workspace.Libraries {
		if library.Summary != nil && library.Summary.ID == libraryID && library.Summary.CacheStatus.State == models.CacheStateRebuilding {
			return fmt.Errorf("active library %q cache is independently rebuilding", libraryID)
		}
	}
	if err := validateRegistryMissingParentDecoyWorkspace(workspace, libraryID, decoyModID); err != nil {
		return fmt.Errorf("active workspace no longer contains only the verified wrong-identity parent decoy: %w", err)
	}
	for _, mod := range workspace.ModsByLibraryID[libraryID] {
		if mod.ForgeID != nil && *mod.ForgeID == registryMissingParentAddonID && mod.Version != nil && *mod.Version == version.Version {
			return fmt.Errorf("exact add-on version is already installed and independently disables Install: %+v", mod)
		}
	}
	return nil
}

func validateRegistryMissingParentResultAccess(nodes []ui.AccessInfo, viewport ui.Rect) error {
	results, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleScroll, "Registry results")
	if err != nil {
		return err
	}
	result, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleButton, registryMissingParentAddonName)
	if err != nil {
		return err
	}
	if !registryMissingParentAccessRectInside(results, results.Bounds, viewport) {
		return fmt.Errorf("Registry results scroll is clipped or outside the viewport: %+v viewport=%+v", results, viewport)
	}
	if !registryMissingParentAccessRectInside(result, result.Bounds, results.Bounds) || !registryMissingParentAccessRectInside(result, result.Bounds, viewport) {
		return fmt.Errorf("exact add-on result is not visible inside Registry results and viewport: result=%+v results=%+v viewport=%+v", result, results.Bounds, viewport)
	}
	return nil
}

func validateRegistryMissingParentDetailAccess(nodes []ui.AccessInfo, viewport ui.Rect, expectedParentStatus string, installDisabled bool) error {
	details, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleComplementary, "Registry details")
	if err != nil {
		return err
	}
	content, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleScroll, "Registry detail content")
	if err != nil {
		return err
	}
	parentPanel, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleGroup, locales.RegistryDetailParentRequirements())
	if err != nil {
		return err
	}
	parentStatusRow, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleGroup, locales.RegistryDetailParentStatusLabel())
	if err != nil {
		return err
	}
	parentStatus, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleText, expectedParentStatus)
	if err != nil {
		return err
	}
	requireRow, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleGroup, locales.RegistryDetailParentRequiredLabel())
	if err != nil {
		return err
	}
	requireText, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleText, "Requires: "+registryMissingParentParentName+" ("+registryMissingParentConstraint+")")
	if err != nil {
		return err
	}
	versionRow, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleGroup, locales.RegistryDetailVersionGroup("1.0.0"))
	if err != nil {
		return err
	}
	install, err := uniqueRegistryMissingParentAccessNode(nodes, ui.RoleButton, "Install 1.0.0")
	if err != nil {
		return err
	}
	if install.Disabled != installDisabled {
		return fmt.Errorf("exact version Install control disabled=%t, want %t: %+v", install.Disabled, installDisabled, install)
	}

	for label, node := range map[string]ui.AccessInfo{"detail landmark": details, "detail content": content} {
		if !registryMissingParentAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("%s is clipped or outside the viewport: %+v viewport=%+v", label, node, viewport)
		}
	}
	if !registryMissingParentAccessRectInside(content, content.Bounds, details.Bounds) {
		return fmt.Errorf("detail content is not contained by the Registry details landmark: content=%+v details=%+v", content, details)
	}
	for label, node := range map[string]ui.AccessInfo{"parent requirement panel": parentPanel, "version row": versionRow} {
		if !registryMissingParentAccessRectInside(node, node.Bounds, content.Bounds) || !registryMissingParentAccessRectInside(node, node.Bounds, details.Bounds) || !registryMissingParentAccessRectInside(node, node.Bounds, viewport) {
			return fmt.Errorf("%s is not visible inside Registry details content and viewport: node=%+v content=%+v details=%+v viewport=%+v", label, node, content.Bounds, details.Bounds, viewport)
		}
	}
	for label, pair := range map[string][2]ui.AccessInfo{
		"parent status row":            {parentStatusRow, parentPanel},
		"required parent status":       {parentStatus, parentStatusRow},
		"requirement row":              {requireRow, parentPanel},
		"requirement text":             {requireText, requireRow},
		"exact-version Install button": {install, versionRow},
	} {
		child, parent := pair[0], pair[1]
		if !registryMissingParentAccessRectInside(child, child.Bounds, parent.Bounds) || !registryMissingParentAccessRectInside(child, child.Bounds, content.Bounds) || !registryMissingParentAccessRectInside(child, child.Bounds, details.Bounds) || !registryMissingParentAccessRectInside(child, child.Bounds, viewport) {
			return fmt.Errorf("%s is not visibly associated with its named parent and Registry inspector: child=%+v parent=%+v content=%+v details=%+v viewport=%+v", label, child, parent, content.Bounds, details.Bounds, viewport)
		}
	}
	return nil
}

func uniqueRegistryMissingParentAccessNode(nodes []ui.AccessInfo, role ui.AccessRole, name string) (ui.AccessInfo, error) {
	var found ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == role && node.Name == name {
			found = node
			count++
		}
	}
	if count != 1 {
		return ui.AccessInfo{}, fmt.Errorf("accessibility node %v %q count=%d, want exactly one", role, name, count)
	}
	return found, nil
}

func registryMissingParentAccessRectInside(node ui.AccessInfo, bounds, parent ui.Rect) bool {
	if node.Offscreen || !registryMissingParentValidAccessRect(bounds) || !registryMissingParentValidAccessRect(parent) {
		return false
	}
	return bounds.X >= parent.X && bounds.Y >= parent.Y &&
		bounds.X+bounds.W <= parent.X+parent.W && bounds.Y+bounds.H <= parent.Y+parent.H
}

func registryMissingParentValidAccessRect(rect ui.Rect) bool {
	values := []float32{rect.X, rect.Y, rect.W, rect.H}
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return rect.W > 0 && rect.H > 0
}

func TestRegistryMissingParentAccessPredicatesRejectInvalidEvidence(t *testing.T) {
	viewport := ui.Rect{X: 0, Y: 0, W: 1200, H: 800}
	base := []ui.AccessInfo{
		{Role: ui.RoleScroll, Name: "Registry results", Bounds: ui.Rect{X: 20, Y: 80, W: 400, H: 680}},
		{Role: ui.RoleButton, Name: registryMissingParentAddonName, Bounds: ui.Rect{X: 30, Y: 100, W: 360, H: 36}},
		{Role: ui.RoleComplementary, Name: "Registry details", Bounds: ui.Rect{X: 440, Y: 80, W: 740, H: 680}},
		{Role: ui.RoleScroll, Name: "Registry detail content", Bounds: ui.Rect{X: 450, Y: 90, W: 720, H: 660}},
		{Role: ui.RoleGroup, Name: locales.RegistryDetailParentRequirements(), Bounds: ui.Rect{X: 460, Y: 100, W: 690, H: 130}},
		{Role: ui.RoleGroup, Name: locales.RegistryDetailParentStatusLabel(), Bounds: ui.Rect{X: 900, Y: 110, W: 230, H: 30}},
		{Role: ui.RoleText, Name: "Required parent is not installed", Bounds: ui.Rect{X: 910, Y: 112, W: 210, H: 24}},
		{Role: ui.RoleGroup, Name: locales.RegistryDetailParentRequiredLabel(), Bounds: ui.Rect{X: 470, Y: 145, W: 400, H: 30}},
		{Role: ui.RoleText, Name: "Requires: " + registryMissingParentParentName + " (" + registryMissingParentConstraint + ")", Bounds: ui.Rect{X: 475, Y: 148, W: 380, H: 24}},
		{Role: ui.RoleGroup, Name: locales.RegistryDetailVersionGroup("1.0.0"), Bounds: ui.Rect{X: 460, Y: 250, W: 690, H: 120}},
		{Role: ui.RoleButton, Name: "Install 1.0.0", Bounds: ui.Rect{X: 1060, Y: 270, W: 80, H: 36}, Disabled: true},
	}
	if err := validateRegistryMissingParentResultAccess(base, viewport); err != nil {
		t.Fatalf("valid visible exact-result evidence rejected: %v", err)
	}
	if err := validateRegistryMissingParentDetailAccess(base, viewport, "Required parent is not installed", true); err != nil {
		t.Fatalf("valid exact missing-parent detail evidence rejected: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func([]ui.AccessInfo) []ui.AccessInfo
	}{
		{name: "duplicate exact-version install control", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			return append(nodes, nodes[10])
		}},
		{name: "parent status outside selected inspector", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[2].Bounds = ui.Rect{X: 700, Y: 80, W: 480, H: 680}
			return nodes
		}},
		{name: "exact-version install clipped by viewport", mutate: func(nodes []ui.AccessInfo) []ui.AccessInfo {
			nodes[10].Bounds.X = 1150
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]ui.AccessInfo(nil), base...)
			nodes = tc.mutate(nodes)
			if err := validateRegistryMissingParentDetailAccess(nodes, viewport, "Required parent is not installed", true); err == nil {
				t.Fatal("invalid detail evidence passed validation")
			}
		})
	}
	duplicateResult := append(append([]ui.AccessInfo(nil), base...), base[1])
	if err := validateRegistryMissingParentResultAccess(duplicateResult, viewport); err == nil {
		t.Fatal("duplicate exact add-on result passed validation")
	}
}
