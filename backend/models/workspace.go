package models

import (
	"encoding/json"
	"fmt"
	"github.com/martes/modkeeper/backend/config"
)

type LibraryWorkspace struct {
	ServerEpoch        string                   `json:"serverEpoch"`
	WorkspaceRevision  uint64                   `json:"workspaceRevision"`
	RegistryScopeToken string                   `json:"registryScopeToken,omitempty"`
	ActiveLibraryID    *string                  `json:"activeLibraryId,omitempty"`
	Libraries          []LibraryEntry           `json:"libraries"`
	ModsByLibraryID    map[string][]ModSummary  `json:"modsByLibraryId"`
	ToolsByLibraryID   map[string][]ToolSummary `json:"toolsByLibraryId"`
	Settings           config.AppSettings       `json:"settings"`
	ConfigWarning      *string                  `json:"configWarning,omitempty"`
}
type OperationAccepted struct {
	Accepted        bool   `json:"accepted"`
	Cancellable     *bool  `json:"cancellable,omitempty"` // nil means the server did not report this capability.
	ExecutionID     string `json:"executionId"`
	AdmissionCursor uint64 `json:"admissionCursor"`
	ServerEpoch     string `json:"serverEpoch"`
	ClientAttemptID string `json:"clientAttemptId,omitempty"`
}

// LibraryCheckpoint pairs a journal cursor with a coherent workspace capture.
type LibraryCheckpoint struct {
	Epoch              string           `json:"epoch"`
	AfterCursor        uint64           `json:"afterCursor"`
	VersionedWorkspace LibraryWorkspace `json:"versionedWorkspace"`
}
type ArchiveFailure struct {
	ArchivePath string `json:"archivePath"`
	Error       Error  `json:"error"`
}
type ModFailure struct {
	ModID        string `json:"modId"`
	RelativePath string `json:"relativePath,omitempty"`
	Error        Error  `json:"error"`
}
type SyncStatus string
type SyncCause string

const (
	SyncSuccess                 SyncStatus = "success"
	SyncPartialFailure          SyncStatus = "partial_failure"
	SyncFailure                 SyncStatus = "failure"
	SyncCancelled               SyncStatus = "cancelled"
	SyncCauseDiscovery          SyncCause  = "discovery"
	SyncCauseInitialPersistence SyncCause  = "initial_persistence"
	SyncCauseDeployment         SyncCause  = "deployment"
	SyncCauseFinalPersistence   SyncCause  = "final_persistence"
	SyncCauseDiskStateUncertain SyncCause  = "disk_state_uncertain"
)

type CreateLibraryInput struct {
	GameRoot    string  `json:"gameRoot"`
	LibraryRoot *string `json:"libraryRoot"`
	Name        *string `json:"name"`
}
type ActivateLibraryInput struct {
	LibraryID string `json:"libraryId"`
}
type RenameLibraryInput struct {
	LibraryID string `json:"libraryId"`
	Name      string `json:"name"`
}
type DeleteLibraryInput struct {
	LibraryID   string `json:"libraryId"`
	DeleteFiles bool   `json:"deleteFiles"`
}
type BulkAction string
type BulkModAction = BulkAction

const (
	BulkActionEnable  BulkAction = "enable"
	BulkActionDisable BulkAction = "disable"
	BulkActionDelete  BulkAction = "delete"
)

type BulkUpdateModsInput struct {
	LibraryID string     `json:"libraryId"`
	ModIDs    []string   `json:"modIds"`
	Action    BulkAction `json:"action"`
}
type SyncModsInput struct {
	TaskID          string `json:"taskId"`
	LibraryID       string `json:"libraryId"`
	ClientAttemptID string `json:"clientAttemptId,omitempty"`
}
type RebuildLibraryCacheInput struct {
	TaskID          string `json:"taskId"`
	LibraryID       string `json:"libraryId"`
	ClientAttemptID string `json:"clientAttemptId,omitempty"`
}
type InstallModArchivesInput struct {
	TaskID          string   `json:"taskId"`
	LibraryID       string   `json:"libraryId"`
	ExecutionID     string   `json:"executionId,omitempty"` // Deprecated; client execution IDs are ignored.
	ClientAttemptID string   `json:"clientAttemptId,omitempty"`
	ArchivePaths    []string `json:"archivePaths"`
}
type ForgeDownloadVersionInput struct {
	TaskID          string    `json:"taskId"`
	LibraryID       string    `json:"libraryId"`
	ClientAttemptID string    `json:"clientAttemptId,omitempty"`
	Kind            ForgeKind `json:"kind"`
	ItemID          uint64    `json:"itemId"`
	VersionID       uint64    `json:"versionId"`
	RefreshMetadata bool      `json:"refreshMetadata,omitempty"` // Explicit same-session retries require network metadata.

	RetryOfClientAttemptID string `json:"retryOfClientAttemptId,omitempty"` // Identifies the original same-session Forge target.
}
type ForgeMatchInstalledModInput struct {
	LibraryID      string    `json:"libraryId"`
	InstalledModID string    `json:"installedModId"`
	Kind           ForgeKind `json:"kind"`
	ItemID         uint64    `json:"itemId"`
	VersionID      uint64    `json:"versionId"`
	// ExpectedForgeEndpoint binds a MyGo selection to the provider that
	// supplied its IDs. Older direct callers may omit it.
	ExpectedForgeEndpoint string `json:"expectedForgeEndpoint,omitempty"`
}

const (
	WorkspaceEventCacheRebuildCompleted = "cache_rebuild_completed"
	WorkspaceEventModInstallCompleted   = "mod_install_completed"
	WorkspaceEventSyncCompleted         = "sync_completed"
	WorkspaceEventRegistryScopeChanged  = "registry_scope_changed"
)

type WorkspaceEvent struct {
	Type                         string
	TaskID, LibraryID            string
	ExecutionID, ClientAttemptID string
	Failures                     any
	Status                       SyncStatus
	Cause                        SyncCause
	Workspace                    LibraryWorkspace
	CacheStatus                  *CacheStatus
}

func (e WorkspaceEvent) MarshalJSON() ([]byte, error) {
	if e.Type == WorkspaceEventRegistryScopeChanged {
		return json.Marshal(struct {
			Type      string           `json:"type"`
			Workspace LibraryWorkspace `json:"workspace"`
		}{e.Type, e.Workspace})
	}
	if e.Type == WorkspaceEventCacheRebuildCompleted {
		if e.CacheStatus == nil {
			return nil, fmt.Errorf("cache completion requires cache status")
		}
		return json.Marshal(struct {
			Type            string           `json:"type"`
			TaskID          string           `json:"taskId"`
			LibraryID       string           `json:"libraryId"`
			ExecutionID     string           `json:"executionId,omitempty"`
			ClientAttemptID string           `json:"clientAttemptId,omitempty"`
			CacheStatus     *CacheStatus     `json:"cacheStatus"`
			Workspace       LibraryWorkspace `json:"workspace"`
		}{e.Type, e.TaskID, e.LibraryID, e.ExecutionID, e.ClientAttemptID, e.CacheStatus, e.Workspace})
	}
	if e.Type != WorkspaceEventModInstallCompleted && e.Type != WorkspaceEventSyncCompleted {
		return nil, fmt.Errorf("unknown workspace event %q", e.Type)
	}
	failures := e.Failures
	if failures == nil {
		failures = []ModFailure{}
	}
	if e.Type == WorkspaceEventSyncCompleted {
		return json.Marshal(struct {
			Type            string           `json:"type"`
			TaskID          string           `json:"taskId"`
			LibraryID       string           `json:"libraryId"`
			ExecutionID     string           `json:"executionId,omitempty"`
			ClientAttemptID string           `json:"clientAttemptId,omitempty"`
			Failures        any              `json:"failures"`
			Status          SyncStatus       `json:"status"`
			Cause           SyncCause        `json:"cause,omitempty"`
			Workspace       LibraryWorkspace `json:"workspace"`
		}{e.Type, e.TaskID, e.LibraryID, e.ExecutionID, e.ClientAttemptID, failures, e.Status, e.Cause, e.Workspace})
	}
	return json.Marshal(struct {
		Type            string           `json:"type"`
		TaskID          string           `json:"taskId"`
		LibraryID       string           `json:"libraryId"`
		ExecutionID     string           `json:"executionId,omitempty"`
		ClientAttemptID string           `json:"clientAttemptId,omitempty"`
		Failures        any              `json:"failures"`
		Workspace       LibraryWorkspace `json:"workspace"`
	}{e.Type, e.TaskID, e.LibraryID, e.ExecutionID, e.ClientAttemptID, failures, e.Workspace})
}
func (e *WorkspaceEvent) UnmarshalJSON(data []byte) error {
	var v struct {
		Type            string           `json:"type"`
		TaskID          string           `json:"taskId"`
		LibraryID       string           `json:"libraryId"`
		ExecutionID     string           `json:"executionId,omitempty"`
		ClientAttemptID string           `json:"clientAttemptId,omitempty"`
		Failures        json.RawMessage  `json:"failures"`
		Status          SyncStatus       `json:"status"`
		Cause           SyncCause        `json:"cause"`
		CacheStatus     *CacheStatus     `json:"cacheStatus"`
		Workspace       LibraryWorkspace `json:"workspace"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	result := WorkspaceEvent{Type: v.Type, TaskID: v.TaskID, LibraryID: v.LibraryID, ExecutionID: v.ExecutionID, ClientAttemptID: v.ClientAttemptID, CacheStatus: v.CacheStatus, Workspace: v.Workspace, Status: v.Status, Cause: v.Cause}
	switch v.Type {
	case WorkspaceEventRegistryScopeChanged:
	case WorkspaceEventCacheRebuildCompleted:
		if v.CacheStatus == nil {
			return fmt.Errorf("cache completion requires cache status")
		}
	case WorkspaceEventModInstallCompleted:
		var failures []ArchiveFailure
		if err := json.Unmarshal(v.Failures, &failures); err != nil {
			return err
		}
		result.Failures = failures
	case WorkspaceEventSyncCompleted:
		var failures []ModFailure
		if err := json.Unmarshal(v.Failures, &failures); err != nil {
			return err
		}
		result.Failures = failures
	default:
		return fmt.Errorf("unknown workspace event %q", v.Type)
	}
	*e = result
	return nil
}
