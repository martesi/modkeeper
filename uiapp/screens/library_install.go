package screens

import (
	"errors"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

var (
	errArchiveInstallNotAccepted    = errors.New("backend did not accept archive install")
	errInvalidArchiveInstallReceipt = errors.New("backend returned an invalid archive install receipt")
)

type archiveInstaller interface {
	InstallModArchives(models.InstallModArchivesInput) (*models.OperationAccepted, error)
}

// InstallArchivesWithAdmission registers an archive task before dispatch and
// adopts the server receipt so progress belongs to this UI session.
func InstallArchivesWithAdmission(state *uiapp.SessionState, backend archiveInstaller, input models.InstallModArchivesInput) error {
	return InstallPathsWithAdmission(state, backend.InstallModArchives, input)
}

// InstallPathsWithAdmission applies the same task rules to the native and host pickers.
func InstallPathsWithAdmission(state *uiapp.SessionState, install func(models.InstallModArchivesInput) (*models.OperationAccepted, error), input models.InstallModArchivesInput) error {
	attempt, err := state.BeginTask(input.TaskID, input.LibraryID, models.TaskOperationInstall)
	if err != nil {
		return err
	}
	input.ClientAttemptID = attempt.ClientAttemptID
	receipt, err := install(input)
	if err != nil {
		var coded *models.Error
		if errors.As(err, &coded) {
			if coded.Code == models.ClientAttemptConflict {
				state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
			} else {
				state.ForgetTaskAttempt(attempt.ClientAttemptID)
			}
		} else {
			state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
		}
		return err
	}
	if receipt == nil || !receipt.Accepted {
		state.ForgetTaskAttempt(attempt.ClientAttemptID)
		return errArchiveInstallNotAccepted
	}
	if !state.AdoptReceipt(attempt.ClientAttemptID, *receipt) {
		state.MarkTaskAttemptUnknown(attempt.ClientAttemptID)
		return errInvalidArchiveInstallReceipt
	}
	return nil
}
