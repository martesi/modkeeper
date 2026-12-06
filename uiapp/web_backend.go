//go:build js

package uiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
)

type WebBackend struct {
	baseURL     string
	client      *http.Client
	bus         *EventBus
	epoch       string
	startup     sync.Once
	startupDone chan struct{}
	startupErr  error
}

// NewWebBackend creates an HTTP-backed implementation for browser builds.
func NewWebBackend(baseURL string, bus *EventBus) *WebBackend {
	return &WebBackend{baseURL: strings.TrimRight(baseURL, "/"), client: http.DefaultClient, bus: bus, startupDone: make(chan struct{})}
}

// WaitForStartupCheckpoint waits for the event poller's initial session
// checkpoint. The poller is the sole owner of this startup handshake.
func (b *WebBackend) WaitForStartupCheckpoint() error {
	<-b.startupDone
	return b.startupErr
}

func (b *WebBackend) command(name string, input, output any) error {
	requestBody, err := json.Marshal(struct {
		Name  string `json:"name"`
		Input any    `json:"input"`
	}{Name: name, Input: input})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, b.baseURL+"/api/command", bytes.NewReader(requestBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Modkeeper-Request", "1")
	response, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("API request failed (%s): %s", response.Status, strings.TrimSpace(string(body)))
	}
	result, err := decodeAPIResponse(response.Body)
	if err != nil {
		return err
	}
	if output == nil || len(result) == 0 || string(result) == "null" {
		return nil
	}
	return json.Unmarshal(result, output)
}

func (b *WebBackend) ApplyWindowEffect(isDark *bool) error {
	return b.command(CommandApplyWindowEffect, struct {
		IsDark *bool `json:"isDark"`
	}{isDark}, nil)
}
func (b *WebBackend) ForgeSearch(query string, modPage, addonPage, perPage uint32) (*models.ForgeSearchResponse, error) {
	var result models.ForgeSearchResponse
	err := b.command(CommandForgeSearch, struct {
		Query     string `json:"query"`
		ModPage   uint32 `json:"modPage"`
		AddonPage uint32 `json:"addonPage"`
		PerPage   uint32 `json:"perPage"`
	}{query, modPage, addonPage, perPage}, &result)
	return &result, err
}
func (b *WebBackend) ForgeModDetail(kind string, id uint32) (*models.ForgeDetail, error) {
	var result models.ForgeDetail
	err := b.command(CommandForgeModDetail, struct {
		Kind string `json:"kind"`
		ID   uint32 `json:"id"`
	}{kind, id}, &result)
	return &result, err
}
func (b *WebBackend) ForgeModVersions(kind string, id, page uint32) (*models.ForgeVersionsPage, error) {
	var result models.ForgeVersionsPage
	err := b.command(CommandForgeModVersions, struct {
		Kind string `json:"kind"`
		ID   uint32 `json:"id"`
		Page uint32 `json:"page"`
	}{kind, id, page}, &result)
	return &result, err
}
func (b *WebBackend) ForgeAddonVersions(id, page uint32) (*models.ForgeVersionsPage, error) {
	var result models.ForgeVersionsPage
	err := b.command(CommandForgeAddonVersions, struct {
		ID   uint32 `json:"id"`
		Page uint32 `json:"page"`
	}{id, page}, &result)
	return &result, err
}
func (b *WebBackend) ForgeDownloadVersion(input models.ForgeDownloadVersionInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(CommandForgeDownloadVersion, input, &result)
	return &result, err
}
func (b *WebBackend) ForgeMatchInstalledMod(input models.ForgeMatchInstalledModInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandForgeMatchInstalledMod, input, &result)
	return &result, err
}
func (b *WebBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandGetLibraryWorkspace, nil, &result)
	return &result, err
}
func (b *WebBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	request, err := http.NewRequest(http.MethodGet, b.baseURL+"/api/checkpoint", nil)
	if err != nil {
		return nil, err
	}
	response, err := b.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("checkpoint request failed (%s): %s", response.Status, strings.TrimSpace(string(body)))
	}
	result, err := decodeAPIResponse(response.Body)
	if err != nil {
		return nil, err
	}
	var checkpoint models.LibraryCheckpoint
	if err := json.Unmarshal(result, &checkpoint); err != nil {
		return nil, err
	}
	return &checkpoint, nil
}
func (b *WebBackend) CreateLibrary(input models.CreateLibraryInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandCreateLibrary, input, &result)
	return &result, err
}
func (b *WebBackend) ActivateLibrary(input models.ActivateLibraryInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandActivateLibrary, input, &result)
	return &result, err
}
func (b *WebBackend) RenameLibrary(input models.RenameLibraryInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandRenameLibrary, input, &result)
	return &result, err
}
func (b *WebBackend) DeleteLibrary(input models.DeleteLibraryInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandDeleteLibrary, input, &result)
	return &result, err
}
func (b *WebBackend) BulkUpdateMods(input models.BulkUpdateModsInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandBulkUpdateMods, input, &result)
	return &result, err
}
func (b *WebBackend) SyncMods(input models.SyncModsInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(CommandSyncMods, input, &result)
	return &result, err
}
func (b *WebBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	var result models.LibraryWorkspace
	err := b.command(CommandSetDeploymentPolicy, input, &result)
	return &result, err
}
func (b *WebBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(CommandInstallModArchives, input, &result)
	return &result, err
}
func (b *WebBackend) CancelTask(taskID, libraryID string) error {
	return b.command(CommandCancelTask, struct {
		TaskID    string `json:"taskId"`
		LibraryID string `json:"libraryId"`
	}{taskID, libraryID}, nil)
}
func (b *WebBackend) RebuildLibraryCache(input models.RebuildLibraryCacheInput) (*models.OperationAccepted, error) {
	var result models.OperationAccepted
	err := b.command(CommandRebuildLibraryCache, input, &result)
	return &result, err
}
func (b *WebBackend) GetSettings() (config.AppSettings, error) {
	var result config.AppSettings
	err := b.command(CommandGetSettings, nil, &result)
	return result, err
}
func (b *WebBackend) SaveSettings(settings config.AppSettings) (config.AppSettings, error) {
	var result config.AppSettings
	err := b.command(CommandSaveSettings, settings, &result)
	return result, err
}
func (b *WebBackend) ListDirectory(path string) ([]DirectoryEntry, error) {
	var result []DirectoryEntry
	err := b.command(CommandListDirectory, struct {
		Path string `json:"path"`
	}{path}, &result)
	return result, err
}
func (b *WebBackend) HomeDirectory() (string, error) {
	var result string
	err := b.command(CommandHomeDirectory, nil, &result)
	return result, err
}
func (b *WebBackend) Log(message string) error {
	return b.command(CommandLog, struct {
		Message string `json:"message"`
	}{message}, nil)
}
func (b *WebBackend) OpenPath(path string) error {
	return b.command(CommandOpenPath, struct {
		Path string `json:"path"`
	}{path}, nil)
}

// UploadArchive sends selected browser bytes to the server and returns the
// server-owned temporary path needed by InstallModArchives.
func (b *WebBackend) UploadArchive(ctx context.Context, filename string, archive io.Reader) (string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, archive); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/api/archive", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Modkeeper-Request", "1")
	response, err := b.client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return "", fmt.Errorf("archive upload failed (%s): %s", response.Status, strings.TrimSpace(string(data)))
	}
	var result struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", err
	}
	if result.Error != "" {
		return "", errors.New(result.Error)
	}
	return result.Path, nil
}

// UploadBrowserFile passes a browser File or Blob directly to fetch/FormData.
// Unlike UploadArchive, it does not copy the file bytes into Go memory. MyGo's
// current drop callback does not expose this value, so callers need a native
// browser file-selection bridge before they can use this path.
func (b *WebBackend) UploadBrowserFile(ctx context.Context, file js.Value) (string, error) {
	form := js.Global().Get("FormData").New()
	nameValue := file.Get("name")
	name := ""
	if nameValue.Type() == js.TypeString {
		name = nameValue.String()
	}
	if name == "" {
		name = "archive"
	}
	form.Call("append", "file", file, name)
	controller := js.Global().Get("AbortController").New()
	stop := context.AfterFunc(ctx, func() { controller.Call("abort") })
	defer stop()
	options := js.ValueOf(map[string]any{"method": "POST"})
	options.Set("body", form)
	options.Set("signal", controller.Get("signal"))
	headers := js.Global().Get("Headers").New()
	headers.Call("set", "X-Modkeeper-Request", "1")
	options.Set("headers", headers)
	response, err := awaitJSPromise(js.Global().Call("fetch", b.baseURL+"/api/archive", options))
	if err != nil {
		return "", err
	}
	if !response.Get("ok").Bool() {
		return "", fmt.Errorf("archive upload failed (%d)", response.Get("status").Int())
	}
	value, err := awaitJSPromise(response.Call("json"))
	if err != nil {
		return "", err
	}
	data := js.Global().Get("JSON").Call("stringify", value).String()
	var result struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return "", err
	}
	if result.Error != "" {
		return "", errors.New(result.Error)
	}
	return result.Path, nil
}

func awaitJSPromise(promise js.Value) (js.Value, error) {
	type settled struct {
		value js.Value
		err   string
	}
	result := make(chan settled, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any { result <- settled{value: args[0]}; return nil })
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "browser request failed"
		if len(args) > 0 {
			message = args[0].String()
		}
		result <- settled{err: message}
		return nil
	})
	defer resolve.Release()
	defer reject.Release()
	promise.Call("then", resolve, reject)
	value := <-result
	if value.err != "" {
		return js.Undefined(), errors.New(value.err)
	}
	return value.value, nil
}

// StartEventPolling polls the HTTP event cursor until ctx is cancelled.
func (b *WebBackend) StartEventPolling(ctx context.Context) {
	b.startup.Do(func() {
		go func() {
			state := b.bus.SessionState()
			checkpoint, err := b.initialCheckpoint(ctx, state)
			b.startupErr = err
			close(b.startupDone)
			if err != nil {
				return
			}
			if err := ctx.Err(); err != nil {
				return
			}
			state.SetCursors(checkpoint.Epoch, checkpoint.AfterCursor, 0)
			b.epoch = checkpoint.Epoch
			b.bus.setEpoch(checkpoint.Epoch)
			cursor := checkpoint.AfterCursor
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				if err := b.pollOnce(ctx, &cursor); err != nil {
					log.Printf("modkeeper: poll events: %v", err)
					if ctx.Err() != nil {
						return
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

func (b *WebBackend) initialCheckpoint(ctx context.Context, state *SessionState) (*models.LibraryCheckpoint, error) {
	generation := state.BeginRecovery()
	for {
		checkpoint, err := b.GetCheckpoint()
		if err == nil && validCheckpoint(checkpoint) {
			result := state.ApplyWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
			if snapshotAccepted(result) {
				return checkpoint, nil
			}
		}
		select {
		case <-ctx.Done():
			state.ResolveRecovery(generation)
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (b *WebBackend) recoveryCheckpoint(ctx context.Context, state *SessionState, epoch string) (uint64, *models.LibraryCheckpoint, error) {
	generation := state.BeginRecovery()
	for {
		checkpoint, err := b.GetCheckpoint()
		if err == nil && validCheckpoint(checkpoint) && (epoch == "" || checkpoint.Epoch == epoch) {
			result := state.ApplyRecoveryWorkspaceSnapshot(generation, checkpoint.VersionedWorkspace)
			if snapshotAccepted(result) {
				return generation, checkpoint, nil
			}
		}
		select {
		case <-ctx.Done():
			state.ResolveRecovery(generation)
			return generation, nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

type eventPage struct {
	Events       []apiEvent    `json:"events"`
	Next         uint64        `json:"next"`
	Epoch        string        `json:"epoch"`
	MissingRange *MissingRange `json:"missingRange"`
}

func (b *WebBackend) getEvents(ctx context.Context, after uint64) (eventPage, error) {
	var result eventPage
	endpoint := b.baseURL + "/api/events?after=" + url.QueryEscape(fmt.Sprint(after))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return result, err
	}
	response, err := b.client.Do(req)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, fmt.Errorf("event poll failed: %s", response.Status)
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return result, err
	}
	return result, nil
}

func (b *WebBackend) pollOnce(ctx context.Context, cursor *uint64) error {
	result, err := b.getEvents(ctx, *cursor)
	if err != nil {
		return err
	}
	if b.epoch != "" && result.Epoch != b.epoch {
		generation, checkpoint, err := b.recoveryCheckpoint(ctx, b.bus.SessionState(), result.Epoch)
		if err != nil {
			return err
		}
		// Event cursors are scoped to an epoch. The old cursor can be ahead of
		// the replacement epoch's checkpoint, so replay the new stream from its
		// own beginning instead of treating the old response as a boundary.
		replayEvents, err := b.eventsThroughCheckpoint(ctx, checkpoint)
		if err != nil {
			b.bus.SessionState().ResolveRecovery(generation)
			return err
		}
		data, _ := json.Marshal(map[string]any{"reason": "server_restart", "epoch": checkpoint.Epoch, "workspace": checkpoint.VersionedWorkspace})
		if err := publishReplay(b.bus, replayEvents, data); err != nil {
			b.bus.SessionState().ResolveRecovery(generation)
			return err
		}
		b.bus.SessionState().ResolveRecovery(generation)
		b.epoch = result.Epoch
		b.bus.setEpoch(result.Epoch)
		*cursor = checkpoint.AfterCursor
		b.bus.AtSequence(func(local uint64) { b.bus.SessionState().SetCursors(checkpoint.Epoch, checkpoint.AfterCursor, local) })
		return nil
	}
	resetReason := ""
	for _, event := range result.Events {
		if event.Kind == EventReset {
			var reset struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(event.Data, &reset)
			resetReason = reset.Reason
			if resetReason == "" {
				resetReason = "unspecified_reset"
			}
			break
		}
	}
	if resetReason != "" {
		generation, checkpoint, err := b.recoveryCheckpoint(ctx, b.bus.SessionState(), result.Epoch)
		if err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"reason": resetReason, "epoch": checkpoint.Epoch, "workspace": checkpoint.VersionedWorkspace})
		if resetReason == "future_cursor" {
			replayEvents, err := b.eventsThroughCheckpoint(ctx, checkpoint)
			if err != nil {
				b.bus.SessionState().ResolveRecovery(generation)
				return err
			}
			if err := publishReplay(b.bus, replayEvents, data); err != nil {
				b.bus.SessionState().ResolveRecovery(generation)
				return err
			}
			b.bus.SessionState().ResolveRecovery(generation)
			b.epoch = result.Epoch
			b.bus.setEpoch(result.Epoch)
			*cursor = checkpoint.AfterCursor
			b.bus.AtSequence(func(local uint64) { b.bus.SessionState().SetCursors(checkpoint.Epoch, checkpoint.AfterCursor, local) })
			return nil
		} else if err := publishReplay(b.bus, result.Events, data); err != nil {
			b.bus.SessionState().ResolveRecovery(generation)
			return err
		} else {
			b.bus.SessionState().ResolveRecovery(generation)
		}
	} else if err := publishReplay(b.bus, result.Events, nil); err != nil {
		return err
	}
	b.epoch = result.Epoch
	b.bus.setEpoch(result.Epoch)
	*cursor = result.Next
	b.bus.AtSequence(func(local uint64) { b.bus.SessionState().SetCursors(result.Epoch, result.Next, local) })
	return nil
}

func (b *WebBackend) eventsThroughCheckpoint(ctx context.Context, checkpoint *models.LibraryCheckpoint) ([]apiEvent, error) {
	page, err := b.getEvents(ctx, 0)
	if err != nil {
		return nil, err
	}
	if page.Epoch != checkpoint.Epoch {
		return nil, errors.New("recovery replay changed epoch")
	}
	events := eventsThrough(page.Events, checkpoint.AfterCursor)
	cursor := min(page.Next, checkpoint.AfterCursor)
	for cursor < checkpoint.AfterCursor {
		page, err = b.getEvents(ctx, cursor)
		if err != nil {
			return nil, err
		}
		if page.Epoch != checkpoint.Epoch || page.Next <= cursor {
			return nil, errors.New("recovery replay expired before checkpoint")
		}
		events = append(events, eventsThrough(page.Events, checkpoint.AfterCursor)...)
		cursor = min(page.Next, checkpoint.AfterCursor)
	}
	return events, nil
}

func eventsThrough(events []apiEvent, cursor uint64) []apiEvent {
	filtered := make([]apiEvent, 0, len(events))
	for _, event := range events {
		if event.Cursor <= cursor {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func snapshotAccepted(result SnapshotResult) bool {
	return result == SnapshotApplied || result == SnapshotDuplicate
}

func validCheckpoint(checkpoint *models.LibraryCheckpoint) bool {
	return checkpoint != nil && checkpoint.Epoch != "" && checkpoint.VersionedWorkspace.ServerEpoch == checkpoint.Epoch && checkpoint.VersionedWorkspace.WorkspaceRevision > 0
}

var _ Backend = (*WebBackend)(nil)
