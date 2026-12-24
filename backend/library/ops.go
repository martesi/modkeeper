package library

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/backend/security"
	"github.com/martes/modkeeper/backend/spt"
	"github.com/martes/modkeeper/backend/task_progress"
)

// SetEventSenders installs the application event sinks. A nil sink disables
// that event stream and is useful for headless callers.
func (s *Service) SetEventSenders(progress func(models.TaskProgressEvent) error, workspace func(models.WorkspaceEvent) error) {
	s.sendProgress, s.sendWorkspace = progress, workspace
}

// Wait blocks until every admitted background task has completed its deferred
// cleanup, including task-registry release and operation-specific release
// hooks. Server shutdown uses it after HTTP intake drains.
func (s *Service) Wait() { s.tasks.Wait() }

func (s *Service) beginTask() { s.tasks.Add(1) }
func (s *Service) endTask()   { s.tasks.Done() }

func (s *Service) admit(taskID, libraryID string, op models.TaskOperation, requireStopped bool, clientAttemptID, fingerprint string) (*task_progress.Emitter, context.Context, models.OperationAccepted, bool, error) {
	var emitter *task_progress.Emitter
	var ctx context.Context
	receipt, created, err := s.Registry.AdmitAttempt(clientAttemptID, fingerprint, func() (models.OperationAccepted, error) {
		var err error
		emitter, ctx, err = s.admitOnce(taskID, libraryID, op, requireStopped, clientAttemptID)
		if err != nil {
			return models.OperationAccepted{}, err
		}
		return emitter.Receipt(), nil
	})
	return emitter, ctx, receipt, created, err
}

func (s *Service) admitOnce(taskID, libraryID string, op models.TaskOperation, requireStopped bool, clientAttemptID string) (*task_progress.Emitter, context.Context, error) {
	if taskID == "" || libraryID == "" {
		return nil, nil, models.Fail(models.ParseError, "taskId and libraryId are required")
	}
	if !s.libraryMu.TryRLock() {
		return nil, nil, models.Fail(models.LibraryBusy)
	}
	if requireStopped {
		if err := s.assertGameOrServerStopped(); err != nil {
			s.libraryMu.RUnlock()
			return nil, nil, err
		}
	}
	if s.active == nil {
		s.libraryMu.RUnlock()
		return nil, nil, models.Fail(models.NoActiveLibrary)
	}
	if err := s.Registry.AssertActiveLibrary(libraryID); err != nil {
		s.libraryMu.RUnlock()
		return nil, nil, err
	}
	if s.active.manifest.ID != libraryID {
		s.libraryMu.RUnlock()
		return nil, nil, models.Fail(models.InvalidLibrary, libraryID, "not the active library")
	}
	if s.active.PolicyUncertain {
		s.libraryMu.RUnlock()
		return nil, nil, policyRecoveryRequired()
	}
	if !s.modWrites.TryLock() {
		s.libraryMu.RUnlock()
		return nil, nil, models.Fail(models.LibraryBusy)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancellable := op != models.TaskOperationCacheRebuild
	cursor, err := s.Registry.AdmitTask(taskID, libraryID, cancel, cancellable)
	if err != nil {
		s.modWrites.Unlock()
		s.libraryMu.RUnlock()
		cancel()
		return nil, nil, err
	}
	receipt := models.OperationAccepted{Accepted: true, Cancellable: &cancellable, ExecutionID: config.NewID(), AdmissionCursor: cursor, ServerEpoch: s.Registry.ServerEpoch(), ClientAttemptID: clientAttemptID}
	e := task_progress.NewWithReceipt(taskID, libraryID, op, s.sendProgress, receipt)
	if err := e.StartAfterAdmission(nil); err != nil {
		s.Registry.FinishTaskID(taskID)
		s.modWrites.Unlock()
		s.libraryMu.RUnlock()
		cancel()
		return nil, nil, err
	}
	s.beginTask()
	return e, ctx, nil
}

func attemptFingerprint(operation models.TaskOperation, input any) string {
	data, _ := json.Marshal(struct {
		Operation models.TaskOperation `json:"operation"`
		Input     any                  `json:"input"`
	}{operation, input})
	return string(data)
}

// runTask starts an admitted operation in the background and returns the accept
// signal immediately, matching the current implementation fire-and-track commands.
func (s *Service) runTask(taskID string, e *task_progress.Emitter, run func() error) *models.OperationAccepted {
	go func() {
		defer s.endTask()
		defer s.Registry.FinishTaskID(taskID)
		defer s.libraryMu.RUnlock()
		defer s.modWrites.Unlock()
		_ = run()
	}()
	returnValue := e.Receipt()
	return &returnValue
}

func (s *Service) BulkUpdateMods(in models.BulkUpdateModsInput) error {
	s.libraryMu.RLock()
	defer s.libraryMu.RUnlock()
	s.modWrites.Lock()
	defer s.modWrites.Unlock()
	if s.active == nil {
		return models.Fail(models.NoActiveLibrary)
	}
	if s.active.PolicyUncertain {
		return policyRecoveryRequired()
	}
	if s.active.manifest.ID != in.LibraryID {
		return models.Fail(models.InvalidLibrary, in.LibraryID, "not the active library")
	}
	if len(in.ModIDs) == 0 || (in.Action != models.BulkActionEnable && in.Action != models.BulkActionDisable && in.Action != models.BulkActionDelete) {
		return models.Fail(models.ParseError, "invalid bulk update")
	}
	l := modmanager.Library{Root: s.active.ModsDir, Mods: s.active.manifest.Mods}
	switch in.Action {
	case models.BulkActionEnable, models.BulkActionDisable:
		for _, id := range in.ModIDs {
			if _, ok := l.Mods[id]; !ok {
				return models.Fail(models.ModNotFound, id)
			}
		}
		for _, id := range in.ModIDs {
			if err := modmanager.ToggleMod(&l, id, in.Action == models.BulkActionEnable); err != nil {
				return err
			}
		}
		s.active.manifest.IsDirty = true
	case models.BulkActionDelete:
		// Never remove mod data while a recorded deployment is no longer owned.
		rules, err := spt.Discover(s.active.GameRoot)
		if err != nil {
			return err
		}
		if err := deployment.VerifyOwnership(deployment.Layout{LibraryRoot: s.active.Root, GameRoot: s.active.GameRoot, Rules: rules}); err != nil {
			return err
		}
		for _, id := range in.ModIDs {
			if err := modmanager.RemoveMod(&l, id); err != nil {
				return err
			}
		}
	}
	s.active.manifest.Mods = l.Mods
	return s.active.Persist()
}

// sendWorkspaceSnapshot attaches a workspace captured with the public lock path.
func (s *Service) sendWorkspaceSnapshot(event models.WorkspaceEvent) {
	if s.sendWorkspace == nil {
		return
	}
	event.Workspace = *s.Workspace()
	_ = s.sendWorkspace(event)
}

// sendWorkspaceSnapshotLocked is used only by task paths that already hold
// libraryMu and modWrites. It avoids recursive acquisition when a writer waits.
func (s *Service) sendWorkspaceSnapshotLocked(event models.WorkspaceEvent) {
	if s.sendWorkspace == nil {
		return
	}
	event.Workspace = *s.workspaceLocked()
	_ = s.sendWorkspace(event)
}

func (s *Service) RebuildLibraryCache(in models.RebuildLibraryCacheInput, progress func(models.TaskProgressEvent) error) (*models.OperationAccepted, error) {
	if progress != nil {
		s.sendProgress = progress
	}
	e, ctx, receipt, created, err := s.admit(in.TaskID, in.LibraryID, models.TaskOperationCacheRebuild, false, in.ClientAttemptID, attemptFingerprint(models.TaskOperationCacheRebuild, in))
	if err != nil {
		return nil, err
	}
	if !created {
		return &receipt, nil
	}
	return s.runTask(in.TaskID, e, func() error {
		if ctx.Err() != nil {
			e.Cancelled()
			return ctx.Err()
		}
		if _, err := modmanager.NormalizeModFolders(s.active.ModsDir, "SPT/user/mods", "BepInEx/plugins", s.active.manifest.Mods); err != nil {
			e.Completed(task_progress.Failure)
			return err
		}
		e.Progress(models.TaskStageCacheNormalize, nil)
		if err := s.active.Persist(); err != nil {
			e.Completed(task_progress.Failure)
			return err
		}
		e.Progress(models.TaskStageCachePersist, nil)
		e.Completed(task_progress.Success)
		rebuilt := time.Now().UTC().Format(time.RFC3339)
		status := &models.CacheStatus{State: models.CacheStateReady, LastRebuiltAt: &rebuilt}
		if s.sendWorkspace != nil {
			s.sendWorkspaceSnapshotLocked(models.WorkspaceEvent{Type: models.WorkspaceEventCacheRebuildCompleted, TaskID: in.TaskID, LibraryID: in.LibraryID, ExecutionID: receipt.ExecutionID, ClientAttemptID: receipt.ClientAttemptID, CacheStatus: status})
		}
		return nil
	}), nil
}

func (s *Service) CancelTask(taskID, libraryID string) error {
	s.libraryMu.RLock()
	defer s.libraryMu.RUnlock()
	if s.active == nil || s.active.manifest.ID != libraryID {
		return models.Fail(models.InvalidLibrary, libraryID, "not the active library")
	}
	return s.Registry.CancelTask(taskID, libraryID)
}

// PurgeDeployment is an explicit undeploy, not part of ordinary Sync.
func (s *Service) PurgeDeployment(libraryID string) error {
	if err := s.tryBeginLibraryTransition(); err != nil {
		return err
	}
	defer s.libraryMu.Unlock()
	if s.active == nil {
		return models.Fail(models.NoActiveLibrary)
	}
	if s.active.manifest.ID != libraryID {
		return models.Fail(models.InvalidLibrary, libraryID, "not the active library")
	}
	if s.active.PolicyUncertain {
		return policyRecoveryRequired()
	}
	if err := s.assertGameOrServerStopped(); err != nil {
		return err
	}
	rules, err := spt.Discover(s.active.GameRoot)
	if err != nil {
		return err
	}
	if !s.active.manifest.IsDirty {
		s.active.manifest.IsDirty = true
		if err := s.active.persist(false); err != nil {
			// Purge has not touched the game. Preserve the conservative dirty
			// flag in memory because persistence may have reached disk.
			return fmt.Errorf("save dirty state before purge: %w", err)
		}
	}
	layout := deployment.Layout{LibraryRoot: s.active.Root, GameRoot: s.active.GameRoot, Rules: rules}
	return deployment.PurgeDeployment(layout)
}

func (s *Service) SyncMods(in models.SyncModsInput, progress func(models.TaskProgressEvent) error) (*models.OperationAccepted, error) {
	if progress != nil {
		s.sendProgress = progress
	}
	e, ctx, receipt, created, err := s.admit(in.TaskID, in.LibraryID, models.TaskOperationSync, true, in.ClientAttemptID, attemptFingerprint(models.TaskOperationSync, in))
	if err != nil {
		return nil, err
	}
	if !created {
		return &receipt, nil
	}
	ignoredFiles := s.GetSettings().IgnoredFiles
	policy := models.DeploymentPolicy{
		TargetRuntime:    s.active.manifest.TargetRuntime,
		DeploymentMethod: s.active.manifest.DeploymentMethod,
	}
	return s.runTask(in.TaskID, e, func() error {
		failures := []models.ModFailure{}
		status, cause := models.SyncFailure, models.SyncCauseDiscovery
		defer func() {
			s.sendWorkspaceSnapshotLocked(models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted, TaskID: in.TaskID, LibraryID: in.LibraryID, ExecutionID: receipt.ExecutionID, ClientAttemptID: receipt.ClientAttemptID, Failures: failures, Status: status, Cause: cause})
		}()
		if err := ctx.Err(); err != nil {
			status, cause = models.SyncCancelled, ""
			e.Cancelled()
			return err
		}
		rules, err := spt.Discover(s.active.GameRoot)
		if err != nil {
			e.Failed(fmt.Errorf("discover game layout: %w", err))
			return err
		}
		layout := deployment.Layout{LibraryRoot: s.active.Root, GameRoot: s.active.GameRoot, Rules: rules, IgnoredFiles: ignoredFiles}
		// An interrupted sync must not leave a clean manifest while the game tree
		// may have been changed. Persist this before entering deployment.
		s.active.manifest.IsDirty = true
		cause = models.SyncCauseInitialPersistence
		if err := s.active.Persist(); err != nil {
			e.Failed(fmt.Errorf("save dirty state before sync; check library storage and retry: %w", err))
			return err
		}
		cause = models.SyncCauseDeployment
		report, err := deployment.SyncWithPolicy(ctx, layout, s.active.modList(), policy, e)
		if err == nil {
			err = ctx.Err()
		}
		failures = make([]models.ModFailure, 0, len(report.Failures))
		for _, failure := range report.Failures {
			modFailure := models.ModFailure{ModID: failure.ModID, RelativePath: failure.RelativePath}
			if failure.Error != nil {
				modFailure.Error = models.Error{Code: failure.Error.Code, Data: failure.Error.Data}
			}
			failures = append(failures, modFailure)
		}
		failures = sanitizeSyncFailures(failures)
		if err != nil {
			if ctx.Err() != nil {
				status, cause = models.SyncCancelled, ""
				e.Cancelled()
			} else {
				e.Failed(fmt.Errorf("sync deployment failed; check the game and library files before retrying: %w", err))
			}
			return err
		}
		s.active.manifest.IsDirty = len(failures) > 0
		cause = models.SyncCauseFinalPersistence
		if err := s.active.Persist(); err != nil {
			s.active.manifest.IsDirty = true
			var restoreErr error
			if s.restoreDirtyState != nil {
				restoreErr = s.restoreDirtyState()
			} else {
				restoreErr = s.active.persist(false)
			}
			if restoreErr != nil {
				cause = models.SyncCauseDiskStateUncertain
				err = fmt.Errorf("%w; failed to restore dirty manifest (disk state is uncertain): %v", err, restoreErr)
			}
			e.Failed(fmt.Errorf("save sync state; check library storage and retry: %w", err))
			return err
		}
		e.Progress(models.TaskStageSyncPersist, nil)
		if len(failures) > 0 {
			status, cause = models.SyncPartialFailure, ""
			e.Completed(task_progress.PartialFailure)
		} else {
			status, cause = models.SyncSuccess, ""
			e.Completed(task_progress.Success)
		}
		return nil
	}), nil
}

func sanitizeSyncFailures(failures []models.ModFailure) []models.ModFailure {
	safe := make([]models.ModFailure, 0, len(failures))
	for _, failure := range failures {
		modID := failure.ModID
		if security.ValidateModID(modID) != nil {
			modID = "unknown"
		}
		code := models.Unexpected
		path := ""
		if failure.Error.Code == models.FileCollision {
			code = models.SyncConflict
			path = security.SafeConflictPath(failure.RelativePath)
		}
		safe = append(safe, models.ModFailure{
			ModID:        modID,
			RelativePath: path,
			Error:        models.Error{Code: code},
		})
	}
	return safe
}

func copyTree(src, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		closeErr := out.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}
