package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func manageLibraryDetails(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active bool) {
	messages := locales.In(c.Locale())
	if s.NameDrafts == nil {
		s.NameDrafts = map[string]*string{}
	}
	if _, ok := s.NameDrafts[l.ID]; !ok {
		name := l.Name
		s.NameDrafts[l.ID] = &name
	}
	name := s.NameDrafts[l.ID]
	identity := messages.LibraryManageIdentityDescription()
	if l.SPTVersion != nil && *l.SPTVersion != "" {
		identity = messages.LibraryManageIdentityVersion(*l.SPTVersion)
	}
	idle := s.Idle
	busy := s.Busy
	if session, ok := b.(interface{ SessionState() *uiapp.SessionState }); ok {
		if state := session.SessionState(); state != nil {
			busy = false
			for _, attempt := range state.TaskAttempts() {
				if attempt.LibraryID == l.ID && !attempt.Completed {
					busy = true
					break
				}
			}
			idle = !busy
		}
	}
	cancelled := false
	if s.ConfirmDelete && s.Selected == l.ID {
		cancelled = manageLibraryDeleteConfirmation(c, b, s, l)
	} else {
		manageLibraryBody(c.Key(l.ID)).Padding(libraryModalInset).Gap(16).Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, messages.LibraryManagePathsSection()).FontSize(12).FontWeight(600)
				manageLibraryPath(c, b, s, messages.LibraryManageGameRootLabel(), messages.LibraryManageCopyGamePath(l.Name), messages.LibraryManageOpenGamePath(l.Name), l.GameRoot)
				manageLibraryPath(c, b, s, messages.LibraryManageLibraryRootLabel(), messages.LibraryManageCopyLibraryPath(l.Name), messages.LibraryManageOpenLibraryPath(l.Name), l.LibraryRoot)
			})
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, messages.LibraryManageIdentitySection()).FontSize(12).FontWeight(600)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.TextInput(c, name).Label(messages.LibraryManageRename(l.Name)).Height(32).Grow(1).MinWidth(0)
					draft := strings.TrimSpace(*name)
					if ui.Button(c, messages.LibraryManageSaveName()).Label(messages.LibraryManageSaveLibraryName(l.Name)).Height(32).Disabled(draft == "" || draft == l.Name).Shrink(0).Clicked() {
						asyncManageLibraryAction(c, s, "rename", func() error {
							_, err := b.RenameLibrary(models.RenameLibraryInput{LibraryID: l.ID, Name: draft})
							return err
						})
					}
				})
				ui.Text(c, identity).FontSize(12).TextColor(c.Theme().TextMuted)
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, messages.LibraryManageDeploymentPolicySection()).FontSize(12).FontWeight(600)
				manageLibraryPolicy(c, b, s, l, active, idle, busy)
			})
		})
	}
	confirmingDelete := s.ConfirmDelete && s.Selected == l.ID
	libraryModalFooter(c).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			rebuild := ui.ButtonBase(c).Label(messages.LibraryManageRebuildCache()).Tooltip(messages.LibraryManageRebuildCacheTooltip()).Disabled(!active || !idle || busy || confirmingDelete).Height(32).Width(140).Padding(6, 10).Radius(4).Border(1, c.Theme().Border).Background(c.Theme().Surface).TextColor(c.Theme().Text).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, librarySyncIcon).Size(14, 14)
					ui.Text(c, messages.LibraryManageRebuildCache())
				})
			})
			if rebuild.Clicked() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(c, s, "rebuild", func() error { _, err := b.RebuildLibraryCache(input); return err })
			}
			deleteButton := ui.Button(c, messages.LibraryManageDeleteLibrary()).Label(messages.LibraryManageDeleteLibraryNamed(l.Name)).Height(32).Disabled(confirmingDelete).TextColor(c.Theme().Danger)
			if cancelled {
				deleteButton.Focus(ui.FocusOptions{PreventScroll: true})
			}
			if deleteButton.Clicked() {
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
			}
		})
		if active {
			ui.Text(c, messages.LibraryManageActiveLibrary()).FontSize(theme.FontSmall).TextColor(c.Theme().TextMuted)
		} else if ui.PrimaryButton(c, messages.LibraryManageSwitchLibrary()).Height(32).Disabled(s.activating || confirmingDelete).Clicked() {
			s.activating = true
			id := l.ID
			asyncManageLibraryAction(c, s, "activate", func() error {
				_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: id})
				s.mu.Lock()
				s.activating = false
				s.mu.Unlock()
				return err
			})
		}
	})
}

func manageLibraryDeleteConfirmation(c *ui.Context, b libraryManager, s *ManageLibraryState, l *models.LibrarySummary) bool {
	messages := locales.In(c.Locale())
	cancelled := false
	manageLibraryBody(c.Key("delete-" + l.ID)).Padding(libraryModalInset).Gap(8).Children(func() {
		ui.Text(c, messages.LibraryManageDeleteLibraryTitle(l.Name)).Bold()
		ui.Text(c, messages.LibraryManageDeleteLibraryDescription())
		ui.Checkbox(c, &s.DeleteFiles, messages.LibraryManageDeleteLibraryFiles())
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			if ui.Button(c, messages.LibraryManageCancelDeletion()).AutoFocus().Clicked() {
				s.ConfirmDelete, s.DeleteFiles, cancelled = false, false, true
			}
			if ui.Button(c, messages.LibraryManageConfirmDeletion()).Clicked() {
				input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: s.DeleteFiles}
				asyncManageLibraryAction(c, s, "delete-library", func() error { _, err := b.DeleteLibrary(input); return err })
				s.ConfirmDelete = false
			}
		})
	})
	return cancelled
}

type policyOption struct {
	value string
	label string
}

var selectChevronIcon = libraryIcon(`<path d="m6 9 6 6 6-6"/>`)

func manageLibraryPolicy(c *ui.Context, b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
	messages := locales.In(c.Locale())
	known := !l.PolicyUncertain && l.TargetRuntime != "" && l.DeploymentMethod.Valid()
	policyEnabled := active && idle && !busy && known
	runtime, ok := s.RuntimeDrafts[l.ID]
	if s.RuntimeDrafts == nil {
		s.RuntimeDrafts = map[string]string{}
	}
	if !ok {
		runtime = string(l.TargetRuntime)
	}
	if runtime == "" {
		runtime = string(models.TargetLinux)
	}
	policyField := func(trace, label, accessLabel string, value *string, options []policyOption) {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			palette := c.Theme()
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(palette.TextMuted)
			selectField := ui.SelectBase(c, value)
			selected := messages.LibraryManageUnknownPolicyOption()
			for _, option := range options {
				if option.value == *value {
					selected = option.label
					break
				}
			}
			control := selectField.Trigger.FillWidth().Height(32).Padding(0, 10).
				Radius(6).Border(1, palette.Border).Background(palette.Surface).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).
				Disabled(!policyEnabled).Label(accessLabel).Value(selected)
			if control.Focused() {
				control.BorderColor(palette.Accent)
			}
			control.Children(func() {
				ui.Text(c, selected).FontSize(12).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				ui.Icon(c, selectChevronIcon).Size(12, 12).TextColor(palette.TextMuted).Shrink(0)
			})
			selectField.Popup(func(panel ui.Element) {
				panel.Padding(4).Radius(6).Border(1, palette.Border).Background(palette.Surface)
				for _, option := range options {
					item := selectField.Item(option.value).Label(option.label).Padding(6, 10).Radius(4)
					if item.Highlighted() {
						item.Background(palette.Accent).TextColor(palette.AccentText)
					}
					item.Children(func() { ui.Text(c, option.label).FontSize(12).SingleLine() })
				}
			})
			uiapp.JourneyTraceElement(trace, control)
		})
	}
	policyField("manage.policy.target-runtime", messages.LibraryManageGameRuntime(), messages.LibraryManageTargetRuntime(), &runtime, []policyOption{
		{string(models.TargetWindows), messages.LibraryManageWindowsRuntime()},
		{string(models.TargetLinux), messages.LibraryManageLinuxRuntime()},
	})
	s.RuntimeDrafts[l.ID] = runtime
	method, ok := s.MethodDrafts[l.ID]
	if s.MethodDrafts == nil {
		s.MethodDrafts = map[string]string{}
	}
	if !ok {
		method = string(l.DeploymentMethod)
	}
	if method == "" {
		method = string(models.DeploymentMethodCopy)
	}
	methods := []policyOption{
		{string(models.DeploymentMethodCopy), messages.LibraryManageCopyMethod()},
		{string(models.DeploymentMethodLink), messages.LibraryManageLinkMethod()},
	}
	if l.DeploymentMethod == models.DeploymentMethodCopyFirst {
		methods = append(methods, policyOption{string(models.DeploymentMethodCopyFirst), messages.LibraryManageLegacyCopyFirst()})
	}
	policyField("manage.policy.deployment-method", messages.LibraryManageDeploymentMethodLabel(), messages.LibraryManageDeploymentMethodLabel(), &method, methods)
	s.MethodDrafts[l.ID] = method
	ui.Column(c).Gap(8).AlignItems(ui.Start).Children(func() {
		if !policyEnabled {
			ui.Text(c, messages.LibraryManagePolicyUnavailable())
		}
		save := ui.Button(c, messages.LibraryManageSaveDeploymentPolicy()).Height(32).Disabled(!policyEnabled || (runtime == string(l.TargetRuntime) && method == string(l.DeploymentMethod)))
		uiapp.JourneyTraceElement("manage.save-policy", save)
		uiapp.JourneyTrace("manage.policy-state", map[string]any{
			"hostRuntime": string(l.HostRuntime), "targetRuntime": string(l.TargetRuntime),
			"deploymentMethod": string(l.DeploymentMethod), "policyUncertain": l.PolicyUncertain,
			"active": active, "idle": idle, "enabled": policyEnabled,
			"draftTargetRuntime": runtime, "draftDeploymentMethod": method,
		})
		if save.Clicked() {
			input := models.SetDeploymentPolicyInput{LibraryID: l.ID, TargetRuntime: models.TargetRuntime(runtime), DeploymentMethod: models.DeploymentMethod(method)}
			asyncManageLibraryAction(c, s, "policy", func() error { _, err := b.SetDeploymentPolicy(input); return err })
		}
	})
}
