//go:build !js

package testkit

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"os"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestHTTPFixtureUsesApplicationHandlersForRealWorkspaceAndArchive(t *testing.T) {
	f := NewFixture(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	bus := uiapp.NewEventBus()
	mux := http.NewServeMux()
	uiapp.RegisterHandlers(mux, uiapp.NewDesktopBackend(f.App, bus), bus)
	server := NewHTTPFixture(t, func(target *http.ServeMux) { target.Handle("/", mux) })
	commandRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/command", bytes.NewBufferString(`{"name":"GetLibraryWorkspace","input":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	commandRequest.Header.Set("Content-Type", "application/json")
	commandRequest.Header.Set("Origin", server.URL)
	commandRequest.Header.Set("X-Modkeeper-Request", "1")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	command, err := client.Do(commandRequest)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(command.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	_ = command.Body.Close()
	if result.Error != "" {
		t.Fatalf("workspace command failed: %s", result.Error)
	}
	var workspace models.LibraryWorkspace
	if err := json.Unmarshal(result.Result, &workspace); err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("application HTTP handler returned no active library")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "upload.zip")
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(part)
	entry, err := archive.Create("SPT/user/mods/httpmod/plugin.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("real archive payload")); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	uploadRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/archive", &body)
	if err != nil {
		t.Fatal(err)
	}
	uploadRequest.Header.Set("Content-Type", writer.FormDataContentType())
	uploadRequest.Header.Set("Origin", server.URL)
	uploadRequest.Header.Set("X-Modkeeper-Request", "1")
	response, err := client.Do(uploadRequest)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(response.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if uploaded.Path == "" {
		t.Fatal("archive upload did not return a handle")
	}
	input, err := json.Marshal(models.InstallModArchivesInput{TaskID: "http-upload-task", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{uploaded.Path}})
	if err != nil {
		t.Fatal(err)
	}
	installBody, err := json.Marshal(struct {
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}{Name: "InstallModArchives", Input: input})
	if err != nil {
		t.Fatal(err)
	}
	installRequest, err := http.NewRequest(http.MethodPost, server.URL+"/api/command", bytes.NewReader(installBody))
	if err != nil {
		t.Fatal(err)
	}
	installRequest.Header.Set("Content-Type", "application/json")
	installRequest.Header.Set("Origin", server.URL)
	installRequest.Header.Set("X-Modkeeper-Request", "1")
	installResponse, err := client.Do(installRequest)
	if err != nil {
		t.Fatal(err)
	}
	var installed struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(installResponse.Body).Decode(&installed); err != nil {
		t.Fatal(err)
	}
	_ = installResponse.Body.Close()
	if installed.Error != "" {
		t.Fatalf("install uploaded archive: %s", installed.Error)
	}
	f.App.Library.Wait()
	updated, err := f.App.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.ModsByLibraryID[*workspace.ActiveLibraryID]) == 0 {
		t.Fatal("uploaded archive did not install into real workspace")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("archive handler did not write upload data under temp root")
	}
}
