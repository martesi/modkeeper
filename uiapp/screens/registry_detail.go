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
				fullWidth := false
				for _, block := range notes {
					if block.kind == forgeTable || block.kind == forgeCode {
						fullWidth = true
						break
					}
				}
				renderNotes := func() {
					renderForgeBlocks(notes, style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted))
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
							if !fullWidth {
								renderNotes()
							}
						})
						if len(matchable) > 0 {
							renderRegistryMatch(s, workspace, version, matchable, disabled || installed, matched)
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
					// A grid or code block needs the card's full width below Match/Install.
					if fullWidth {
						renderNotes()
					}
				})
			}
		})
	}
}

func renderRegistryMatch(s *RegistryState, workspace *models.LibraryWorkspace, version models.ForgeVersion, mods []models.ModSummary, disabled, matched bool) {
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
	if !disabled {
		match.Style(style.TextColor(style.Palette.Accent), style.BorderColor(style.Palette.Accent.Alpha(.55)),
			style.Hover(style.Background(style.Palette.Accent.Alpha(.10))))
	}
	match.OnClick(func() {
		choice.Set("")
		open.Set(!open.Peek())
	})

	ui.Popover(match, open, func(panel ui.Element) {
		panel.Role(ui.RoleDialog).Label(locales.RegistryDetailMatchVersion(version.Version)).
			Style(style.Width(272), style.Padding(12), style.Gap(10)).
			Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Text(locales.RegistryDetailMatchTitle()).Style(style.Grow(1), style.MinWidth(0), style.FontWeight(600))
					uiapp.MKBadge(t, locales.RegistryDetailVersion(version.Version)).Style(style.NoShrink(true))
					ui.ButtonBase().Label(locales.RegistryDetailMatchHelp()).Tooltip(locales.RegistryDetailMatchDescription()).
						Style(style.Width(20), style.Height(20), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(10), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
							style.Hover(style.Background(style.Palette.SurfaceHover)), style.FocusVisible(style.BorderColor(style.Palette.Accent))).
						Children(func() { ui.Text("?").Style(style.FontSize(t.FontSmall), style.TextColor(style.Palette.TextMuted)) })
				})
				renderRegistryLocalMatchSelect(t, choice, mods)
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Justify(style.End)).Children(func() {
					uiapp.MKSecondaryButton(t, locales.CommonActionCancel(), uiapp.MKButtonOptions{}).
						Style(style.Height(32), style.Padding(4, 12), style.FontSize(t.FontSmall)).
						OnClick(func() { choice.Set(""); open.Set(false) })
					uiapp.MKPrimaryButton(t, locales.RegistryActionsMatch(), uiapp.MKButtonOptions{}).
						Label(locales.RegistryDetailMatchConfirm()).Disabled(func() bool { return choice.Get() == "" }).
						Style(style.Height(32), style.Padding(4, 12), style.FontSize(t.FontSmall)).
						OnClick(func() {
							id := choice.Peek()
							if id != "" {
								open.Set(false)
								s.change(func() { s.confirmRegistryLocalMatch(id, version, workspace) })
							}
						})
				})
			})
	}, ui.Placement{Side: ui.SideBottom, Align: style.End})
}

func renderRegistryLocalMatchSelect(t uiapp.MKTheme, choice *ui.Signal[string], mods []models.ModSummary) {
	labelFor := func(mod models.ModSummary) string {
		if mod.Version != nil && *mod.Version != "" {
			return locales.RegistryDetailLocalModVersion(mod.Name, *mod.Version)
		}
		return mod.Name
	}
	selectedLabel := func() string {
		selected := choice.Get()
		for _, mod := range mods {
			if mod.ID == selected {
				return labelFor(mod)
			}
		}
		return locales.RegistryDetailMatchSelectPlaceholder()
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		label := locales.RegistryDetailMatchExistingInstallLabel()
		ui.Text(label).Style(style.FontSize(t.FontSmall), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
		selectField := ui.SelectBase(choice)
		selectField.Trigger.Label(label).Value(selectedLabel).
			Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10), style.Gap(8), style.Radius(6),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface),
				style.Align(style.Center), style.Justify(style.SpaceBetween), style.Focused(style.BorderColor(style.Palette.Accent))).
			Children(func() {
				ui.Text(selectedLabel).Tooltip(selectedLabel).
					Style(style.FontSize(t.FontSmall), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				ui.Icon(selectChevronIcon).
					Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
		selectField.Popup(func(panel ui.Element) {
			// The list overlaps the footer. Paint an opaque surface so
			// the controls behind the open list cannot show through it.
			panel.Style(style.Padding(4), style.Radius(6), style.Background(asColor(t.Surface|0xff)),
				style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Scroll))
			for _, mod := range mods {
				label := labelFor(mod)
				selectField.Item(mod.ID).Label(label).
					Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(4),
						style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).
					Children(func() {
						ui.Text(label).Tooltip(label).
							Style(style.FontSize(t.FontSmall), style.Width(style.Fill), style.MinWidth(0), style.MaxLines(2), style.Ellipsis("…"))
					})
			}
		}, ui.Placement{MatchWidth: true, Offset: 4})
	})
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
