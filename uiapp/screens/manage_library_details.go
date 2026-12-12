package screens

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func manageLibraryDetails(b libraryManager, s *ManageLibraryState, l *models.LibrarySummary, active, unsaved bool) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	if s.NameDrafts == nil {
		s.NameDrafts = map[string]*string{}
	}
	if _, ok := s.NameDrafts[l.ID]; !ok {
		name := l.Name
		s.NameDrafts[l.ID] = &name
	}
	name := s.NameDrafts[l.ID]
	draftName := ui.NewSignal(*name)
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

	restoreDeleteFocus := s.restoreDeleteFocus
	s.restoreDeleteFocus = false
	if confirmingDelete {
		manageLibraryDeleteConfirmation(b, s, l)
	} else {
		manageLibraryBody().Style(style.Padding(libraryModalInset), style.Gap(16)).Children(func() {
			manageLibraryPaths(func() {
				manageLibraryPath(b, s, messages.LibraryManageGamePath(), messages.LibraryManageCopyGamePath(l.Name), messages.LibraryManageOpenGamePath(l.Name), l.GameRoot)
				manageLibraryPath(b, s, messages.LibraryManageLibraryRootLabel(), messages.LibraryManageCopyLibraryPath(l.Name), messages.LibraryManageOpenLibraryPath(l.Name), l.LibraryRoot)
			})
			ui.Field(messages.LibraryManageLibraryName(), func() {
				ui.TextInput(draftName).Label(messages.LibraryManageRename(l.Name)).Style(style.Height(32), style.Width(style.Fill)).
					Disabled(s.saving || s.activating).OnChange(func() {
					s.mu.Lock()
					defer s.mu.Unlock()
					*name = draftName.Peek()
				})
			}).Style(style.Width(style.Fill), style.Gap(4))
			ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.Text(messages.LibraryManageDeploymentPolicySection()).Style(style.FontSize(12), style.FontWeight(600))
				manageLibraryPolicy(s, l, active, idle, busy)
			})
		})
	}
	confirmingDelete = s.ConfirmDelete && s.Selected == l.ID
	libraryModalFooter().Style(style.Justify(style.SpaceBetween)).Children(func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			rebuildDisabled := !active || !idle || busy || confirmingDelete || s.saving || s.activating
			rebuild := ui.ButtonBase().Label(messages.LibraryManageRebuildCache()).Tooltip(messages.LibraryManageRebuildCacheTooltip()).
				Disabled(rebuildDisabled).Style(style.Height(32), style.Width(140), style.Padding(6, 10), style.Radius(4), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.
				Surface), style.TextColor(style.Palette.
				Text))
			if !rebuildDisabled {
				rebuild.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
			}
			rebuild.Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Icon(librarySyncIcon).Style(style.Width(14), style.Height(14))
					ui.Text(messages.LibraryManageRebuildCache()).Style(style.FontSize(12), style.SingleLine(true))
				})
			})
			rebuild.OnClick(func() {
				input := models.RebuildLibraryCacheInput{LibraryID: l.ID, TaskID: fmt.Sprintf("rebuild-%d", time.Now().UnixNano())}
				asyncManageLibraryAction(s, "rebuild", func() error { _, err := b.RebuildLibraryCache(input); return err })
			})
			deleteButton := ui.Button(messages.LibraryManageDeleteLibrary()).Label(messages.LibraryManageDeleteLibraryNamed(l.Name)).Style(style.Height(32), style.TextColor(style.Palette.Danger)).Disabled(confirmingDelete || s.saving || s.activating)
			if restoreDeleteFocus {
				deleteButton.AutoFocus()
			}
			deleteButton.OnClick(func() {
				s.mu.Lock()
				s.Selected, s.ConfirmDelete, s.DeleteFiles = l.ID, true, false
				s.mu.Unlock()
				s.Refresh()
			})
		})
		draft := func() string { return strings.TrimSpace(draftName.Get()) }
		policyDirty := active && s.policyChanged(l)
		policyChanged := policyDirty && idle && !busy
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			if !active {
				activate := ui.Button(messages.LibraryManageActivateLibrary()).Style(style.Height(32), style.NoShrink(true)).
					Disabled(s.activating || s.saving || unsaved || confirmingDelete)
				if unsaved {
					activate.Tooltip(messages.LibraryManageSaveBeforeActivation())
				}
				activate.OnClick(func() {
					s.activateLibrary(b, l.ID)
				})
			}
			saveLabel := messages.LibraryManageSaveName()
			if s.saving {
				saveLabel = messages.LibraryManageSavingSettings()
			}
			save := ui.PrimaryButton(saveLabel).Style(style.Height(32)).Disabled(func() bool {
				name := draft()
				return s.saving || s.activating || confirmingDelete || name == "" ||
					(policyDirty && !policyChanged) || (name == l.Name && !policyChanged)
			})
			uiapp.JourneyTraceElement("manage.save-settings", save)
			save.OnClick(func() {
				var rename *models.RenameLibraryInput
				if name := strings.TrimSpace(draftName.Peek()); name != l.Name {
					rename = &models.RenameLibraryInput{LibraryID: l.ID, Name: name}
				}
				var policy *models.SetDeploymentPolicyInput
				if policyChanged {
					policy = &models.SetDeploymentPolicyInput{
						LibraryID: l.ID, TargetRuntime: models.TargetRuntime(s.RuntimeDrafts[l.ID]),
						DeploymentMethod: models.DeploymentMethod(s.MethodDrafts[l.ID]),
					}
				}
				s.saveSettings(b, rename, policy)
			})
		})
	})
}

func manageLibraryDeleteConfirmation(b libraryManager, s *ManageLibraryState, l *models.LibrarySummary) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	manageLibraryBody().Style(style.Padding(libraryModalInset), style.Gap(8)).Children(func() {
		ui.Text(messages.LibraryManageDeleteLibraryTitle(l.Name)).Style(style.FontWeight(style.Bold))
		ui.Text(messages.LibraryManageDeleteLibraryDescription())
		deleteFiles := ui.NewSignal(s.DeleteFiles)
		ui.Checkbox(deleteFiles, messages.LibraryManageDeleteLibraryFiles()).OnChange(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.DeleteFiles = deleteFiles.Peek()
		})
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
			ui.Button(messages.LibraryManageCancelDeletion()).AutoFocus().OnClick(func() {
				s.mu.Lock()
				s.ConfirmDelete, s.DeleteFiles, s.restoreDeleteFocus = false, false, true
				s.mu.Unlock()
				s.Refresh()
			})
			ui.Button(messages.LibraryManageConfirmDeletion()).OnClick(func() {
				input := models.DeleteLibraryInput{LibraryID: l.ID, DeleteFiles: s.DeleteFiles}
				asyncManageLibraryAction(s, "delete-library", func() error { _, err := b.DeleteLibrary(input); return err })
				s.mu.Lock()
				s.ConfirmDelete = false
				s.mu.Unlock()
				s.Refresh()
			})
		})
	})
}

type policyOption struct {
	value string
	label string
}

var selectChevronIcon = libraryIcon(`<path d="m6 9 6 6 6-6"/>`)

func manageLibraryPolicy(s *ManageLibraryState, l *models.LibrarySummary, active, idle, busy bool) {
	c := ui.Current()
	messages := locales.In(c.Locale())
	policyEnabled := active && idle && !busy && libraryPolicyKnown(l)
	runtime, ok := s.RuntimeDrafts[l.ID]
	if s.RuntimeDrafts == nil {
		s.RuntimeDrafts = map[string]string{}
	}
	if !ok {
		runtime = s.savedSettings[l.ID].runtime
	}
	policyField := func(trace, label, accessLabel, value string, options []policyOption, update func(string)) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			ui.Text(label).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.TextMuted))
			choice := ui.NewSignal(value)
			selectField := ui.SelectBase(choice)
			selected := func() string {
				for _, option := range options {
					if option.value == choice.Get() {
						return option.label
					}
				}
				return messages.LibraryManageUnknownPolicyOption()
			}
			control := selectField.Trigger.Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 10),
				style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface),
				style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8), style.Focused(style.BorderColor(style.Palette.Accent))).
				Disabled(!policyEnabled || s.saving || s.activating).Label(accessLabel).Value(selected)
			control.Children(func() {
				ui.Text(selected).Style(style.FontSize(12), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
				ui.Icon(selectChevronIcon).Style(style.Width(12), style.Height(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
			})
			control.OnChange(func() {
				s.mu.Lock()
				update(choice.Peek())
				s.mu.Unlock()
				s.Refresh()
			})
			selectField.Popup(func(panel ui.Element) {
				panel.Style(style.Padding(4), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).
					Children(func() {
						for _, option := range options {
							selectField.Item(option.value).Label(option.label).Style(style.Padding(6, 10), style.Radius(4),
								style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).
								Children(func() { ui.Text(option.label).Style(style.FontSize(12), style.SingleLine(true)) })
						}
					})
			})
			uiapp.JourneyTraceElement(trace, control)
		})
	}
	policyField("manage.policy.target-runtime", messages.LibraryManageGameRuntime(), messages.LibraryManageTargetRuntime(), runtime, []policyOption{
		{string(models.TargetWindows), messages.LibraryManageWindowsRuntime()},
		{string(models.TargetLinux), messages.LibraryManageLinuxRuntime()},
	}, func(value string) { s.RuntimeDrafts[l.ID] = value })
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
	policyField("manage.policy.deployment-method", messages.LibraryManageDeploymentMethodLabel(), messages.LibraryManageDeploymentMethodLabel(), method, methods, func(value string) { s.MethodDrafts[l.ID] = value })
	s.MethodDrafts[l.ID] = method
	if !policyEnabled {
		ui.Text(messages.LibraryManagePolicyUnavailable())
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

func (s *ManageLibraryState) saveSettings(b libraryManager, rename *models.RenameLibraryInput, policy *models.SetDeploymentPolicyInput) {
	c := ui.Current()
	s.mu.Lock()
	if s.saving {
		s.mu.Unlock()
		return
	}
	s.saving, s.Error = true, ""
	s.mu.Unlock()
	s.Refresh()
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
		s.Refresh()
		s.notifyAsyncCompletionForTesting("save-settings", err)
	}()
}
