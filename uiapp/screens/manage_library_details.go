package screens

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func manageLibraryDetails(c *ui.Context, b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, active, unsaved bool) {
	messages := locales.In(c.Locale())
	if s.NameDrafts == nil {
		s.NameDrafts = map[string]*string{}
	}
	if _, ok := s.NameDrafts[l.ID]; !ok {
		name := l.Name
		s.NameDrafts[l.ID] = &name
	}
	name := s.NameDrafts[l.ID]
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
	confirmingDelete := s.ConfirmDelete && s.Selected == l.ID

	cancelled := false
	if confirmingDelete {
		cancelled = manageLibraryDeleteConfirmation(c, b, s, l)
	} else {
		manageLibraryBody(c.Key(l.ID)).Padding(libraryModalInset).Gap(16).Children(func() {
			manageLibraryPaths(c, func() {
				manageLibraryPath(c, b, s, messages.LibraryManageGamePath(), messages.LibraryManageCopyGamePath(l.Name), messages.LibraryManageOpenGamePath(l.Name), l.GameRoot)
				manageLibraryPath(c, b, s, messages.LibraryManageLibraryRootLabel(), messages.LibraryManageCopyLibraryPath(l.Name), messages.LibraryManageOpenLibraryPath(l.Name), l.LibraryRoot)
			})
			ui.Field(c, messages.LibraryManageLibraryName(), func() {
				ui.TextInput(c, name).Label(messages.LibraryManageRename(l.Name)).Height(32).
					FillWidth().Disabled(s.saving || s.activating)
			}).FillWidth().Gap(4)
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, messages.LibraryManageDeploymentPolicySection()).FontSize(12).FontWeight(600)
				manageLibraryPolicy(c, s, l, active, idle, busy)
			})
		})
	}
	confirmingDelete = s.ConfirmDelete && s.Selected == l.ID
	libraryModalFooter(c).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			rebuildDisabled := !active || !idle || busy || confirmingDelete || s.saving || s.activating
			rebuild := ui.ButtonBase(c).Label(messages.LibraryManageRebuildCache()).Tooltip(messages.LibraryManageRebuildCacheTooltip()).
				Disabled(rebuildDisabled).Height(32).Width(140).Padding(6, 10).Radius(4).Border(1, c.Theme().Border).
				Background(c.Theme().Surface).TextColor(c.Theme().Text)
			if !rebuildDisabled && rebuild.Hovered() {
				rebuild.Background(c.Theme().SurfaceHover)
			}
			rebuild.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, librarySyncIcon).Size(14, 14)
					ui.Text(c, messages.LibraryManageRebuildCache()).FontSize(12).SingleLine()
				})
			})
			if rebuild.Clicked() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(c, s, "rebuild", func() error { _, err := b.RebuildLibraryCache(input); return err })
			}
			deleteButton := ui.Button(c, messages.LibraryManageDeleteLibrary()).Label(messages.LibraryManageDeleteLibraryNamed(l.Name)).Height(32).Disabled(confirmingDelete || s.saving || s.activating).TextColor(c.Theme().Danger)
			if cancelled {
				deleteButton.Focus(ui.FocusOptions{PreventScroll: true})
			}
			if deleteButton.Clicked() {
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
			}
		})
		draft := strings.TrimSpace(*name)
		nameChanged := draft != l.Name
		policyDirty := active && s.policyChanged(l)
		policyChanged := policyDirty && idle && !busy
		ui.Row(c).Wrap().Gap(8).Children(func() {
			if !active {
				activate := ui.Button(c, messages.LibraryManageActivateLibrary()).Height(32).Shrink(0).
					Disabled(s.activating || s.saving || unsaved || confirmingDelete)
				if unsaved {
					activate.Tooltip(messages.LibraryManageSaveBeforeActivation())
				}
				if activate.Clicked() {
					s.activateLibrary(c, b, l.ID)
				}
			}
			saveLabel := messages.LibraryManageSaveName()
			if s.saving {
				saveLabel = messages.LibraryManageSavingSettings()
			}
			save := ui.PrimaryButton(c, saveLabel).Height(32).Disabled(s.saving || s.activating || confirmingDelete ||
				draft == "" || (policyDirty && !policyChanged) || (!nameChanged && !policyChanged))
			uiapp.JourneyTraceElement("manage.save-settings", save)
			if save.Clicked() {
				var rename *models.RenameLibraryInput
				if nameChanged {
					rename = &models.RenameLibraryInput{LibraryID: l.ID, Name: draft}
				}
				var policy *models.SetDeploymentPolicyInput
				if policyChanged {
					policy = &models.SetDeploymentPolicyInput{
						LibraryID: l.ID, TargetRuntime: models.TargetRuntime(s.RuntimeDrafts[l.ID]),
						DeploymentMethod: models.DeploymentMethod(s.MethodDrafts[l.ID]),
					}
				}
				s.saveSettings(c, b, rename, policy)
			}
		})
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

func manageLibraryPolicy(c *ui.Context, s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
	messages := locales.In(c.Locale())
	policyEnabled := active && idle && !busy && libraryPolicyKnown(l)
	runtime, ok := s.RuntimeDrafts[l.ID]
	if s.RuntimeDrafts == nil {
		s.RuntimeDrafts = map[string]string{}
	}
	if !ok {
		runtime = s.savedSettings[l.ID].runtime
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
				Disabled(!policyEnabled || s.saving || s.activating).Label(accessLabel).Value(selected)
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
		method = s.savedSettings[l.ID].method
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
	if !policyEnabled {
		ui.Text(c, messages.LibraryManagePolicyUnavailable())
	}
	uiapp.JourneyTrace("manage.policy-state", map[string]any{
		"hostRuntime": string(l.HostRuntime), "targetRuntime": string(l.TargetRuntime),
		"deploymentMethod": string(l.DeploymentMethod), "policyUncertain": l.PolicyUncertain,
		"active": active, "idle": idle, "enabled": policyEnabled,
		"draftTargetRuntime": runtime, "draftDeploymentMethod": method,
	})
}

type librarySettingsSnapshot struct {
	name, runtime, method string
}

// Sync untouched drafts with changes from other clients. Keep local edits,
// including policy changes that still need a retry after a partial save.
func (s *ManageLibraryState) syncLibrarySettings(entries []models.LibraryEntry) {
	for _, entry := range entries {
		l := entry.Summary
		if l == nil {
			continue
		}
		current := librarySettingsSnapshot{l.Name, string(l.TargetRuntime), string(l.DeploymentMethod)}
		if current.runtime == "" {
			current.runtime = string(models.TargetLinux)
		}
		if current.method == "" {
			current.method = string(models.DeploymentMethodCopy)
		}
		if previous, ok := s.savedSettings[l.ID]; ok && previous != current {
			if name := s.NameDrafts[l.ID]; name != nil && strings.TrimSpace(*name) == previous.name {
				*name = current.name
			}
			if s.RuntimeDrafts[l.ID] == previous.runtime {
				s.RuntimeDrafts[l.ID] = current.runtime
			}
			if s.MethodDrafts[l.ID] == previous.method {
				s.MethodDrafts[l.ID] = current.method
			}
		}
		if s.savedSettings == nil {
			s.savedSettings = make(map[string]librarySettingsSnapshot, len(entries))
		}
		s.savedSettings[l.ID] = current
	}
}

func libraryPolicyKnown(l *models.LibrarySummary) bool {
	return !l.PolicyUncertain && l.TargetRuntime != "" && l.DeploymentMethod.Valid()
}

func (s *ManageLibraryState) policyChanged(l *models.LibrarySummary) bool {
	if !libraryPolicyKnown(l) {
		return false
	}
	runtime, runtimeOK := s.RuntimeDrafts[l.ID]
	method, methodOK := s.MethodDrafts[l.ID]
	return (runtimeOK && runtime != string(l.TargetRuntime)) ||
		(methodOK && method != string(l.DeploymentMethod))
}

func (s *ManageLibraryState) hasUnsavedSettings(entries []models.LibraryEntry, activeID string) bool {
	for _, entry := range entries {
		l := entry.Summary
		if l == nil {
			continue
		}
		if name := s.NameDrafts[l.ID]; name != nil && strings.TrimSpace(*name) != l.Name {
			return true
		}
		if l.ID == activeID && s.policyChanged(l) {
			return true
		}
	}
	return false
}

// saveSettings starts a save while the caller holds s.mu.
func (s *ManageLibraryState) saveSettings(c *ui.Context, b libraryManager, rename *models.RenameLibraryInput, policy *models.SetDeploymentPolicyInput) {
	s.saving, s.Error = true, ""
	messages := locales.In(c.Locale())
	go func() {
		var err error
		renamed := false
		if rename != nil {
			_, err = b.RenameLibrary(*rename)
			renamed = err == nil
		}
		if err == nil && policy != nil {
			_, err = b.SetDeploymentPolicy(*policy)
		}
		var message string
		if err != nil {
			log.Printf("manage library: save settings: %v", err)
			message = manageLibraryActionMessage(err)
			if renamed {
				message = messages.LibraryManagePolicySaveAfterRename(message)
			}
		}
		s.mu.Lock()
		s.Error, s.saving = message, false
		s.mu.Unlock()
		c.Invalidate()
		s.notifyAsyncCompletionForTesting("save-settings", err)
	}()
}
