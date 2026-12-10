package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func manageLibraryDetails(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active bool) {
	if s.NameDrafts == nil {
		s.NameDrafts = map[string]*string{}
	}
	if _, ok := s.NameDrafts[l.ID]; !ok {
		name := l.Name
		s.NameDrafts[l.ID] = &name
	}
	name := s.NameDrafts[l.ID]
	identity := "The display name for this library in your dashboard."
	if l.SPTVersion != nil && *l.SPTVersion != "" {
		identity += " · SPT " + *l.SPTVersion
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
				ui.Text(c, "Installation Paths").FontSize(12).FontWeight(600)
				manageLibraryPath(c, b, s, "Game root", "game", l.GameRoot, l.Name)
				manageLibraryPath(c, b, s, "Library root", "library", l.LibraryRoot, l.Name)
			})
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, "Library Identity").FontSize(12).FontWeight(600)
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					ui.TextInput(c, name).Label("Rename " + l.Name).Height(32).Grow(1).MinWidth(0)
					draft := strings.TrimSpace(*name)
					if ui.Button(c, "Save").Label("Save name " + l.Name).Height(32).Disabled(draft == "" || draft == l.Name).Shrink(0).Clicked() {
						asyncManageLibraryAction(c, s, "rename", func() error {
							_, err := b.RenameLibrary(models.RenameLibraryInput{LibraryID: l.ID, Name: draft})
							return err
						})
					}
				})
				ui.Text(c, identity).FontSize(12).TextColor(c.Theme().TextMuted)
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, "Game Runtime and Deployment").FontSize(12).FontWeight(600)
				manageLibraryPolicy(c, b, s, l, active, idle, busy)
			})
		})
	}
	confirmingDelete := s.ConfirmDelete && s.Selected == l.ID
	libraryModalFooter(c).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			rebuild := ui.ButtonBase(c).Label("Rebuild Cache").Tooltip("Rebuild cache").Disabled(!active || !idle || busy || confirmingDelete).Height(32).Width(140).Padding(6, 10).Radius(4).Border(1, c.Theme().Border).Background(c.Theme().Surface).TextColor(c.Theme().Text).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, librarySyncIcon).Size(14, 14)
					ui.Text(c, "Rebuild Cache")
				})
			})
			if rebuild.Clicked() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(c, s, "rebuild", func() error { _, err := b.RebuildLibraryCache(input); return err })
			}
			deleteButton := ui.Button(c, "Delete Library").Label("Delete Library " + l.Name).Height(32).Disabled(confirmingDelete).TextColor(c.Theme().Danger)
			if cancelled {
				deleteButton.Focus(ui.FocusOptions{PreventScroll: true})
			}
			if deleteButton.Clicked() {
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
			}
		})
		if active {
			ui.Text(c, "Active library").FontSize(theme.FontSmall).TextColor(c.Theme().TextMuted)
		}
	})
}

func manageLibraryDeleteConfirmation(c *ui.Context, b libraryManager, s *ManageLibraryState, l *models.LibrarySummary) bool {
	cancelled := false
	manageLibraryBody(c.Key("delete-" + l.ID)).Padding(libraryModalInset).Gap(8).Children(func() {
		ui.Text(c, "Delete "+l.Name+"?").Bold()
		ui.Text(c, "The library entry is removed from Modkeeper.")
		ui.Checkbox(c, &s.DeleteFiles, "Delete library files")
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			if ui.Button(c, "Cancel library deletion").AutoFocus().Clicked() {
				s.ConfirmDelete, s.DeleteFiles, cancelled = false, false, true
			}
			if ui.Button(c, "Confirm library deletion").Clicked() {
				input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: s.DeleteFiles}
				asyncManageLibraryAction(c, s, "delete-library", func() error { _, err := b.DeleteLibrary(input); return err })
				s.ConfirmDelete = false
			}
		})
	})
	return cancelled
}

func manageLibraryPolicy(c *ui.Context, b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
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
		runtime = "linux"
	}
	policyField := func(label, accessLabel string, value *string, options []string) {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(c.Theme().TextMuted)
			control := ui.Select(c, value, options).FillWidth().Height(32).Padding(0, 10).AlignItems(ui.Center).
				FontSize(12).Disabled(!policyEnabled).Label(accessLabel)
			uiapp.JourneyTraceElement("manage.policy."+strings.ToLower(strings.ReplaceAll(accessLabel, " ", "-")), control)
		})
	}
	policyField("Game runtime", "Target runtime", &runtime, []string{"windows", "linux"})
	s.RuntimeDrafts[l.ID] = runtime
	method, ok := s.MethodDrafts[l.ID]
	if s.MethodDrafts == nil {
		s.MethodDrafts = map[string]string{}
	}
	if !ok {
		method = string(l.DeploymentMethod)
	}
	if method == "" {
		method = "copy"
	}
	methods := []string{"copy", "link"}
	if l.DeploymentMethod == models.DeploymentMethodCopyFirst {
		methods = append(methods, string(models.DeploymentMethodCopyFirst))
	}
	policyField("Deployment method", "Deployment method", &method, methods)
	s.MethodDrafts[l.ID] = method
	ui.Column(c).Gap(8).AlignItems(ui.Start).Children(func() {
		if !policyEnabled {
			ui.Text(c, "Deployment policy unavailable for this library state")
		}
		save := ui.Button(c, "Save deployment policy").Height(32).Disabled(!policyEnabled || (runtime == string(l.TargetRuntime) && method == string(l.DeploymentMethod)))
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
