//go:build !js

package uiapp_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestHostImportCommandsUseHostPaths(t *testing.T) {
	fixture := testkit.NewFixture(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	mod := filepath.Join(home, "unpacked", "SPT", "user", "mods", "web-import")
	if err := os.MkdirAll(mod, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(mod, "index.js")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	bus := uiapp.NewEventBus()
	mux := http.NewServeMux()
	lifecycle := uiapp.RegisterHandlersWithTaskWait(mux, uiapp.NewDesktopBackend(fixture.App, bus), bus, fixture.App.TaskWaiter())
	defer lifecycle.Stop()
	server := httptest.NewServer(mux)
	defer server.Close()
	post := func(name string, input any, got any) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"name": name, "input": input})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/command", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", server.URL)
		req.Header.Set("X-Modkeeper-Request", "1")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var reply struct {
			Result json.RawMessage
			Error  string
		}
		if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || reply.Error != "" {
			t.Fatalf("%s: status %d, %s", name, resp.StatusCode, reply.Error)
		}
		if err := json.Unmarshal(reply.Result, got); err != nil {
			t.Fatal(err)
		}
	}

	var listed uiapp.HostImportDirectory
	post("listHostImportDirectory", "", &listed)
	if !listed.Available || len(listed.Entries) != 1 || listed.Entries[0].Name != "unpacked" || !listed.Entries[0].IsDir {
		t.Fatalf("unpacked mod absent from picker: %+v", listed)
	}
	libraryID := *fixture.Workspace().ActiveLibraryID
	var receipt models.OperationAccepted
	post("installHostModPaths", models.InstallModArchivesInput{
		TaskID: "host-import", LibraryID: libraryID, ArchivePaths: []string{path.Join(listed.Path, "unpacked")},
	}, &receipt)
	if !receipt.Accepted {
		t.Fatal("host path import was not accepted")
	}
	fixture.App.Library.Wait()
	mods := fixture.Workspace().ModsByLibraryID[libraryID]
	if len(mods) != 1 || mods[0].Name != "unpacked" || mods[0].Type != models.ModTypeServer {
		t.Fatalf("host path was not installed: %+v", mods)
	}
	if got, err := os.ReadFile(source); err != nil || string(got) != "fixture" {
		t.Fatalf("host source changed: %q, %v", got, err)
	}
}
