package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

// The loopback fixture publishes a different archive URL and metadata for
// the same release ID only after the previous attempt. A cached retry cannot
// accidentally pass (it would request the old URL again).
func TestForgeTaskRetryWithFreshMetadataAfterCancellationOrFailure(t *testing.T) {
	for _, terminal := range []models.TaskProgressStage{models.TaskStageTaskCancelled, models.TaskStageTaskFailed} {
		t.Run(string(terminal), func(t *testing.T) {
			app, _, root, libraryID := newForgeTestApp(t)
			sink := &captureSink{}
			commit := make(chan models.TaskProgressEvent, 1)
			resumeCommit := make(chan struct{})
			app.Library.SetEventSenders(func(progress models.TaskProgressEvent) error {
				if progress.Stage == models.TaskStageForgeInstall {
					commit <- progress
					select {
					case <-resumeCommit:
					case <-t.Context().Done():
					}
				}
				return sink.Progress(progress)
			}, sink.Workspace)
			defer close(resumeCommit)
			before, err := os.ReadFile(filepath.Join(root, "manifest.toml"))
			if err != nil {
				t.Fatal(err)
			}
			archive, err := os.ReadFile(writeModArchiveContent(t, "RetryFixture.dll", "retry payload"))
			if err != nil {
				t.Fatal(err)
			}

			var retry atomic.Bool
			var metadataRequests, versionsRequests, oldDownloads, newDownloads atomic.Int32
			held := make(chan struct{}, 1)
			aborted := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/mod/501":
					metadataRequests.Add(1)
					guid := "fixture-original"
					if retry.Load() {
						guid = "fixture-refreshed"
					}
					fmt.Fprintf(w, `{"data":{"id":501,"guid":%q,"name":"Synthetic task fixture"}}`, guid)
				case "/mod/501/versions":
					versionsRequests.Add(1)
					path := "/old.zip"
					version := "1.0.0"
					if retry.Load() {
						path, version = "/retry.zip", "1.0.1"
					}
					fmt.Fprintf(w, `{"data":[{"id":503,"version":"9.9.9","link":%q,"content_length":%d},{"id":502,"version":%q,"link":%q,"content_length":%d}]}`,
						"http://"+r.Host+"/unexpected.zip", len(archive), version, "http://"+r.Host+path, len(archive))
				case "/old.zip":
					oldDownloads.Add(1)
					if terminal == models.TaskStageTaskFailed {
						http.Error(w, "synthetic failure", http.StatusBadGateway)
						return
					}
					_, _ = w.Write(archive[:8])
					if err := http.NewResponseController(w).Flush(); err != nil {
						t.Errorf("flush: %v", err)
						return
					}
					held <- struct{}{}
					select {
					case <-r.Context().Done():
						aborted <- struct{}{}
					case <-t.Context().Done():
					}
				case "/retry.zip":
					newDownloads.Add(1)
					_, _ = io.Copy(w, bytes.NewReader(archive))
				default:
					t.Errorf("unexpected Forge request %q", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			app.Forge.BaseURL = server.URL
			input := models.ForgeDownloadVersionInput{
				TaskID: "original-task", LibraryID: libraryID, ClientAttemptID: "original-attempt",
				Kind: models.ForgeKindMod, ItemID: 501, VersionID: 502,
			}
			first, err := app.ForgeDownloadVersion(input)
			if err != nil || first == nil || first.Cancellable == nil || !*first.Cancellable {
				t.Fatalf("first receipt = %v, err = %v", first, err)
			}
			if terminal == models.TaskStageTaskCancelled {
				awaitForgeSignal(t, held, "slow HTTP body")
				waitForForgePartialFile(t, root, 8)
				requireForgeTaskError(t, app.CancelTask(input.TaskID, "wrong-library"), models.InvalidLibrary)
				if err := app.CancelTask(input.TaskID, libraryID); err != nil {
					t.Fatal(err)
				}
				awaitForgeSignal(t, aborted, "HTTP request cancellation")
			}
			waitForForgeTasks(t, app)
			assertForgeTerminal(t, sink, input.TaskID, terminal)
			if len(sink.workspaces) != 1 {
				t.Fatalf("first workspace events: %+v", sink.workspaces)
			}
			event := sink.workspaces[0]
			failures, ok := event.Failures.([]models.ArchiveFailure)
			if wantFailures := terminal == models.TaskStageTaskFailed; !ok || (len(failures) != 0) != wantFailures {
				t.Fatalf("workspace failures after %s = %#v", terminal, event.Failures)
			}
			if mods := event.Workspace.ModsByLibraryID[libraryID]; len(mods) != 0 {
				t.Fatalf("first execution left %d installed mods", len(mods))
			}
			after, err := os.ReadFile(filepath.Join(root, "manifest.toml"))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("first execution touched manifest: %v", err)
			}
			for _, dir := range []string{"mods", "staging", "backups"} {
				entries, err := os.ReadDir(filepath.Join(root, dir))
				if err != nil || len(entries) != 0 {
					t.Fatalf("first execution left %s entries: %v %v", dir, entries, err)
				}
			}
			requireForgeTaskError(t, app.CancelTask(input.TaskID, libraryID), models.TaskNotFound)

			retry.Store(true)
			input.RetryOfClientAttemptID = input.ClientAttemptID
			input.TaskID, input.ClientAttemptID, input.RefreshMetadata = "retry-task", "retry-attempt", true
			other := testenv.New(t)
			otherRoot := filepath.Join(other.Root, "other-library")
			if _, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: other.GameRoot, LibraryRoot: &otherRoot}); err != nil {
				t.Fatal(err)
			}
			wrong := input
			wrong.TaskID, wrong.ClientAttemptID = "wrong-task", "wrong-attempt"
			_, err = app.ForgeDownloadVersion(wrong)
			requireForgeTaskError(t, err, models.InvalidLibrary)
			if metadataRequests.Load() != 1 || versionsRequests.Load() != 1 || newDownloads.Load() != 0 {
				t.Fatal("wrong-library retry fetched Forge data")
			}
			if _, err := app.ActivateLibrary(models.ActivateLibraryInput{LibraryID: libraryID}); err != nil {
				t.Fatal(err)
			}

			second, err := app.ForgeDownloadVersion(input)
			if err != nil || second == nil || second.ExecutionID == first.ExecutionID || second.AdmissionCursor <= first.AdmissionCursor || second.ClientAttemptID != input.ClientAttemptID {
				t.Fatalf("retry did not get fresh admission: first=%+v second=%+v err=%v", first, second, err)
			}
			select {
			case stage := <-commit:
				if stage.Cancellable == nil || *stage.Cancellable {
					t.Fatalf("commit stage offered cancellation: %+v", stage)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("retry did not reach install boundary")
			}
			requireForgeTaskError(t, app.CancelTask(input.TaskID, libraryID), models.TaskNotCancellable)
			resumeCommit <- struct{}{}
			waitForForgeTasks(t, app)
			assertForgeTerminal(t, sink, input.TaskID, models.TaskStageTaskCompleted)
			w, err := app.GetLibraryWorkspace()
			if err != nil {
				t.Fatal(err)
			}
			mods := w.ModsByLibraryID[libraryID]
			if len(mods) != 1 || mods[0].InstalledPath == nil {
				t.Fatalf("retry workspace: %+v", mods)
			}
			assertForgeIdentity(t, mods[0], 501, "fixture-refreshed", "mod", "1.0.1", 502)
			payload, err := os.ReadFile(filepath.Join(*mods[0].InstalledPath, "SPT", "user", "mods", "RetryFixture", "RetryFixture.dll"))
			if err != nil || string(payload) != "retry payload" {
				t.Fatalf("retry payload = %q, err = %v", payload, err)
			}
			if metadataRequests.Load() != 2 || versionsRequests.Load() != 2 || oldDownloads.Load() != 1 || newDownloads.Load() != 1 {
				t.Fatalf("unexpected request totals %d %d %d %d", metadataRequests.Load(), versionsRequests.Load(), oldDownloads.Load(), newDownloads.Load())
			}
		})
	}
}

// Both configured endpoints publish the same numeric release but point to
// different archive bytes. An endpoint change must not rebind a user retry.
func TestForgeRetryUsesOriginalEndpointAtAdmission(t *testing.T) {
	app, _, root, libraryID := newForgeTestApp(t)
	sink := &captureSink{}
	app.Library.SetEventSenders(sink.Progress, sink.Workspace)
	originalArchive, err := os.ReadFile(writeModArchiveContent(t, "Original.dll", "original synthetic bytes"))
	if err != nil {
		t.Fatal(err)
	}
	replacementArchive, err := os.ReadFile(writeModArchiveContent(t, "Replacement.dll", "different synthetic bytes"))
	if err != nil {
		t.Fatal(err)
	}
	var originalRequests, originalDownloads, replacementRequests atomic.Int32
	serve := func(guid string, payload []byte, requests *atomic.Int32, failFirst *atomic.Int32) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			switch r.URL.Path {
			case "/mod/501":
				fmt.Fprintf(w, `{"data":{"id":501,"guid":%q,"name":"Synthetic Forge mod"}}`, guid)
			case "/mod/501/versions":
				fmt.Fprintf(w, `{"data":[{"id":502,"version":"1.0.0","link":%q,"content_length":%d}]}`,
					"http://"+r.Host+"/archive.zip", len(payload))
			case "/archive.zip":
				if failFirst != nil && failFirst.Add(1) == 1 {
					http.Error(w, "first synthetic attempt failed", http.StatusBadGateway)
					return
				}
				w.Header().Set("Content-Type", "application/zip")
				_, _ = w.Write(payload)
			default:
				t.Errorf("unexpected Forge path %q", r.URL.Path)
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(server.Close)
		return server
	}
	original := serve("original-guid", originalArchive, &originalRequests, &originalDownloads)
	replacement := serve("replacement-guid", replacementArchive, &replacementRequests, nil)
	update := func(endpoint string) error {
		settings, err := app.GetSettings()
		if err != nil {
			return err
		}
		settings.ForgeEndpoint = endpoint
		_, err = app.SaveSettings(settings)
		return err
	}
	if err := update(original.URL); err != nil {
		t.Fatal(err)
	}
	input := models.ForgeDownloadVersionInput{TaskID: "original", ClientAttemptID: "original-attempt",
		LibraryID: libraryID, Kind: models.ForgeKindMod, ItemID: 501, VersionID: 502}
	if _, err := app.ForgeDownloadVersion(input); err != nil {
		t.Fatal(err)
	}
	waitForForgeTasks(t, app)
	assertForgeTerminal(t, sink, input.TaskID, models.TaskStageTaskFailed)
	manifestPath := filepath.Join(root, "manifest.toml")
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	retry := input
	retry.TaskID, retry.ClientAttemptID, retry.RefreshMetadata = "blocked", "blocked-attempt", true
	retry.RetryOfClientAttemptID = input.ClientAttemptID
	if err := update(replacement.URL); err != nil {
		t.Fatal(err)
	}
	// A rejection must occur before the library admission hook or any HTTP.
	admit := app.Forge.Hooks.Admit
	var admissions int
	app.Forge.Hooks.Admit = func(in models.ForgeDownloadVersionInput, cancel context.CancelFunc) (string, string, models.OperationAccepted, error) {
		admissions++
		return admit(in, cancel)
	}
	_, err = app.ForgeDownloadVersion(retry)
	requireForgeTaskError(t, err, models.ForgeRetryEndpointChanged)
	if admissions != 0 || replacementRequests.Load() != 0 || originalRequests.Load() != 3 {
		t.Fatalf("blocked retry reached admission or HTTP: admissions %d, original %d, replacement %d",
			admissions, originalRequests.Load(), replacementRequests.Load())
	}
	if after, err := os.ReadFile(manifestPath); err != nil || !bytes.Equal(after, before) {
		t.Fatalf("blocked retry changed the library manifest: %v", err)
	}

	// Restore the original endpoint with an equivalent trailing slash.
	// This hook runs after the retry snapshot and before the real library
	// admission, so a second lookup by the worker would reach replacement.
	if err := update(original.URL + "/"); err != nil {
		t.Fatal(err)
	}
	app.Forge.Hooks.Admit = func(in models.ForgeDownloadVersionInput, cancel context.CancelFunc) (string, string, models.OperationAccepted, error) {
		admissions++
		if err := update(replacement.URL); err != nil {
			return "", "", models.OperationAccepted{}, err
		}
		return admit(in, cancel)
	}
	retry.TaskID, retry.ClientAttemptID = "pinned", "pinned-attempt"
	if _, err := app.ForgeDownloadVersion(retry); err != nil {
		t.Fatal(err)
	}
	waitForForgeTasks(t, app)
	assertForgeTerminal(t, sink, retry.TaskID, models.TaskStageTaskCompleted)
	if admissions != 1 || replacementRequests.Load() != 0 || originalRequests.Load() != 6 {
		t.Fatalf("pinning across admission: admissions %d, original %d, replacement %d",
			admissions, originalRequests.Load(), replacementRequests.Load())
	}
	w, err := app.GetLibraryWorkspace()
	if err != nil || w.Settings.ForgeEndpoint != replacement.URL {
		t.Fatalf("settings did not change during admission: %v", err)
	}
	mods := w.ModsByLibraryID[libraryID]
	if len(mods) != 1 || mods[0].InstalledPath == nil {
		t.Fatalf("pinned retry did not install exactly one mod: %+v", mods)
	}
	assertForgeIdentity(t, mods[0], 501, "original-guid", "mod", "1.0.0", 502)
	path := filepath.Join(*mods[0].InstalledPath, "SPT", "user", "mods", "Original", "Original.dll")
	if b, err := os.ReadFile(path); err != nil || string(b) != "original synthetic bytes" {
		t.Fatalf("pinned retry installed wrong bytes: %q, %v", b, err)
	}
}

func awaitForgeSignal(t *testing.T, ch <-chan struct{}, reason string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", reason)
	}
}

func waitForForgePartialFile(t *testing.T, root string, bytes int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		files, err := filepath.Glob(filepath.Join(root, "staging", "forge-*.zip"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			if info, err := os.Stat(files[0]); err == nil && info.Size() == bytes {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("partially downloaded archive was never staged")
}

func waitForForgeTasks(t *testing.T, app *App) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.Library.Wait()
	}()
	awaitForgeSignal(t, done, "Forge task completion and cleanup")
}

func assertForgeTerminal(t *testing.T, sink *captureSink, taskID string, stage models.TaskProgressStage) {
	t.Helper()
	var events []models.TaskProgressEvent
	for _, event := range sink.progress {
		if event.TaskID == taskID && event.Kind == models.TaskProgressCompleted {
			events = append(events, event)
		}
	}
	if len(events) != 1 || events[0].Stage != stage || events[0].Cancellable == nil || *events[0].Cancellable {
		t.Fatalf("expected one non-cancellable %s event for %s, got %+v", stage, taskID, events)
	}
}

func requireForgeTaskError(t *testing.T, err error, code string) {
	t.Helper()
	var coded *models.Error
	if !errors.As(err, &coded) || coded.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}
