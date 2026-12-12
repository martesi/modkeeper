//go:build !js

package screens

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/logic"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestArchiveFailureRequiresReselectionThenNewUploadInstalls(t *testing.T) {
	f := testkit.NewFixture(t)
	workspace := f.Workspace()
	if workspace.ActiveLibraryID == nil {
		t.Fatal("fixture has no active library")
	}
	bus := uiapp.NewEventBus()
	f.App.Library.SetEventSenders(bus.PublishProgress, bus.PublishWorkspace)
	backend := uiapp.NewDesktopBackend(f.App, bus)
	center, err := NewTaskCenter(bus, nil, backend)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	uiapp.RegisterHandlers(mux, backend, bus)
	server := httptest.NewServer(mux)
	defer server.Close()
	post := func(path, contentType string, body *bytes.Buffer) *http.Response {
		req, err := http.NewRequest(http.MethodPost, server.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Origin", server.URL)
		req.Header.Set("X-Modkeeper-Request", "1")
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	upload := func(name string, contents []byte) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(contents); err != nil {
			t.Fatal(err)
		}
		_ = form.Close()
		response := post("/api/archive", form.FormDataContentType(), &body)
		defer response.Body.Close()
		var value struct {
			Path  string `json:"path"`
			Error string `json:"error"`
		}
		if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK || value.Path == "" {
			t.Fatalf("upload: status=%d response=%+v", response.StatusCode, value)
		}
		return value.Path
	}
	install := func(taskID, handle string) {
		center.Register(taskID, *workspace.ActiveLibraryID, models.TaskOperationInstall)
		input, _ := json.Marshal(models.InstallModArchivesInput{TaskID: taskID, LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{handle}})
		body, _ := json.Marshal(struct {
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{uiapp.CommandInstallModArchives, input})
		response := post("/api/command", "application/json", bytes.NewBuffer(body))
		defer response.Body.Close()
		var result struct {
			Error string `json:"error"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK || result.Error != "" {
			t.Fatalf("install %s: status=%d error=%s", taskID, response.StatusCode, result.Error)
		}
		f.App.Library.Wait()
		center.ProcessPending()
	}
	invalid := upload("invalid.zip", []byte("not an archive"))
	install("invalid-archive", invalid)
	if center.CanRetry("invalid-archive") {
		t.Fatal("failed archive exposed Retry without a new selection")
	}
	before := append([]logic.TaskHistoryEntry(nil), center.History()...)
	if err := center.Retry("invalid-archive"); err == nil {
		t.Fatal("archive Retry dispatched without a new upload")
	}
	if got := center.History(); len(got) != len(before) || got[0].TaskID != before[0].TaskID {
		t.Fatalf("Retry changed archive history: before=%+v after=%+v", before, got)
	}
	var valid bytes.Buffer
	writer := zip.NewWriter(&valid)
	entry, err := writer.Create("SPT/user/mods/reselected/reselected.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("payload")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	install("new-selection", upload("reselected.zip", valid.Bytes()))
	if len(center.History()) != 2 || center.History()[0].Status != "success" {
		t.Fatalf("new upload did not install successfully: %+v", center.History())
	}
}
