package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/modmanager"
	"github.com/martes/modkeeper/backend/stager"
	"github.com/martes/modkeeper/backend/task_progress"
)

func (s *Service) InstallModArchives(in models.InstallModArchivesInput, progress func(models.TaskProgressEvent) error) (*models.OperationAccepted, error) {
	return s.installModPaths(in, progress, "")
}

// InstallHostModPaths shares install admission and task progress, but never opens an unscoped path.
func (s *Service) InstallHostModPaths(in models.InstallModArchivesInput, hostRoot string) (*models.OperationAccepted, error) {
	if hostRoot == "" {
		return nil, models.Fail(models.ParseError, "host import is not configured")
	}
	return s.installModPaths(in, nil, hostRoot)
}

func (s *Service) installModPaths(in models.InstallModArchivesInput, progress func(models.TaskProgressEvent) error, hostRoot string) (*models.OperationAccepted, error) {
	if progress != nil {
		s.sendProgress = progress
	}
	if len(in.ArchivePaths) == 0 {
		return nil, models.Fail(models.ParseError, "archivePaths is empty")
	}
	e, ctx, receipt, created, err := s.admit(in.TaskID, in.LibraryID, models.TaskOperationInstall, false, in.ClientAttemptID, attemptFingerprint(models.TaskOperationInstall, in))
	if err != nil {
		return nil, err
	}
	if !created {
		return &receipt, nil
	}
	return s.runTask(in.TaskID, e, func() error {
		failures := make([]models.ArchiveFailure, 0, len(in.ArchivePaths))
		l := modmanager.Library{Root: s.active.ModsDir, Mods: s.active.manifest.Mods}
		enable := s.GetSettings().EnableModsOnInstall
		for i, path := range in.ArchivePaths {
			if ctx.Err() != nil {
				s.finishCancelled(e, in, l.Mods)
				return ctx.Err()
			}
			e.Progress(models.TaskStageInstallArchives, task_progress.ArchiveCountPercent(i, len(in.ArchivePaths)))
			var staged []stager.StagedMod
			var stageErr error
			if hostRoot == "" {
				staged, stageErr = stager.ResolveContext(ctx, []string{path}, s.active.StagingDir, "SPT/user/mods", "BepInEx/plugins", nil)
			} else {
				staged, stageErr = stager.ResolveHostPath(ctx, hostRoot, path, s.active.StagingDir, "SPT/user/mods", "BepInEx/plugins")
			}
			if stageErr != nil {
				failures = append(failures, models.ArchiveFailure{ArchivePath: path, Error: archiveError(stageErr)})
				continue
			}
			e.Progress(models.TaskStageInstallArchiveStage, nil)
			for _, item := range staged {
				if ctx.Err() != nil {
					_ = stager.CleanUp(item.IsStaging, item.Root)
					s.finishCancelled(e, in, l.Mods)
					return ctx.Err()
				}
				err := s.installStagedMod(ctx, path, item, &l, enable, nil, func(stage models.TaskProgressStage, percent *float64) {
					e.Progress(stage, percent)
				})
				if ctx.Err() != nil {
					s.finishCancelled(e, in, l.Mods)
					return ctx.Err()
				}
				if err != nil {
					failures = append(failures, models.ArchiveFailure{ArchivePath: path, Error: archiveError(err)})
					continue
				}
			}
			e.Progress(models.TaskStageInstallArchives, task_progress.ArchiveCountPercent(i+1, len(in.ArchivePaths)))
		}
		if ctx.Err() != nil {
			s.finishCancelled(e, in, l.Mods)
			return ctx.Err()
		}
		e.Progress(models.TaskStageInstallCommit, nil)
		s.active.manifest.Mods = l.Mods
		if err := s.active.Persist(); err != nil {
			e.Completed(task_progress.Failure)
			return err
		}
		e.Completed(task_progress.ArchiveOutcome(len(failures), len(in.ArchivePaths)))
		if s.sendWorkspace != nil {
			s.sendWorkspaceSnapshotLocked(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: in.TaskID, LibraryID: in.LibraryID, ExecutionID: receipt.ExecutionID, ClientAttemptID: receipt.ClientAttemptID, Failures: failures})
		}
		return nil
	}), nil
}

// installStagedMod applies one staged mod under the caller's library write
// lock, using the same prepared/committed transaction as archive installs. It
// owns staging cleanup and restores the mod map on failure.
func (s *Service) installStagedMod(ctx context.Context, archivePath string, item stager.StagedMod, l *modmanager.Library, enable bool, forgeIdentity *models.ForgeIdentity, progress func(models.TaskProgressStage, *float64)) error {
	previous, hadPrevious := l.Mods[item.FS.ID]
	snapshot := ""
	var err error
	if hadPrevious {
		snapshot, err = s.snapshotMod(item.FS.ID)
		if err == nil && snapshot == "" {
			hadPrevious = false
			delete(l.Mods, item.FS.ID)
		}
	} else if _, statErr := os.Lstat(filepath.Join(s.active.ModsDir, item.FS.ID)); statErr == nil {
		err = models.Fail(models.ModIdConflict, item.FS.ID, filepath.Join(s.active.ModsDir, item.FS.ID))
	} else if !os.IsNotExist(statErr) {
		err = statErr
	}
	newMod := previous
	if !hadPrevious {
		newMod = models.Mod{ID: item.FS.ID, Name: item.Name}
	}
	if item.FS.ModType != "" {
		newMod.Type = models.ModType(item.FS.ModType)
	}
	newMod.ApplyInstall(enable, forgeIdentity, time.Now())
	if err == nil {
		l.Mods[item.FS.ID] = newMod
	}
	transaction := installTransaction{
		Version: 1,
		ID:      item.FS.ID,
		Phase:   installPrepared,
		HadOld:  hadPrevious,
		NewMod:  newMod,
	}
	if hadPrevious {
		old := previous
		transaction.OldMod = &old
	}
	marker := installMarkerPath(s.active, item.FS.ID)
	markerPrepared := false
	if err == nil {
		err = s.writeInstallMarker(marker, transaction)
		markerPrepared = err == nil
		if markerPrepared && s.installTransactionHook != nil {
			s.installTransactionHook("after-prepared-marker")
		}
	}
	if err == nil {
		var metadata *modmanager.Metadata
		if forgeIdentity != nil {
			metadata = &modmanager.Metadata{Forge: forgeIdentity}
		}
		err = modmanager.AddModWithMetadata(l, item.FS.ID, item.Name, item.FS.ModType, archivePath, enable, metadata)
	}
	if err == nil {
		err = s.installModTree(ctx, item.Root, item.FS.ID, func() {
			if progress != nil {
				progress(models.TaskStageInstallArchiveStage, nil)
			}
		})
		if err == nil && progress != nil {
			// This existing progress boundary is after replacement and
			// before manifest persistence.
			progress(models.TaskStageInstallArchiveStage, nil)
		}
	}
	if err != nil && markerPrepared {
		if recoveryErr := recoverInstallTransaction(
			s.active,
			marker,
			installCommittedMarkerPath(s.active, item.FS.ID),
			transaction,
			nil,
		); recoveryErr != nil {
			err = fmt.Errorf("%w (recovery failed: %v)", err, recoveryErr)
		}
	}
	_ = stager.CleanUp(item.IsStaging, item.Root)
	if err != nil {
		if hadPrevious {
			l.Mods[item.FS.ID] = previous
		} else {
			delete(l.Mods, item.FS.ID)
		}
		s.active.manifest.Mods = l.Mods
		if _, markerErr := os.Stat(marker); os.IsNotExist(markerErr) && snapshot != "" {
			_ = os.RemoveAll(snapshot)
		}
		return err
	}
	committed, finishErr := s.finishInstallTransaction(transaction)
	if finishErr == nil {
		return nil
	}
	restoreErr := recoverInterruptedInstall(s.active)
	l.Mods = s.active.manifest.Mods
	if restoreErr != nil {
		return fmt.Errorf("%w (recovery failed: %v)", finishErr, restoreErr)
	}
	if committed {
		return nil
	}
	return finishErr
}

func (s *Service) finishCancelled(e *task_progress.Emitter, in models.InstallModArchivesInput, mods map[string]models.Mod) {
	s.active.manifest.Mods = mods
	e.Cancelled()
	if s.sendWorkspace != nil {
		s.sendWorkspaceSnapshotLocked(models.WorkspaceEvent{Type: models.WorkspaceEventModInstallCompleted, TaskID: in.TaskID, LibraryID: in.LibraryID, ExecutionID: e.Receipt().ExecutionID, ClientAttemptID: e.Receipt().ClientAttemptID, Failures: []models.ArchiveFailure{}})
	}
}
func archiveError(err error) models.Error {
	var coded *models.Error
	if errors.As(err, &coded) {
		return *coded
	}
	return models.Error{Code: "Unexpected", Data: err.Error()}
}
