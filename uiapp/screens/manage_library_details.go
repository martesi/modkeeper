package screens

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func manageDetailSection(c *ui.Context, title, description string, controls func()) {
	width, _ := c.Size()
	container := ui.Column(c).FillWidth().Gap(6)
	labelWidth := float32(220)
	if width >= 768 {
		container = ui.Row(c).FillWidth().Gap(20).AlignItems(ui.Start)
		labelWidth = 260
	}
	container.Children(func() {
		labelColumn := ui.Column(c).Width(labelWidth).Shrink(0).Gap(4)
		if width < 768 {
			labelColumn = ui.Column(c).FillWidth().Gap(4)
		}
		labelColumn.Children(func() {
			ui.Text(c, title).FontSize(16)
			ui.Text(c, description).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(controls)
	})
}

func manageLibraryDetails(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active bool) {
	width, _ := c.Size()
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
	labelGap, controlsGap, policyPad, policyGap := float32(37), float32(16), float32(14), float32(12)
	if width >= 768 {
		labelGap, controlsGap, policyPad, policyGap = 53, 27, 23, 16
	}
	// Wails stacks the label and control groups with gap-5 at both widths.
	groupGap := float32(20)
	// The narrow stack also gains the trailing section pitch below; give it
	// back from the footer spacer so the footer row stays on its Wails line.
	narrowExtra := float32(0)
	if width < 768 {
		narrowExtra = labelGap + groupGap - controlsGap
	}
	labels := func(trailing float32) {
		column := ui.Column(c).FillWidth().Gap(labelGap)
		if trailing > 0 {
			// Wails keeps mb-7 on the last SectionLabel too; the narrow
			// stack needs that pitch after the labels before the controls.
			column.Padding(0, 0, trailing, 0)
		}
		column.Children(func() {
			for _, section := range []struct{ title, description string }{
				{"Library Identity", identity},
				{"Installation Paths", "Required locations for game files and mod deployments."},
				{"Game Runtime and Deployment", "Choose which runtime reads deployed files and how Modkeeper deploys them."},
			} {
				section := section
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, section.title).FontSize(13).FontWeight(600)
					ui.Text(c, section.description).FontSize(12).TextColor(c.Theme().TextMuted)
				})
			}
		})
	}
	controls := func() {
		ui.Column(c).FillWidth().Gap(controlsGap).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.TextInput(c, name).Label("Rename " + l.Name).Grow(1).MinWidth(0)
				draft := strings.TrimSpace(*name)
				if ui.Button(c, "Save").Label("Save name " + l.Name).Disabled(draft == "" || draft == l.Name).Shrink(0).Clicked() {
					asyncManageLibraryAction(c, s, "rename", func() error {
						_, err := b.RenameLibrary(models.RenameLibraryInput{LibraryID: l.ID, Name: draft})
						return err
					})
				}
			})
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				manageLibraryPath(c, b, s, "Game root", "game", l.GameRoot, l.Name)
				manageLibraryPath(c, b, s, "Library root", "library", l.LibraryRoot, l.Name)
			})
			ui.Column(c).FillWidth().Padding(policyPad).Gap(policyGap).Radius(6).Background(c.Theme().SurfaceHover).Border(1, c.Theme().Border).Children(func() {
				manageLibraryPolicy(c, b, theme, s, l, active, idle, busy)
			})
		})
	}
	if width >= 768 {
		ui.Row(c).FillWidth().Padding(20, 24).Gap(groupGap).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Width(260).Shrink(0).Children(func() { labels(0) })
			ui.Column(c).Grow(1).MinWidth(0).Children(controls)
		})
	} else {
		ui.Column(c).FillWidth().Padding(43, 24).Gap(groupGap).Children(func() {
			labels(labelGap)
			controls()
		})
	}
	footerSpacer := float32(86) - narrowExtra
	footerPad := float32(26)
	if width >= 768 {
		footerSpacer, footerPad = 0, 16
	}
	if footerSpacer > 0 {
		ui.Box(c).FillWidth().Height(footerSpacer)
	}
	ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border)
	ui.Row(c).FillWidth().Wrap().Padding(footerPad, 24).Gap(18).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			rebuild := ui.ButtonBase(c).Label("Rebuild Cache").Tooltip("Rebuild cache").Disabled(!active || !idle || busy).Height(32).Width(140).Padding(6, 10).Radius(4).Border(1, c.Theme().Border).Background(c.Theme().Surface).TextColor(c.Theme().Text).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, librarySyncIcon).Size(14, 14)
					ui.Text(c, "Rebuild Cache")
				})
			})
			if rebuild.Clicked() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(c, s, "rebuild", func() error { _, err := b.RebuildLibraryCache(input); return err })
			}
			if ui.Button(c, "Delete Library").Label("Delete Library " + l.Name).Height(32).TextColor(c.Theme().Danger).Clicked() {
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
			}
		})
		label := "Activate"
		if active {
			label = "Activated"
		}
		if ui.Button(c, label).Label("Activate " + l.Name).Height(32).Disabled(active).Clicked() {
			asyncManageLibraryAction(c, s, "activate", func() error {
				_, err := b.ActivateLibrary(models.ActivateLibraryInput{LibraryID: l.ID})
				return err
			})
		}
	})
	if s.ConfirmDelete && s.Selected == l.ID {
		ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border)
		ui.Column(c).FillWidth().Padding(16, 24).Gap(8).Children(func() {
			ui.Text(c, "Delete "+l.Name+"?").Bold()
			ui.Text(c, "The library entry is removed from Modkeeper.")
			ui.Checkbox(c, &s.DeleteFiles, "Delete library files")
			ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
				if ui.Button(c, "Cancel library deletion").Clicked() {
					s.ConfirmDelete = false
				}
				if ui.Button(c, "Confirm library deletion").Clicked() {
					input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: s.DeleteFiles}
					asyncManageLibraryAction(c, s, "delete-library", func() error { _, err := b.DeleteLibrary(input); return err })
					s.ConfirmDelete = false
				}
			})
		})
	}
}

func manageLibraryPolicy(c *ui.Context, b libraryManager, theme uiapp.Theme, s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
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
	viewportWidth, _ := c.Size()
	controlWidth := float32(320)
	if viewportWidth < 768 {
		controlWidth = 0
	}
	policyField := func(label, accessLabel string, value *string, options []string) {
		if controlWidth > 0 {
			ui.Column(c).Width(controlWidth).Gap(4).Children(func() {
				ui.Text(c, label).FontSize(12)
				control := ui.Select(c, value, options).Width(controlWidth).Disabled(!policyEnabled).Label(accessLabel)
				uiapp.JourneyTraceElement("manage.policy."+strings.ToLower(strings.ReplaceAll(accessLabel, " ", "-")), control)
			})
			return
		}
		uiapp.MKFormField(c, theme, label, "", "", func() {
			control := ui.Select(c, value, options).FillWidth().Disabled(!policyEnabled).Label(accessLabel)
			uiapp.JourneyTraceElement("manage.policy."+strings.ToLower(strings.ReplaceAll(accessLabel, " ", "-")), control)
		}).FillWidth()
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
		save := ui.Button(c, "Save deployment policy").Disabled(!policyEnabled || (runtime == string(l.TargetRuntime) && method == string(l.DeploymentMethod)))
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
