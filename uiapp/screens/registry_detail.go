package screens

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

func renderDetail(c *ui.Context, s *RegistryState, workspace *models.LibraryWorkspace) {
	d := s.Detail
	t := s.Theme
	theme := c.Theme()
	// The kind badge, Fika badge and Forge link belong to the header block;
	// keeping them as top-level inspector children would add extra section
	// gaps that the browser layout does not have.
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		endpoint := ""
		if workspace != nil {
			endpoint = workspace.Settings.ForgeEndpoint
		}
		registryAvatar(c, d.Name, d.Kind, d.Thumbnail, endpoint, 48)
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, d.Name).FontSize(t.FontBody + 3)
			ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				kind := locales.RegistryBadgeMod()
				if d.Kind == models.ForgeKindAddon {
					kind = locales.RegistryBadgeAddon()
				}
				uiapp.MKBadge(c, t, kind)
				if d.FikaCompatibility != nil {
					if *d.FikaCompatibility {
						uiapp.MKBadge(c, t, locales.RegistryBadgeFika())
					} else {
						uiapp.MKBadge(c, t, locales.RegistryBadgeFikaIncompatible())
					}
				}
			})
			if d.DetailURL != nil && safeRegistryPage(*d.DetailURL) {
				ui.Link(c, locales.RegistryActionsViewOnForge(), *d.DetailURL)
			}
		})
	})
	if d.Kind == models.ForgeKindAddon && (d.IsDetached == nil || !*d.IsDetached) {
		parentName := locales.RegistryEntityParentMod()
		if d.Parent != nil && d.Parent.Name != "" {
			parentName = d.Parent.Name
		}
		constraint := "*"
		if d.ModVersionConstraint != nil && strings.TrimSpace(*d.ModVersionConstraint) != "" {
			constraint = *d.ModVersionConstraint
		}
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Padding(10).Radius(6).
			Border(1, theme.Accent.Alpha(.24)).Background(theme.Accent.Alpha(.08)).
			Role(ui.RoleGroup).Label(locales.RegistryDetailParentRequirements()).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Children(func() {
					ui.Text(c, locales.RegistryDetailParentRequirements()).FontSize(t.FontSmall).FontWeight(600).TextColor(theme.Accent)
				})
				ui.Row(c).Role(ui.RoleGroup).Label(locales.RegistryDetailParentStatusLabel()).Children(func() {
					ui.Text(c, parentRequirementStatus(s.SelectedItem, workspace)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Row(c).Role(ui.RoleGroup).Label(locales.RegistryDetailParentRequiredLabel()).Children(func() {
				ui.Text(c, locales.RegistryDetailParentRequirement(constraint, parentName)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
			if d.Parent != nil && d.Parent.DetailURL != nil && safeRegistryPage(*d.Parent.DetailURL) {
				ui.Link(c, locales.RegistryBadgeExtends(parentName), *d.Parent.DetailURL)
			} else {
				ui.Row(c).Children(func() {
					ui.Text(c, locales.RegistryBadgeExtends(parentName)).FontSize(t.FontSmall).TextColor(theme.Accent)
				})
			}
		})
	}

	matchable := make([]models.ModSummary, 0)
	if workspace != nil && workspace.ActiveLibraryID != nil {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			matchable = append(matchable, mod)
		}
	}
	ui.Column(c).FillWidth().Gap(theme.Space(2)).Padding(10).Radius(6).Border(1, theme.Border).Background(theme.Surface).
		Role(ui.RoleGroup).Label(locales.RegistryDetailMatchHeader()).Children(func() {
		ui.Row(c).Children(func() {
			ui.Text(c, locales.RegistryDetailMatchHeader()).FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
		})
		ui.Row(c).Children(func() {
			ui.Text(c, locales.RegistryDetailMatchDescription()).FontSize(t.FontSmall).TextColor(theme.TextMuted)
		})
		if len(matchable) > 0 {
			var localModLabel ui.Element
			ui.Row(c).Children(func() {
				localModLabel = ui.Text(c, locales.RegistryDetailMatchExistingInstallLabel()).FontSize(t.FontSmall)
			})
			selection := ui.SelectBase(c, &s.MatchLocalModID)
			selection.Trigger.FillWidth().Height(32).Padding(4, 8).Border(1, theme.Border).Radius(6).LabelledBy(localModLabel).Children(func() {
				label := locales.RegistryDetailMatchSelectPlaceholder()
				for _, mod := range matchable {
					if mod.ID == s.MatchLocalModID {
						label = mod.Name
						if mod.Version != nil && *mod.Version != "" {
							label = locales.RegistryDetailLocalModVersion(mod.Name, *mod.Version)
						}
						break
					}
				}
				ui.Text(c, label).FontSize(t.FontSmall)
			})
			selection.Popup(func(panel ui.Element) {
				panel.Padding(4).Background(theme.Surface).Border(1, theme.Border)
				for _, id := range append([]string{""}, func() []string {
					ids := make([]string, 0, len(matchable))
					for _, mod := range matchable {
						ids = append(ids, mod.ID)
					}
					return ids
				}()...) {
					label := locales.RegistryDetailMatchSelectPlaceholder()
					for _, mod := range matchable {
						if mod.ID == id {
							label = mod.Name
							if mod.Version != nil && *mod.Version != "" {
								label = locales.RegistryDetailLocalModVersion(mod.Name, *mod.Version)
							}
							break
						}
					}
					item := selection.Item(id).FillWidth().Padding(6, 8).Radius(4)
					item.Children(func() { ui.Text(c, label).FontSize(t.FontSmall) })
				}
			})
		} else {
			ui.Row(c).Children(func() {
				ui.Text(c, locales.RegistryDetailMatchNoLocalMods()).FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
		}
	})

	ui.Row(c).FillWidth().Gap(8).Padding(8).Radius(6).Border(1, theme.Border).Background(theme.SurfaceHover).
		Role(ui.RoleGroup).Label(locales.RegistryDetailArchiveSafetyTitle()).Children(func() {
		ui.Text(c, locales.RegistryDetailArchiveSafetyNote()).FontSize(t.FontSmall).TextColor(theme.TextMuted)
	})

	if d.Description != nil {
		ui.Text(c, *d.Description).Selectable()
	}

	if s.Versions != nil {
		// The versions section keeps its own space-y-2 rhythm; the wider
		// section gap applies only between top-level inspector sections.
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Role(ui.RoleGroup).Label(locales.RegistryDetailVersionsGroup()).Children(func() {
					ui.Text(c, locales.RegistryDetailVersionsHeader()).FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
				})
				ui.Row(c).Children(func() {
					ui.Text(c, locales.RegistryDetailVersionCount(len(s.Versions.Versions))).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Checkbox(c, &s.CompatibleOnly, locales.RegistryDetailCompatibleOnly())
			versions := make([]models.ForgeVersion, 0, len(s.Versions.Versions))
			for _, v := range s.Versions.Versions {
				incompatible := logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: stringValue(v.SPTVersionConstraint)}, activeSPTVersion(workspace))
				if !s.CompatibleOnly || !incompatible {
					versions = append(versions, v)
				}
			}
			for i, v := range versions {
				version := v
				incompatible := logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: stringValue(version.SPTVersionConstraint)}, activeSPTVersion(workspace))
				disabled := !s.canInstall(version, workspace)
				installed := false
				if workspace != nil && workspace.ActiveLibraryID != nil {
					for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
						if mod.ForgeID != nil && uint64(*mod.ForgeID) == uint64(version.ItemID) && mod.Version != nil && *mod.Version == version.Version {
							installed = true
							break
						}
					}
				}
				ui.Column(c).FillWidth().Gap(4).Padding(10).Radius(6).Border(1, theme.Border).Background(theme.Surface).
					Role(ui.RoleGroup).Label(locales.RegistryDetailVersionGroup(version.Version)).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, locales.RegistryDetailVersion(version.Version)).FontWeight(600)
								if i == 0 && len(s.Versions.Versions) > 0 && version.ID == s.Versions.Versions[0].ID {
									uiapp.MKBadge(c, t, locales.RegistryDetailLatestVersion())
								}
								if version.ContentLength > 0 {
									ui.Row(c).Children(func() {
										ui.Text(c, forgeVersionSize(version.ContentLength)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
									})
								}
								if installed {
									uiapp.MKBadge(c, t, locales.RegistryActionsInstalled())
								}
							})
							if constraint := stringValue(version.SPTVersionConstraint); constraint != "" {
								ui.Row(c).Children(func() {
									badge := uiapp.MKBadge(c, t, locales.RegistryBadgeSpt(constraint))
									if incompatible {
										badge.TextColor(theme.Danger).Background(theme.Danger.Alpha(.10))
									}
								})
							}
							if version.Description != nil && *version.Description != "" {
								ui.Row(c).Children(func() {
									ui.Text(c, *version.Description).FontSize(t.FontSmall).TextColor(theme.TextMuted)
								})
							}
						})
						if s.MatchLocalModID != "" {
							match := ui.Button(c, locales.RegistryActionsMatch()).FontSize(t.FontSmall).Disabled(disabled || installed)
							if match.Clicked() {
								s.matchLocal(c, s.MatchLocalModID, version, workspace)
							}
						}
						b := ui.Button(c, locales.RegistryActionsInstallVersion(version.Version)).FontSize(t.FontSmall).Disabled(disabled)
						if b.Clicked() {
							if incompatible && workspace != nil && workspace.Settings.WarnIncompatibleForgeInstall {
								s.SelectedVersion = &version
								s.PendingLibraryID = *workspace.ActiveLibraryID
								s.ConfirmIncompatible = true
							} else {
								s.install(c, version, workspace)
							}
						}
					})
				})
			}
		})
	}
}

func renderRegistryWarning(c *ui.Context, s *RegistryState, workspace *models.LibraryWorkspace) {
	if !s.ConfirmIncompatible || s.SelectedVersion == nil {
		return
	}
	theme := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Padding(theme.Space(3)).Gap(theme.Space(2)).
		Background(theme.SurfaceHover).Border(1, theme.Border).Role(ui.RoleGroup).Label(locales.RegistryInstallIncompatibleTitle()).Children(func() {
		ui.Text(c, locales.RegistryInstallIncompatiblePrompt()).FillWidth()
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space(2)).Children(func() {
			if uiapp.MKPrimaryButton(c, s.Theme, locales.RegistryInstallIncompatibleConfirm(), uiapp.MKButtonOptions{}).Clicked() {
				s.ConfirmInstall(c, workspace)
			}
			if ui.Button(c, locales.CommonActionCancel()).Clicked() {
				s.ConfirmIncompatible = false
				s.SelectedVersion = nil
				s.PendingLibraryID = ""
			}
		})
	})
}
