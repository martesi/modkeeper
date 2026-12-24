package uiapp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

// rootScreenBackend reads workspace state from the session owner. Commands that
// return snapshots install them there before exposing the current workspace.
type rootScreenBackend struct {
	Backend
	state                   *SessionState
	bus                     *EventBus
	waitForIgnoredFilesSave func() error
}

func (b *rootScreenBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	saved, err := b.Backend.SaveSettings(settings)
	if err != nil {
		return saved, err
	}
	checkpoint, err := b.Backend.GetCheckpoint()
	if err != nil {
		return saved, err
	}
	if !validSessionCheckpoint(checkpoint) {
		return saved, errors.New("backend returned an invalid post-save workspace checkpoint")
	}
	generation := b.state.Generation()
	result := b.state.ApplySettingsSnapshot(generation, checkpoint.VersionedWorkspace)
	if result != SnapshotApplied && result != SnapshotDuplicate {
		return saved, errors.New("post-save workspace checkpoint was not current: " + string(result))
	}
	workspace := b.state.Workspace()
	return workspace.Settings, nil
}

// Appearance does not change library contents or Registry admission, so no
// workspace checkpoint is needed.
func (b *rootScreenBackend) SaveAppearance(patch config.AppearancePatch) (config.AppSettings, error) {
	generation := b.state.Generation()
	saved, err := b.Backend.SaveAppearance(patch)
	if err == nil {
		b.state.reconcileAppearance(generation, saved)
	}
	return saved, err
}

func (b *rootScreenBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return b.state.Workspace(), nil
}

// ForgeSearchForScope only accepts backends that bind the request to the
// captured scope. A browser command with no scope fields cannot prove that the
// server used this session's active library.
func (b *rootScreenBackend) ForgeSearchForScope(query string, modPage, addonPage, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	if scoped, ok := b.Backend.(interface {
		ForgeSearchForScope(string, uint32, uint32, uint32, string, string, string, string, ...string) (*models.ForgeSearchResponse, bool, error)
	}); ok {
		response, bound, err := scoped.ForgeSearchForScope(query, modPage, addonPage, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
		if err != nil && b.state != nil {
			applyRegistryScopeChangedWorkspace(b.state, err)
		}
		return response, bound, err
	}
	return nil, false, nil
}

func (b *rootScreenBackend) RefreshForgeSearchForScope(query string, perPage uint32, libraryID, sptVersion, endpoint, token string, browseSPT ...string) (*models.ForgeSearchResponse, bool, error) {
	scoped, ok := b.Backend.(RegistryScopeRefresher)
	if !ok {
		return nil, false, nil
	}
	response, bound, err := scoped.RefreshForgeSearchForScope(query, perPage, libraryID, sptVersion, endpoint, token, browseSPT...)
	if err != nil {
		applyRegistryScopeChangedWorkspace(b.state, err)
	}
	return response, bound, err
}

func applyRegistryScopeChangedWorkspace(state *SessionState, err error) bool {
	var coded *models.Error
	if state == nil || !errors.As(err, &coded) || coded.Code != registrySearchScopeChangedErrorCode || coded.Data == nil {
		return false
	}
	data, err := json.Marshal(coded.Data)
	if err != nil {
		return false
	}
	var workspace models.LibraryWorkspace
	if err := json.Unmarshal(data, &workspace); err != nil || workspace.ServerEpoch == "" || workspace.WorkspaceRevision == 0 {
		return false
	}
	generation := state.Generation()
	result := state.ApplyWorkspaceSnapshot(generation, workspace)
	return result == SnapshotApplied || result == SnapshotDuplicate
}

func (b *rootScreenBackend) SessionState() *SessionState { return b.state }

// RegistrySearchSnapshot returns the workspace and observed scope generation
// together so Registry plans and completions compare one session snapshot.
func (b *rootScreenBackend) RegistrySearchSnapshot() (*models.LibraryWorkspace, uint64) {
	if b.state == nil {
		return nil, 0
	}
	return b.state.registryScopeSnapshot()
}

func (b *rootScreenBackend) SetRegistryQuery(query string) {
	b.state.SetRegistryQuery(query)
}

func (b *rootScreenBackend) RegistryBusyLibraries() map[string]bool {
	return b.state.BusyLibraries()
}

func (b *rootScreenBackend) applyWorkspace(generation uint64, workspace *models.LibraryWorkspace) *models.LibraryWorkspace {
	if workspace != nil {
		b.state.ApplyWorkspaceSnapshot(generation, *workspace)
	}
	return b.state.Workspace()
}

func (b *rootScreenBackend) mutateWorkspace(call func() (*models.LibraryWorkspace, error)) (*models.LibraryWorkspace, error) {
	generation := b.state.Generation()
	workspace, err := call()
	if err != nil {
		return nil, err
	}
	return b.applyWorkspace(generation, workspace), nil
}

func (b *rootScreenBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.CreateLibrary(input) })
}
func (b *rootScreenBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.ActivateLibrary(input) })
}
func (b *rootScreenBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.RenameLibrary(input) })
}
func (b *rootScreenBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.DeleteLibrary(input) })
}
func (b *rootScreenBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.BulkUpdateMods(input) })
}
func (b *rootScreenBackend) PurgeDeployment(libraryID string) (*models.LibraryWorkspace, error) {
	purge, ok := b.Backend.(interface {
		PurgeDeployment(string) (*models.LibraryWorkspace, error)
	})
	if !ok {
		return nil, models.Fail(models.Unexpected)
	}
	generation := b.state.Generation()
	var workspace *models.LibraryWorkspace
	err := b.state.WithTaskDispatch(func() error {
		if b.state.BusyLibraries()[libraryID] {
			return models.Fail(models.LibraryBusy)
		}
		var err error
		workspace, err = purge.PurgeDeployment(libraryID)
		return err
	})
	if err != nil {
		// A failed purge may have persisted dirty state before finding a
		// conflict. Refresh without swallowing the original failure.
		var coded *models.Error
		if !errors.As(err, &coded) || coded.Code != models.LibraryBusy {
			if current, readErr := b.Backend.GetLibraryWorkspace(); readErr == nil {
				b.applyWorkspace(generation, current)
			}
		}
		return nil, err
	}
	return b.applyWorkspace(generation, workspace), nil
}

func (b *rootScreenBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	return b.mutateWorkspace(func() (*models.LibraryWorkspace, error) { return b.Backend.SetDeploymentPolicy(input) })
}
func (b *rootScreenBackend) ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	generation := b.state.Generation()
	workspace, err := b.Backend.ForgeMatchInstalledMod(input)
	if err == nil {
		return b.applyWorkspace(generation, workspace), nil
	}
	var coded *models.Error
	if errors.As(err, &coded) && coded.Code == models.ForgeMatchDurabilityUnconfirmed {
		// The write was published. Read the current view without retrying
		// the Match or attempting to recover storage.
		if current, readErr := b.Backend.GetLibraryWorkspace(); readErr == nil {
			return b.applyWorkspace(generation, current), err
		}
	}
	return nil, err
}

func (b *rootScreenBackend) taskAttempt(taskID string) TaskAttempt {
	var latest TaskAttempt
	for _, attempt := range b.state.TaskAttempts() {
		if attempt.TaskID == taskID && !attempt.Completed && attempt.CreatedSequence > latest.CreatedSequence {
			latest = attempt
		}
	}
	return latest
}

func (b *rootScreenBackend) ensureTaskAttempt(taskID, libraryID string, operation models.TaskOperation, supplied string) string {
	if supplied != "" {
		return supplied
	}
	if attempt := b.taskAttempt(taskID); attempt.ClientAttemptID != "" {
		return attempt.ClientAttemptID
	}
	attempt, err := b.state.BeginTask(taskID, libraryID, operation)
	if err != nil {
		return ""
	}
	return attempt.ClientAttemptID
}

func (b *rootScreenBackend) submitTask(taskID, libraryID string, operation models.TaskOperation, attemptID string, call func(string) (*models.OperationAccepted, error)) (*models.OperationAccepted, error) {
	attemptID = b.ensureTaskAttempt(taskID, libraryID, operation, attemptID)
	if attemptID == "" {
		return nil, errors.New("could not admit task")
	}
	for _, existing := range b.state.TaskAttempts() {
		if existing.ClientAttemptID != attemptID && existing.LibraryID == libraryID && !existing.Completed {
			b.state.ForgetTaskAttempt(attemptID)
			return nil, errors.New("library has an unresolved task attempt")
		}
	}
	var accepted *models.OperationAccepted
	dispatched := false
	err := b.state.WithTaskDispatchForAttempt(attemptID, func() error {
		dispatched = true
		var dispatchErr error
		accepted, dispatchErr = call(attemptID)
		if dispatchErr != nil {
			var coded *models.Error
			if errors.As(dispatchErr, &coded) {
				if coded.Code == models.ClientAttemptConflict {
					b.state.MarkTaskAttemptUnknown(attemptID)
					b.notifyTaskCenter()
				} else {
					b.state.ForgetTaskAttempt(attemptID)
				}
			} else {
				b.state.MarkTaskAttemptUnknown(attemptID)
				b.notifyTaskCenter()
			}
			return dispatchErr
		}
		if accepted == nil || !accepted.Accepted {
			b.state.ForgetTaskAttempt(attemptID)
			return nil
		}
		if !b.state.AdoptReceipt(attemptID, *accepted) {
			b.state.MarkTaskAttemptUnknown(attemptID)
			b.notifyTaskCenter()
		}
		return nil
	})
	if err != nil && !dispatched {
		b.state.ForgetTaskAttempt(attemptID)
	}
	return accepted, err
}

func (b *rootScreenBackend) notifyTaskCenter() {
	if b.bus == nil {
		return
	}
	data, _ := json.Marshal(map[string]string{"reason": "task_outcome_unknown"})
	if err := b.bus.PublishRaw(EventReset, data); err != nil {
		// Notification must not hide the original ambiguous command outcome.
		return
	}
}

// MarkTaskAttemptUnknown retains an ambiguous submission outcome without
// presenting the task as active or allowing another command to overlap it.
func (s *SessionState) MarkTaskAttemptUnknown(attemptID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	attempt, ok := s.tasks[attemptID]
	if !ok || attempt.Completed {
		return false
	}
	attempt.Unknown = true
	s.tasks[attemptID] = attempt
	return true
}

func (b *rootScreenBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	if b.waitForIgnoredFilesSave != nil {
		if err := b.waitForIgnoredFilesSave(); err != nil {
			// Drop only this pre-registered, undispatched attempt. A rejected save must
			// not leave the library blocked by a task that never reached the backend.
			attempt := b.taskAttempt(input.TaskID)
			if attempt.LibraryID == input.LibraryID && attempt.Operation == models.TaskOperationSync && !attempt.Unknown && !attempt.ReceiptAdopted && attempt.ExecutionID == "" && attempt.Sequence == 0 && (input.ClientAttemptID == "" || input.ClientAttemptID == attempt.ClientAttemptID) {
				b.state.ForgetTaskAttempt(attempt.ClientAttemptID)
			}
			return nil, err
		}
	}
	return b.submitTask(input.TaskID, input.LibraryID, models.TaskOperationSync, input.ClientAttemptID, func(id string) (*models.OperationAccepted, error) {
		input.ClientAttemptID = id
		return b.Backend.SyncMods(input)
	})
}
func (b *rootScreenBackend) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	return b.submitTask(input.TaskID, input.LibraryID, models.TaskOperationCacheRebuild, input.ClientAttemptID, func(id string) (*models.OperationAccepted, error) {
		input.ClientAttemptID = id
		return b.Backend.RebuildLibraryCache(input)
	})
}
func (b *rootScreenBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	return b.submitTask(input.TaskID, input.LibraryID, models.TaskOperationInstall, input.ClientAttemptID, func(id string) (*models.OperationAccepted, error) {
		input.ClientAttemptID = id
		return b.Backend.InstallModArchives(input)
	})
}
func (b *rootScreenBackend) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	return b.submitTask(input.TaskID, input.LibraryID, models.TaskOperationForgeInstall, input.ClientAttemptID, func(id string) (*models.OperationAccepted, error) {
		if !b.state.bindForgeTaskTarget(id, input) {
			return nil, models.Fail(models.ClientAttemptConflict, "Forge install does not match the admitted task target")
		}
		input.ClientAttemptID = id
		return b.Backend.ForgeDownloadVersion(input)
	})
}

func (b *rootScreenBackend) ListDirectoryContext(ctx context.Context, path string) ([]DirectoryEntry, error) {
	if reader, ok := b.Backend.(interface {
		ListDirectoryContext(context.Context, string) ([]DirectoryEntry, error)
	}); ok {
		return reader.ListDirectoryContext(ctx, path)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.ListDirectory(path)
}

func (b *rootScreenBackend) HomeDirectoryContext(ctx context.Context) (string, error) {
	if reader, ok := b.Backend.(interface {
		HomeDirectoryContext(context.Context) (string, error)
	}); ok {
		return reader.HomeDirectoryContext(ctx)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return b.HomeDirectory()
}
