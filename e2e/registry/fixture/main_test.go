package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/forge"
)

func TestFixtureModes(t *testing.T) {
	mode := filepath.Join(t.TempDir(), "mode")
	server := httptest.NewServer(fixture(mode, "http://127.0.0.1:1"))
	defer server.Close()
	for _, tc := range []struct {
		mode, path string
		status     int
	}{
		{"empty", "/mods", 200},
		{"populated", "/addons", 200},
		{"error", "/mods", 200},
		{"error", "/addons", 503},
		{"populated", "/image.png", 200},
		{"populated", "/mod/101", 200},
		{"populated", "/mod/101/versions", 200},
		{"populated", "/missing.png", 404},
		{"invalid", "/mods", 500},
	} {
		if err := os.WriteFile(mode, []byte(tc.mode), 0600); err != nil {
			t.Fatal(err)
		}
		resp, err := http.Get(server.URL + tc.path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.mode, tc.path, resp.StatusCode, tc.status)
		}
	}
}

func TestFixtureForgeTransport(t *testing.T) {
	mode := filepath.Join(t.TempDir(), "mode")
	if err := os.WriteFile(mode, []byte("populated"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(fixture(mode, "http://127.0.0.1:1"))
	defer server.Close()
	service := forge.NewService(nil, func() (string, error) { return "4.0.0", nil })
	service.BaseURL = server.URL

	for _, tc := range []struct {
		name string
		call func() (json.RawMessage, error)
		want string
	}{
		{"search", func() (json.RawMessage, error) { return service.Search("Pinned", 1, 1, 20) }, "Pinned Mod"},
		{"detail", func() (json.RawMessage, error) { return service.Detail("mod", 101) }, "Pinned Mod"},
		{"versions", func() (json.RawMessage, error) { return service.Versions("mod", 101, 1) }, "1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := tc.call()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), tc.want) {
				t.Errorf("response %s does not contain %q", body, tc.want)
			}
		})
	}
}
