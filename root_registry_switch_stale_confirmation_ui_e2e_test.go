//go:build e2e && !server

package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/screens"
)

func registrySwitchStaleAssertAddonState(state *screens.RegistryState, expectDetail bool) error {
	if state == nil || state.Results == nil {
		return fmt.Errorf("Registry state or search results are nil")
	}
	if state.Loading || state.Error != "" || state.Query != registrySwitchStaleQuery {
		return fmt.Errorf("Registry query state loading/error/query=%t/%q/%q", state.Loading, state.Error, state.Query)
	}
	if state.Results.SPTVersion != registrySwitchStaleSPT || state.Results.Mods.Stale || state.Results.Addons.Stale {
		return fmt.Errorf("Registry SPT/stale state=%q/%t/%t; want fresh SPT %s", state.Results.SPTVersion, state.Results.Mods.Stale, state.Results.Addons.Stale, registrySwitchStaleSPT)
	}
	if len(state.Results.Mods.Items) != 0 || len(state.Results.Addons.Items) != 1 {
		return fmt.Errorf("Registry result counts mods/add-ons=%d/%d; want 0/1", len(state.Results.Mods.Items), len(state.Results.Addons.Items))
	}
	item := state.Results.Addons.Items[0]
	if err := registrySwitchStaleValidateAddonIdentity(item.Kind, item.ID, item.GUID, item.Name, item.IsDetached); err != nil {
		return fmt.Errorf("search result: %w", err)
	}
	if expectDetail {
		selected := state.SelectedItem
		if selected == nil {
			return fmt.Errorf("selected Registry item is nil")
		}
		if err := registrySwitchStaleValidateAddonIdentity(selected.Kind, selected.ID, selected.GUID, selected.Name, selected.IsDetached); err != nil {
			return fmt.Errorf("selected Registry item: %w", err)
		}
		detail := state.Detail
		if detail == nil || detail.Stale || detail.Kind != models.ForgeKindAddon || detail.ID != registrySwitchStaleAddonID || detail.GUID != registrySwitchStaleAddonGUID || detail.Name != registrySwitchStaleAddonName || detail.Description == nil || *detail.Description != registrySwitchStaleAddonDetail || detail.IsDetached == nil || !*detail.IsDetached || detail.Parent != nil || detail.ParentModID != nil {
			return fmt.Errorf("loaded add-on inspector=%+v; want exact fresh detached add-on identity and description", detail)
		}
		versions := state.Versions
		if versions == nil || versions.Stale || versions.Kind != models.ForgeKindAddon || versions.ItemID != registrySwitchStaleAddonID || len(versions.Versions) != 1 || versions.SPTVersionFiltered == nil || !*versions.SPTVersionFiltered {
			return fmt.Errorf("loaded add-on versions=%+v; want one fresh SPT-filtered page for add-on %d", versions, registrySwitchStaleAddonID)
		}
		version := versions.Versions[0]
		if version.Kind != models.ForgeKindAddon || version.ItemID != registrySwitchStaleAddonID || version.ID != registrySwitchStaleVersionID || version.Version != registrySwitchStaleVersion || version.SPTVersionConstraint == nil || *version.SPTVersionConstraint != registrySwitchStaleConstraint {
			return fmt.Errorf("loaded version identity/constraint=%s/%d/%d/%q/%v; want exact incompatible add-on version", version.Kind, version.ItemID, version.ID, version.Version, version.SPTVersionConstraint)
		}
		if !logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: *version.SPTVersionConstraint}, registrySwitchStaleSPT) {
			return fmt.Errorf("injected SPT constraint %q was not classified incompatible with %s", *version.SPTVersionConstraint, registrySwitchStaleSPT)
		}
	} else if state.SelectedItem != nil || state.Detail != nil || state.Versions != nil {
		return fmt.Errorf("Registry opened an inspector before result activation: selected=%+v detail=%+v versions=%+v", state.SelectedItem, state.Detail, state.Versions)
	}
	return nil
}

func registrySwitchStaleValidateAddonIdentity(kind models.ForgeKind, id uint32, guid, name string, detached *bool) error {
	if kind != models.ForgeKindAddon || id != registrySwitchStaleAddonID || guid != registrySwitchStaleAddonGUID || name != registrySwitchStaleAddonName || detached == nil || !*detached {
		return fmt.Errorf("identity=%s/%d/%q/%q detached=%v; want addon/%d/%q/%q detached=true", kind, id, guid, name, detached, registrySwitchStaleAddonID, registrySwitchStaleAddonGUID, registrySwitchStaleAddonName)
	}
	return nil
}

func registrySwitchStaleAssertWarningState(state *screens.RegistryState, alphaID string) error {
	if state == nil || !state.ConfirmIncompatible || state.PendingLibraryID != alphaID || state.SelectedVersion == nil {
		return fmt.Errorf("confirmation state=%+v; want visible pending Alpha %q action", state, alphaID)
	}
	version := state.SelectedVersion
	if version.Kind != models.ForgeKindAddon || version.ItemID != registrySwitchStaleAddonID || version.ID != registrySwitchStaleVersionID || version.Version != registrySwitchStaleVersion || version.SPTVersionConstraint == nil || *version.SPTVersionConstraint != registrySwitchStaleConstraint {
		return fmt.Errorf("pending confirmation version=%+v; want exact add-on/version identity", version)
	}
	return nil
}

func registrySwitchStaleAssertAddonInspector(nodes []ui.AccessInfo) error {
	viewport := ui.Rect{W: 1200, H: 800}
	panel, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleComplementary, "Registry details")
	if err != nil {
		return err
	}
	content, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleScroll, "Registry detail content")
	if err != nil {
		return err
	}
	results, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleScroll, "Registry results")
	if err != nil {
		return err
	}
	if panel.Offscreen || content.Offscreen || results.Offscreen ||
		!registrySwitchStaleRectContains(viewport, panel.Bounds) ||
		!registrySwitchStaleRectContains(panel.Bounds, content.Bounds) ||
		!registrySwitchStaleRectContains(viewport, content.Bounds) ||
		!registrySwitchStaleRectContains(viewport, results.Bounds) {
		return fmt.Errorf("Registry inspector bounds=%+v; want visible inside viewport %+v", panel.Bounds, viewport)
	}
	for _, name := range []string{"Install " + registrySwitchStaleAddonName, registrySwitchStaleAddonDetail} {
		text, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleText, name)
		if err != nil {
			return err
		}
		if text.Offscreen || !registrySwitchStaleRectContains(panel.Bounds, text.Bounds) || !registrySwitchStaleRectContains(viewport, text.Bounds) {
			return fmt.Errorf("inspector text %q bounds=%+v offscreen=%t; want visible inside panel %+v and viewport %+v", name, text.Bounds, text.Offscreen, panel.Bounds, viewport)
		}
	}
	versionText, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleText, "v"+registrySwitchStaleVersion)
	if err != nil {
		return err
	}
	versionRow, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleGroup, locales.RegistryDetailVersionGroup(registrySwitchStaleVersion))
	if err != nil {
		return err
	}
	if versionText.Offscreen || versionRow.Offscreen || !registrySwitchStaleRectContains(content.Bounds, versionText.Bounds) ||
		!registrySwitchStaleRectContains(versionRow.Bounds, versionText.Bounds) || !registrySwitchStaleRectContains(viewport, versionText.Bounds) ||
		!registrySwitchStaleRectContains(content.Bounds, versionRow.Bounds) || !registrySwitchStaleRectContains(panel.Bounds, versionRow.Bounds) ||
		!registrySwitchStaleRectContains(viewport, versionRow.Bounds) {
		return fmt.Errorf("exact add-on version text/row are clipped or outside Registry detail content: text=%+v row=%+v content=%+v", versionText, versionRow, content.Bounds)
	}
	versionAction, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleButton, "Install "+registrySwitchStaleVersion)
	if err != nil {
		return err
	}
	if versionAction.Disabled || versionAction.Offscreen || !registrySwitchStaleRectContains(versionRow.Bounds, versionAction.Bounds) ||
		!registrySwitchStaleRectContains(content.Bounds, versionAction.Bounds) || !registrySwitchStaleRectContains(panel.Bounds, versionAction.Bounds) ||
		!registrySwitchStaleRectContains(viewport, versionAction.Bounds) {
		return fmt.Errorf("exact add-on version action=%+v; want enabled and visible in its version row, Registry inspector, and viewport", versionAction)
	}
	addonName, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleText, registrySwitchStaleAddonName)
	if err != nil {
		return err
	}
	if addonName.Offscreen || !registrySwitchStaleRectContains(content.Bounds, addonName.Bounds) ||
		!registrySwitchStaleRectContains(panel.Bounds, addonName.Bounds) || !registrySwitchStaleRectContains(viewport, addonName.Bounds) {
		return fmt.Errorf("exact add-on name=%+v; want unique visible text inside Registry detail content and inspector", addonName)
	}
	result, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleButton, registrySwitchStaleAddonName)
	if err != nil {
		return err
	}
	if result.Offscreen || !registrySwitchStaleRectContains(results.Bounds, result.Bounds) || !registrySwitchStaleRectContains(viewport, result.Bounds) {
		return fmt.Errorf("exact add-on result button bounds=%+v offscreen=%t; want visible inside Registry results and viewport", result.Bounds, result.Offscreen)
	}
	return nil
}

func registrySwitchStaleAssertWarningAccess(nodes []ui.AccessInfo) error {
	viewport := ui.Rect{W: 1200, H: 800}
	panel, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleComplementary, "Registry details")
	if err != nil {
		return err
	}
	content, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleScroll, "Registry detail content")
	if err != nil {
		return err
	}
	warning, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleText, registrySwitchStaleWarning)
	if err != nil {
		return err
	}
	confirm, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleButton, "Install anyway")
	if err != nil {
		return err
	}
	cancel, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleButton, "Cancel")
	if err != nil {
		return err
	}
	footer, err := registrySwitchStaleUniqueAccessNode(nodes, ui.RoleGroup, "Compatibility warning")
	if err != nil {
		return err
	}
	if panel.Offscreen || content.Offscreen || footer.Offscreen ||
		!registrySwitchStaleRectContains(viewport, panel.Bounds) ||
		!registrySwitchStaleRectContains(panel.Bounds, content.Bounds) ||
		!registrySwitchStaleRectContains(panel.Bounds, footer.Bounds) ||
		content.Bounds.Y+content.Bounds.H > footer.Bounds.Y+1 {
		return fmt.Errorf("compatibility warning must be below the detail scroll within its inspector: panel=%+v content=%+v footer=%+v", panel, content, footer)
	}
	for label, node := range map[string]ui.AccessInfo{"warning": warning, "Install anyway": confirm, "Cancel": cancel} {
		if node.Offscreen || node.Disabled || !registrySwitchStaleRectContains(footer.Bounds, node.Bounds) {
			return fmt.Errorf("%s=%+v; want visible and enabled within the compatibility warning", label, node)
		}
	}
	if warning.Bounds.Y+warning.Bounds.H > confirm.Bounds.Y {
		return fmt.Errorf("Install anyway control at %+v is not below its warning text at %+v", confirm.Bounds, warning.Bounds)
	}
	return nil
}

func registrySwitchStaleUniqueAccessNode(nodes []ui.AccessInfo, role ui.AccessRole, name string) (ui.AccessInfo, error) {
	var match ui.AccessInfo
	count := 0
	for _, node := range nodes {
		if node.Role == role && node.Name == name {
			match = node
			count++
		}
	}
	if count != 1 {
		return ui.AccessInfo{}, fmt.Errorf("accessible %v %q count=%d; want exactly one", role, name, count)
	}
	if !registrySwitchStaleRectValid(match.Bounds) {
		return ui.AccessInfo{}, fmt.Errorf("accessible %v %q has invalid bounds %+v", role, name, match.Bounds)
	}
	return match, nil
}

func registrySwitchStaleRectValid(rect ui.Rect) bool {
	for _, value := range []float32{rect.X, rect.Y, rect.W, rect.H} {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
	}
	return rect.W > 0 && rect.H > 0 && rect.X >= 0 && rect.Y >= 0
}

func registrySwitchStaleRectContains(parent, child ui.Rect) bool {
	return registrySwitchStaleRectValid(parent) && registrySwitchStaleRectValid(child) &&
		child.X >= parent.X && child.Y >= parent.Y &&
		child.X+child.W <= parent.X+parent.W && child.Y+child.H <= parent.Y+parent.H
}
