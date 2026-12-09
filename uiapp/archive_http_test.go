//go:build !js

package uiapp

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

type gatedInstallSink struct {
	bus         *EventBus
	entered     chan struct{}
	release     chan struct{}
	releaseOnce sync.Once
}

func (s *gatedInstallSink) unblock() { s.releaseOnce.Do(func() { close(s.release) }) }

type archivePathBackend struct {
	Backend
	mu    sync.Mutex
	paths []string
}

func (b *archivePathBackend) InstallModArchives(input models.InstallModArchivesInput) (*models.OperationAccepted, error) {
	b.mu.Lock()
	b.paths = append([]string(nil), input.ArchivePaths...)
	b.mu.Unlock()
	return b.Backend.InstallModArchives(input)
}

func (s *gatedInstallSink) Progress(event models.TaskProgressEvent) error {
	err := s.bus.PublishProgress(event)
	if event.Stage == models.TaskStageInstallArchives && event.Kind == models.TaskProgressProgress {
		select {
		case <-s.entered:
		default:
			close(s.entered)
		}
		<-s.release
	}
	return err
}
func (s *gatedInstallSink) Workspace(event models.WorkspaceEvent) error {
	return s.bus.PublishWorkspace(event)
}

func TestAPIRealBackendUploadOwnershipRejectsOverlapByExecution(t *testing.T) {
	env := testenv.New(t)
	configPath := filepath.Join(env.Root, "config.toml")
	app := backend.NewAppAt(configPath)
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	bus := NewEventBus()
	sink := &gatedInstallSink{bus: bus, entered: make(chan struct{}), release: make(chan struct{})}
	app.Sink = sink // The install sink must be installed before Start.
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sink.unblock(); app.Library.Wait() })
	root := filepath.Join(env.Root, "library")
	workspace, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &root})
	if err != nil || workspace.ActiveLibraryID == nil {
		t.Fatalf("create library: workspace=%+v err=%v", workspace, err)
	}
	backend := &archivePathBackend{Backend: NewDesktopBackend(app, bus)}
	mux := http.NewServeMux()
	RegisterHandlers(mux, backend, bus)
	server := httptest.NewServer(mux)
	defer server.Close()
	post := func(path, contentType string, body io.Reader) *http.Response {
		req, err := http.NewRequest(http.MethodPost, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", server.URL)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	upload := func(name string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte("test archive"))
		_ = form.Close()
		response := post("/api/archive", form.FormDataContentType(), &body)
		defer response.Body.Close()
		var value struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("upload response: %d", response.StatusCode)
		}
		return value.Path
	}
	command := func(taskID, handle string) *http.Response {
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ExecutionID: "client-forgery", ArchivePaths: []string{handle}})
		body, _ := json.Marshal(map[string]any{"name": CommandInstallModArchives, "input": json.RawMessage(input)})
		return post("/api/command", "application/json", bytes.NewReader(body))
	}
	first := upload("first.zip")
	firstResponse := command("same-task", first)
	defer firstResponse.Body.Close()
	if firstResponse.StatusCode != http.StatusOK {
		t.Fatalf("first install response: %d %s", firstResponse.StatusCode, responseText(firstResponse))
	}
	select {
	case <-sink.entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("real install did not reach install_archives: %s", responseText(firstResponse))
	}
	backend.mu.Lock()
	firstPaths := append([]string(nil), backend.paths...)
	backend.mu.Unlock()
	if len(firstPaths) != 1 {
		t.Fatalf("real backend archive paths=%v", firstPaths)
	}
	if _, err := os.Stat(firstPaths[0]); err != nil {
		t.Fatalf("A's upload disappeared while install was held: %v", err)
	}
	second := upload("second.zip")
	secondResponse := command("same-task", second)
	secondData, _ := io.ReadAll(secondResponse.Body)
	_ = secondResponse.Body.Close()
	if secondResponse.StatusCode != http.StatusOK {
		t.Fatalf("rejected install HTTP status=%d: %s", secondResponse.StatusCode, secondData)
	}
	var secondResult apiResponse
	if err := json.Unmarshal(secondData, &secondResult); err != nil {
		t.Fatal(err)
	}
	if secondResult.Error == "" {
		t.Fatalf("same-task overlap was accepted: %s", secondData)
	}
	sink.unblock()
	app.Library.Wait()
	waitForUploadRemoval(t, firstPaths[0])
	// B's rejected handle remains available. Reusing it after A ends must admit.
	retryResponse := command("same-task", second)
	retryData, _ := io.ReadAll(retryResponse.Body)
	_ = retryResponse.Body.Close()
	if retryResponse.StatusCode != http.StatusOK {
		t.Fatalf("retry B HTTP status=%d: %s", retryResponse.StatusCode, retryData)
	}
	var retryResult apiResponse
	if err := json.Unmarshal(retryData, &retryResult); err != nil {
		t.Fatal(err)
	}
	if retryResult.Error != "" {
		t.Fatalf("rejected execution did not preserve B's handle: %s", retryData)
	}
	app.Library.Wait()
}

func responseText(response *http.Response) string {
	data, _ := io.ReadAll(response.Body)
	return string(data)
}
