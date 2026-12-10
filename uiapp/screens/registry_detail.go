package screens

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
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
				uiapp.MKBadge(c, t, string(d.Kind))
				if d.FikaCompatibility != nil {
					if *d.FikaCompatibility {
						uiapp.MKBadge(c, t, "Fika compatible")
					} else {
						uiapp.MKBadge(c, t, "No Fika compatibility")
					}
				}
			})
			if d.DetailURL != nil && safeRegistryPage(*d.DetailURL) {
				ui.Link(c, "Open on Forge", *d.DetailURL)
			}
		})
	})
	if d.Kind == models.ForgeKindAddon && (d.IsDetached == nil || !*d.IsDetached) {
		parentName := "Parent Mod"
		if d.Parent != nil && d.Parent.Name != "" {
			parentName = d.Parent.Name
		}
		constraint := "*"
		if d.ModVersionConstraint != nil && strings.TrimSpace(*d.ModVersionConstraint) != "" {
			constraint = *d.ModVersionConstraint
		}
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Padding(10).Radius(6).
			Border(1, theme.Accent.Alpha(.24)).Background(theme.Accent.Alpha(.08)).
			Label("registry.parent.panel").Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Label("registry.parent.heading").Children(func() {
					ui.Text(c, "Parent Mod Requirement").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.Accent)
				})
				ui.Row(c).Label("registry.parent.status").Children(func() {
					ui.Text(c, parentRequirementStatus(s.SelectedItem, workspace)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Row(c).Label("registry.parent.require").Children(func() {
				ui.Text(c, "Requires: "+parentName+" ("+constraint+")").FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
			if d.Parent != nil && d.Parent.DetailURL != nil && safeRegistryPage(*d.Parent.DetailURL) {
				ui.Link(c, "Extends "+parentName, *d.Parent.DetailURL)
			} else {
				ui.Row(c).Label("registry.parent.link").Children(func() {
					ui.Text(c, "Extends "+parentName).FontSize(t.FontSmall).TextColor(theme.Accent)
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
		Label("registry.match.panel").Children(func() {
		ui.Row(c).Label("registry.match.heading").Children(func() {
			ui.Text(c, "MATCH EXISTING INSTALL").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
		})
		ui.Row(c).Label("registry.match.description").Children(func() {
			ui.Text(c, "Choose a local mod to record its Forge identity and version. This does not download or change files.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
		})
		if len(matchable) > 0 {
			ui.Row(c).Label("registry.match.label").Children(func() {
				ui.Text(c, "Local mod").FontSize(t.FontSmall)
			})
			selection := ui.SelectBase(c, &s.MatchLocalModID)
			selection.Trigger.FillWidth().Height(32).Padding(4, 8).Border(1, theme.Border).Radius(6).Label("registry.match.select").Children(func() {
				label := "Select a local mod..."
				for _, mod := range matchable {
					if mod.ID == s.MatchLocalModID {
						label = mod.Name
						if mod.Version != nil && *mod.Version != "" {
							label += " — v" + *mod.Version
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
					label := "Select a local mod..."
					for _, mod := range matchable {
						if mod.ID == id {
							label = mod.Name
							if mod.Version != nil && *mod.Version != "" {
								label += " — v" + *mod.Version
							}
							break
						}
					}
					item := selection.Item(id).FillWidth().Padding(6, 8).Radius(4)
					item.Children(func() { ui.Text(c, label).FontSize(t.FontSmall) })
				}
			})
		} else {
			ui.Row(c).Label("registry.match.empty").Children(func() {
				ui.Text(c, "No local mods to match.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
			})
		}
	})

	ui.Row(c).FillWidth().Gap(8).Padding(8).Radius(6).Border(1, theme.Border).Background(theme.SurfaceHover).
		Label("registry.archive.note").Children(func() {
		ui.Text(c, "Archive structure and safety are verified locally upon download.").FontSize(t.FontSmall).TextColor(theme.TextMuted)
	})

	if d.Description != nil {
		ui.Text(c, *d.Description).Selectable()
	}

	if s.Versions != nil {
		// The versions section keeps its own space-y-2 rhythm; the wider
		// section gap applies only between top-level inspector sections.
		ui.Column(c).FillWidth().Gap(theme.Space(2)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Label("registry.versions.heading").Children(func() {
					ui.Text(c, "VERSIONS & COMPATIBILITY").FontSize(t.FontSmall).FontWeight(600).TextColor(theme.TextMuted)
				})
				ui.Row(c).Label("registry.version.count").Children(func() {
					ui.Text(c, fmt.Sprintf("%d version(s)", len(s.Versions.Versions))).FontSize(t.FontSmall).TextColor(theme.TextMuted)
				})
			})
			ui.Checkbox(c, &s.CompatibleOnly, "Compatible versions only")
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
					Label(fmt.Sprintf("registry.version.row.%d", i)).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
							ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, "v"+version.Version).FontWeight(600)
								if i == 0 && len(s.Versions.Versions) > 0 && version.ID == s.Versions.Versions[0].ID {
									uiapp.MKBadge(c, t, "Latest")
								}
								if version.ContentLength > 0 {
									ui.Row(c).Label(fmt.Sprintf("registry.version.size.%d", i)).Children(func() {
										ui.Text(c, forgeVersionSize(version.ContentLength)).FontSize(t.FontSmall).TextColor(theme.TextMuted)
									})
								}
								if installed {
									uiapp.MKBadge(c, t, "Installed")
								}
							})
							if constraint := stringValue(version.SPTVersionConstraint); constraint != "" {
								ui.Row(c).Label(fmt.Sprintf("registry.version.constraint.%d", i)).Children(func() {
									badge := uiapp.MKBadge(c, t, "SPT "+constraint)
									if incompatible {
										badge.TextColor(theme.Danger).Background(theme.Danger.Alpha(.10))
									}
								})
							}
							if version.Description != nil && *version.Description != "" {
								ui.Row(c).Label(fmt.Sprintf("registry.version.description.%d", i)).Children(func() {
									ui.Text(c, *version.Description).FontSize(t.FontSmall).TextColor(theme.TextMuted)
								})
							}
						})
						if s.MatchLocalModID != "" {
							match := ui.Button(c, "Match").FontSize(t.FontSmall).Disabled(disabled || installed)
							if match.Clicked() {
								s.matchLocal(c, s.MatchLocalModID, version, workspace)
							}
						}
						b := ui.Button(c, "Install "+version.Version).FontSize(t.FontSmall).Disabled(disabled)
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
		Background(theme.SurfaceHover).Border(1, theme.Border).Role(ui.RoleGroup).Label("Compatibility warning").Children(func() {
		ui.Text(c, "This version may not support your SPT version. Install anyway?").FillWidth()
		ui.Row(c).FillWidth().Wrap().Gap(theme.Space(2)).Children(func() {
			if uiapp.MKPrimaryButton(c, s.Theme, "Install anyway", uiapp.MKButtonOptions{}).Clicked() {
				s.ConfirmInstall(c, workspace)
			}
			if ui.Button(c, "Cancel").Clicked() {
				s.ConfirmIncompatible = false
				s.SelectedVersion = nil
				s.PendingLibraryID = ""
			}
		})
	})
}
