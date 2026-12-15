package screens

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/icons"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

func renderDetail(s *RegistryState, workspace *models.LibraryWorkspace) {
	d := s.Detail
	t := s.Theme

	ui.Row().Style(style.Width(style.Fill), style.Gap(14), style.Align(style.Center)).Children(func() {
		endpoint := ""
		if workspace != nil {
			endpoint = workspace.Settings.ForgeEndpoint
		}
		registryAvatar(d.Name, d.Kind, d.Thumbnail, endpoint, 44)
		ui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(0)).Children(func() {
			ui.Text(d.Name).Style(style.FontSize(16), style.FontWeight(600), style.Width(style.Fill))
			ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				if d.Kind == models.ForgeKindAddon {
					uiapp.MKBadge(t, locales.RegistryBadgeAddon())
				}
				if d.FikaCompatibility != nil {
					if *d.FikaCompatibility {
						uiapp.MKBadge(t, locales.RegistryBadgeFika())
					} else {
						uiapp.MKBadge(t, locales.RegistryBadgeFikaIncompatible())
					}
				}
			})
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
		ui.Column().Style(style.Width(style.Fill), style.Gap(registryThemeSnapshot().Space(2)), style.Padding(10), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.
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

	if s.matchDurabilityWarning != nil && *s.matchDurabilityWarning == s.openGeneration {
		warning := asColor(t.Warning)
		ui.Column().Style(style.Width(style.Fill), style.Padding(8), style.Radius(6), style.BorderWidth(1),
			style.BorderColor(warning.Alpha(.45)), style.Background(warning.Alpha(.10))).Children(func() {
			ui.Text(locales.RegistryDetailMatchDurabilityUnconfirmed()).Style(style.FontSize(t.FontSmall))
		})
	}

	if d.Description != nil {
		renderForgeDescription(*d.Description)
	}

	if s.Versions != nil && len(s.Versions.Versions) > 0 {
		ui.Column().AccessHidden(s.scroll.sheet).Role(ui.RoleGroup).Label(locales.RegistryDetailVersionsGroup()).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Text(locales.RegistryDetailVersionsHeader()).Style(style.FontSize(t.FontSmall), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
			for i, v := range s.Versions.Versions {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(8, 12), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center)).Children(func() {
					ui.Text(locales.RegistryDetailVersion(v.Version)).Style(style.Font("monospace"), style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if i == 0 {
						uiapp.MKBadge(t, locales.RegistryDetailLatestVersion())
					}
					ui.Box().Style(style.Grow(1))
					if constraint := stringValue(v.SPTVersionConstraint); constraint != "" {
						ui.Text(locales.RegistryBadgeSpt(constraint)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					}
				})
			}
		})
	}
}

func renderReleases(s *RegistryState, workspace *models.LibraryWorkspace, scrim ui.Element, closeSheet *ui.Element, open *ui.Signal[bool]) {
	t := s.Theme
	matchable := make([]models.ModSummary, 0)
	if workspace != nil && workspace.ActiveLibraryID != nil {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			matchable = append(matchable, mod)
		}
	}

	if s.Versions != nil {
		versions := s.Versions.Versions
		compatibleOnly := ui.NewSignal(s.CompatibleOnly)
		sptVersion := activeSPTVersion(workspace)
		incompatibleVersions := make([]bool, len(versions))
		compatibleCount := len(versions)
		for i, version := range versions {
			incompatibleVersions[i] = logic.IsForgeVersionIncompatible(logic.ForgeVersion{SPTVersionConstraint: stringValue(version.SPTVersionConstraint)}, sptVersion)
			if incompatibleVersions[i] {
				compatibleCount--
			}
		}
		ui.Row().Style(style.PaddingX(20), style.PaddingY(12), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border), style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(locales.RegistryDetailSelectRelease()).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.NoShrink(true))
				ui.Text(func() string {
					if compatibleOnly.Get() {
						return locales.RegistryDetailVersionCount(compatibleCount)
					}
					return locales.RegistryDetailVersionCount(len(versions))
				}).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MinWidth(0), style.Ellipsis("…"))
			})
			ui.Switch(compatibleOnly, locales.RegistryDetailCompatibleOnly()).Style(style.Reverse(true), style.FontSize(11), style.FontWeight(500)).OnChange(func() {
				s.mu.Lock()
				s.CompatibleOnly = compatibleOnly.Peek()
				s.mu.Unlock()
			})
			closeLabel := locales.RegistryDetailCloseVersions()
			*closeSheet = ui.ButtonBase().Label(closeLabel).Tooltip(closeLabel).
				Style(style.Width(24), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
					style.Radius(4), style.Hover(style.Background(style.Palette.SurfaceHover))).
				Children(func() {
					ui.Icon(registryCloseIcon).Style(style.Width(15), style.Height(15), style.TextColor(style.Palette.TextMuted)).AccessHidden(true)
				}).OnShortcut(0, ui.KeyEscape, func() { open.Set(false) }).OnClick(func() { open.Set(false) })
		})
		ui.ScrollView().TrackScroll(s.scroll.releases).Label(locales.RegistryDetailSelectRelease()).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(16)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				for i, version := range versions {
					incompatible := incompatibleVersions[i]
					disabled := !s.canInstall(version, workspace)
					installed, matched := false, false
					if workspace != nil && workspace.ActiveLibraryID != nil {
						for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
							if mod.ForgeID != nil && *mod.ForgeID == uint64(version.ItemID) && mod.Version != nil && *mod.Version == version.Version {
								installed = true
								if mod.ForgeKind != nil && *mod.ForgeKind == version.Kind &&
									mod.ForgeVersionID != nil && *mod.ForgeVersionID == uint64(version.ID) {
									matched = true
									break
								}
							}
						}
					}
					var notes []forgeDescriptionBlock
					if version.Description != nil {
						notes = parseForgeDescription(*version.Description)
					}
					ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Padding(14), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).
						Role(ui.RoleGroup).Label(locales.RegistryDetailVersionGroup(version.Version)).
						Hidden(func() bool { return incompatible && compatibleOnly.Get() }).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(0)).Children(func() {
								ui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
									ui.Text(locales.RegistryDetailVersion(version.Version)).Style(style.Font("monospace"), style.FontSize(13), style.FontWeight(600))
									if i == 0 {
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
							})
							if len(matchable) > 0 {
								renderRegistryMatch(s, workspace, version, matchable, disabled || installed, matched, scrim)
							}
							b := uiapp.MKPrimaryButton(t, locales.RegistryActionsInstallVersion(version.Version), uiapp.MKButtonOptions{Disabled: disabled}).
								Style(style.Height(32), style.Padding(4, 12), style.NoShrink(true), style.FontSize(t.FontSmall))
							if s.returnInstall != 0 && s.returnInstall == version.ID {
								b.AutoFocus(ui.FocusOptions{PreventScroll: true})
							}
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
						renderForgeBlocks(notes, style.FontSize(12), style.LineHeight(16.0/12), style.TextColor(style.Palette.TextMuted))
					})
				}
			})
		})
	}
}

func renderRegistryMatch(s *RegistryState, workspace *models.LibraryWorkspace, version models.ForgeVersion, mods []models.ModSummary, disabled, matched bool, scrim ui.Element) {
	t := s.Theme
	if matched {
		uiapp.MKSecondaryButton(t, locales.RegistryActionsMatched(), uiapp.MKButtonOptions{Disabled: true}).
			Label(locales.RegistryDetailMatchedVersion(version.Version)).
			Style(style.Height(32), style.Padding(4, 12), style.NoShrink(true), style.FontSize(t.FontSmall))
		return
	}
	open, choice := ui.NewSignal(false), ui.NewSignal("")
	match := uiapp.MKSecondaryButton(t, locales.RegistryActionsMatch(), uiapp.MKButtonOptions{Disabled: disabled}).
		Label(locales.RegistryDetailMatchVersion(version.Version)).HasPopup(ui.PopupDialog).Expanded(open).
		Style(style.Height(32), style.Padding(4, 12), style.NoShrink(true), style.FontSize(t.FontSmall),
			style.FocusVisible(style.BorderColor(style.Palette.Accent)))
	match.OnClick(func() {
		choice.Set("")
		open.Set(!open.Peek())
	})

	ui.Popover(match, open, func(panel ui.Element) {
		// Popover normally passes an outside press through. In a nested
		// dialog that could install a version or close two layers at once.
		// Keep the rail and title bar outside this Registry-only shield.
		ui.Overlay(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Bottom(0), style.Right(0)).
				AccessHidden(true).HitTest(func(x, y float32, _ ui.Rect) bool {
				p := ui.Point{X: x, Y: y}
				return scrim.LayoutBounds().Contains(p) && !panel.LayoutBounds().Contains(p)
			}).OnClick(func() {
				open.Set(false)
				match.Focus(ui.FocusOptions{PreventScroll: true})
			})
		})
		panel.Role(ui.RoleDialog).Label(locales.RegistryDetailMatchVersion(version.Version)).
			Style(style.Width(272), style.Padding(12), style.Gap(10)).
			Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(locales.RegistryDetailMatchTitle()).Style(style.FontSize(t.FontSmall), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.FontWeight(600))
					ui.ButtonBase().Label(locales.RegistryDetailMatchHelp()).Tooltip(locales.RegistryDetailMatchDescription()).
						Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Transparent),
							style.Hover(style.Background(style.Palette.SurfaceHover)), style.FocusVisible(style.BorderColor(style.Palette.Accent))).
						Children(func() {
							ui.Icon(icons.MaterialHelp).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.TextMuted))
						})
					ui.Box().Style(style.Grow(1))
					uiapp.MKBadge(t, locales.RegistryDetailVersion(version.Version)).Style(style.NoShrink(true))
				})
				visibleChoice := renderRegistryMatchPicker(t, workspace, choice, mods)
				ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(8), style.Align(style.Center), style.Justify(style.End)).Children(func() {
					uiapp.MKSecondaryButton(t, locales.CommonActionCancel(), uiapp.MKButtonOptions{}).
						Style(style.Height(32), style.Padding(4, 12), style.FontSize(t.FontSmall)).
						OnClick(func() { choice.Set(""); open.Set(false) })
					uiapp.MKPrimaryButton(t, locales.RegistryActionsMatch(), uiapp.MKButtonOptions{}).
						Label(locales.RegistryDetailMatchConfirm()).Disabled(func() bool { return visibleChoice.Get() == "" }).
						Style(style.Height(32), style.Padding(4, 12), style.FontSize(t.FontSmall)).
						OnClick(func() {
							id := visibleChoice.Peek()
							if id != "" {
								open.Set(false)
								s.change(func() { s.confirmRegistryLocalMatch(id, version, workspace) })
							}
						})
				})
			})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End})
}

func renderRegistryWarning(s *RegistryState, workspace *models.LibraryWorkspace) {
	if !s.ConfirmIncompatible || s.SelectedVersion == nil {
		return
	}
	theme := registryThemeSnapshot()
	ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(theme.Space(3)), style.Gap(theme.Space(2)), style.Background(style.Palette.
		SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.
		Border)).Role(ui.RoleGroup).Label(locales.RegistryInstallIncompatibleTitle()).Children(func() {
		ui.Text(locales.RegistryInstallIncompatiblePrompt()).Style(style.Width(style.Fill))
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(theme.Space(2))).Children(func() {
			uiapp.MKPrimaryButton(s.Theme, locales.RegistryInstallIncompatibleConfirm(), uiapp.MKButtonOptions{}).
				OnClick(func() { s.change(func() { s.ConfirmInstall(workspace) }) })
			ui.Button(locales.CommonActionCancel()).OnClick(func() { s.change(s.cancelRegistryWarning) })
		})
	})
}
