package screens

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

func renderDetail(s *RegistryState, workspace *models.LibraryWorkspace) {
	c := ui.Current()
	d := s.Detail
	t := s.Theme
	theme := c.Theme()
	// The kind badge, Fika badge and Forge link belong to the header block;
	// keeping them as top-level inspector children would add extra section
	// gaps that the browser layout does not have.
	ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
		endpoint := ""
		if workspace != nil {
			endpoint = workspace.Settings.ForgeEndpoint
		}
		registryAvatar(d.Name, d.Kind, d.Thumbnail, endpoint, 48)
		ui.Column().Style(style.Gap(4)).Children(func() {
			ui.Text(d.Name).Style(style.FontSize(t.FontBody + 3))
			ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				kind := locales.RegistryBadgeMod()
				if d.Kind == models.ForgeKindAddon {
					kind = locales.RegistryBadgeAddon()
				}
				uiapp.MKBadge(t, kind)
				if d.FikaCompatibility != nil {
					if *d.FikaCompatibility {
						uiapp.MKBadge(t, locales.RegistryBadgeFika())
					} else {
						uiapp.MKBadge(t, locales.RegistryBadgeFikaIncompatible())
					}
				}
			})
			if d.DetailURL != nil && safeRegistryPage(*d.DetailURL) {
				ui.Link(locales.RegistryActionsViewOnForge(), *d.DetailURL)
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
		ui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space(2)), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.
			Accent.Alpha(.24)), style.Background(style.Palette.
			Accent.Alpha(.08))).
			Role(ui.RoleGroup).Label(locales.RegistryDetailParentRequirements()).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				ui.Row().Children(func() {
					ui.Text(locales.RegistryDetailParentRequirements()).Style(style.FontSize(t.FontSmall), style.FontWeight(600), style.TextColor(style.Palette.Accent))
				})
				ui.Row().Role(ui.RoleGroup).Label(locales.RegistryDetailParentStatusLabel()).Children(func() {
					ui.Text(parentRequirementStatus(s.SelectedItem, workspace)).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
				})
			})
			ui.Row().Role(ui.RoleGroup).Label(locales.RegistryDetailParentRequiredLabel()).Children(func() {
				ui.Text(locales.RegistryDetailParentRequirement(constraint, parentName)).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
			})
			if d.Parent != nil && d.Parent.DetailURL != nil && safeRegistryPage(*d.Parent.DetailURL) {
				ui.Link(locales.RegistryBadgeExtends(parentName), *d.Parent.DetailURL)
			} else {
				ui.Row().Children(func() {
					ui.Text(locales.RegistryBadgeExtends(parentName)).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.Accent))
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space(2)), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).
		Role(ui.RoleGroup).Label(locales.RegistryDetailMatchHeader()).Children(func() {
		ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(locales.RegistryDetailMatchHeader()).Style(style.FontSize(t.FontSmall), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
			ui.ButtonBase().Label(locales.RegistryDetailMatchHelp()).Tooltip(locales.RegistryDetailMatchDescription()).
				Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
					style.Radius(10), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
					style.Hover(style.Background(style.Palette.SurfaceHover)), style.FocusVisible(style.BorderColor(style.Palette.Accent))).
				Children(func() {
					ui.Text("?").Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
				})
		})
		if len(matchable) > 0 {
			var localModLabel ui.Element
			ui.Row().Children(func() {
				localModLabel = ui.Text(locales.RegistryDetailMatchExistingInstallLabel()).Style(style.FontSize(t.FontSmall))
			})
			choice := ui.NewSignal(s.MatchLocalModID)
			selection := ui.SelectBase(choice)
			labelFor := func(id string) string {
				for _, mod := range matchable {
					if mod.ID == id {
						if mod.Version != nil && *mod.Version != "" {
							return locales.RegistryDetailLocalModVersion(mod.Name, *mod.Version)
						}
						return mod.Name
					}
				}
				return locales.RegistryDetailMatchSelectPlaceholder()
			}
			selection.Trigger.Style(style.Width(style.Fill), style.Height(32), style.Padding(4, 8),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).LabelledBy(localModLabel).
				OnChange(func() { s.change(func() { s.MatchLocalModID = choice.Peek() }) }).Children(func() {
				ui.Text(func() string { return labelFor(choice.Get()) }).Style(style.FontSize(t.FontSmall))
			})
			selection.Popup(func(panel ui.Element) {
				panel.Style(style.Padding(4), style.Background(style.Palette.Surface),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border))
				item := func(id string) {
					label := labelFor(id)
					selection.Item(id).Label(label).Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(4)).
						Children(func() { ui.Text(label).Style(style.FontSize(t.FontSmall)) })
				}
				item("")
				for _, mod := range matchable {
					item(mod.ID)
				}
			})
		} else {
			ui.Row().Children(func() {
				ui.Text(locales.RegistryDetailMatchNoLocalMods()).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
			})
		}
	})

	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(8), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.SurfaceHover)).
		Role(ui.RoleGroup).Label(locales.RegistryDetailArchiveSafetyTitle()).Children(func() {
		ui.Text(locales.RegistryDetailArchiveSafetyNote()).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
	})

	if d.Description != nil {
		ui.Text(*d.Description).Selectable()
	}

	if s.Versions != nil {
		// The versions section keeps its own space-y-2 rhythm; the wider
		// section gap applies only between top-level inspector sections.
		ui.Column().Style(style.Width(style.Fill), style.Gap(theme.Space(2))).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				ui.Row().Role(ui.RoleGroup).Label(locales.RegistryDetailVersionsGroup()).Children(func() {
					ui.Text(locales.RegistryDetailVersionsHeader()).Style(style.FontSize(t.FontSmall), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
				})
				ui.Row().Children(func() {
					ui.Text(locales.RegistryDetailVersionCount(len(s.Versions.Versions))).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
				})
			})
			compatibleOnly := ui.NewSignal(s.CompatibleOnly)
			ui.Checkbox(compatibleOnly, locales.RegistryDetailCompatibleOnly()).
				OnChange(func() { s.change(func() { s.CompatibleOnly = compatibleOnly.Peek() }) })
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
				ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).
					Role(ui.RoleGroup).Label(locales.RegistryDetailVersionGroup(version.Version)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(0)).Children(func() {
							ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(locales.RegistryDetailVersion(version.Version)).Style(style.FontWeight(600))
								if i == 0 && len(s.Versions.Versions) > 0 && version.ID == s.Versions.Versions[0].ID {
									uiapp.MKBadge(t, locales.RegistryDetailLatestVersion())
								}
								if version.ContentLength > 0 {
									ui.Row().Children(func() {
										ui.Text(forgeVersionSize(version.ContentLength)).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
									})
								}
								if installed {
									uiapp.MKBadge(t, locales.RegistryActionsInstalled())
								}
							})
							if constraint := stringValue(version.SPTVersionConstraint); constraint != "" {
								ui.Row().Children(func() {
									badge := uiapp.MKBadge(t, locales.RegistryBadgeSpt(constraint))
									if incompatible {
										badge.Style(style.TextColor(style.Palette.Danger)).Style(style.Background(style.Palette.Danger.Alpha(.10)))
									}
								})
							}
							if version.Description != nil && *version.Description != "" {
								ui.Row().Children(func() {
									ui.Text(*version.Description).Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
								})
							}
						})
						if len(matchable) > 0 {
							matchDisabled := disabled || installed || s.MatchLocalModID == ""
							match := uiapp.MKSecondaryButton(t, locales.RegistryActionsMatch(), uiapp.MKButtonOptions{Disabled: matchDisabled}).
								Style(style.Height(32), style.Padding(4, 12), style.NoShrink(true), style.FontSize(t.FontSmall),
									style.FocusVisible(style.BorderColor(style.Palette.Accent)))
							if !matchDisabled {
								match.Style(style.TextColor(style.Palette.Accent), style.BorderColor(style.Palette.Accent.Alpha(.55)),
									style.Hover(style.Background(style.Palette.Accent.Alpha(.10))))
							}
							match.OnClick(func() {
								s.change(func() { s.matchLocal(s.MatchLocalModID, version, workspace) })
							})
						}
						b := uiapp.MKPrimaryButton(t, locales.RegistryActionsInstallVersion(version.Version), uiapp.MKButtonOptions{Disabled: disabled}).
							Style(style.Height(32), style.Padding(4, 12), style.NoShrink(true), style.FontSize(t.FontSmall))
						b.OnClick(func() {
							s.change(func() {
								if incompatible && workspace != nil && workspace.ActiveLibraryID != nil && workspace.Settings.WarnIncompatibleForgeInstall {
									s.SelectedVersion = &version
									s.PendingLibraryID = *workspace.ActiveLibraryID
									s.ConfirmIncompatible = true
								} else {
									s.install(version, workspace)
								}
							})
						})
					})
				})
			}
		})
	}
}

func renderRegistryWarning(s *RegistryState, workspace *models.LibraryWorkspace) {
	c := ui.Current()
	if !s.ConfirmIncompatible || s.SelectedVersion == nil {
		return
	}
	theme := c.Theme()
	ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(theme.Space(3)), style.Gap(theme.Space(2)), style.Background(style.Palette.
		SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border)).Role(ui.RoleGroup).Label(locales.RegistryInstallIncompatibleTitle()).Children(func() {
		ui.Text(locales.RegistryInstallIncompatiblePrompt()).Style(style.Width(style.Fill))
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space(2))).Children(func() {
			uiapp.MKPrimaryButton(s.Theme, locales.RegistryInstallIncompatibleConfirm(), uiapp.MKButtonOptions{}).
				OnClick(func() { s.change(func() { s.ConfirmInstall(workspace) }) })
			ui.Button(locales.CommonActionCancel()).OnClick(func() {
				s.change(func() {
					s.ConfirmIncompatible = false
					s.SelectedVersion = nil
					s.PendingLibraryID = ""
				})
			})
		})
	})
}
