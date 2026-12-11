//go:build !js

package uiapp

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
)

type appearanceOriginTransport struct{ baseURL string }

func (r appearanceOriginTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Origin", r.baseURL)
	return http.DefaultTransport.RoundTrip(req)
}
func TestAppearanceCommandPreservesOtherTabsSettings(t *testing.T) {
	app := backend.NewAppAt(filepath.Join(t.TempDir(), "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	bus := NewEventBus()
	mux := http.NewServeMux()
	desktop := NewDesktopBackend(app, bus)
	lifecycle := RegisterWebHandlers(mux, desktop, bus, nil)
	defer lifecycle.Stop()
	server := httptest.NewServer(mux)
	defer server.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	secondJar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := &http.Client{Jar: jar, Transport: appearanceOriginTransport{server.URL}}, &http.Client{Jar: secondJar, Transport: appearanceOriginTransport{server.URL}}
	call := func(client *http.Client, name string, input, output any) {
		t.Helper()
		if err := doWebCommand(t.Context(), client, server.URL, name, input, output); err != nil {
			t.Fatal(err)
		}
	}
	var tabARead, tabBRead config.AppSettings
	call(a, CommandGetSettings, nil, &tabARead)
	call(b, CommandGetSettings, nil, &tabBRead)
	tabBRead.ForgeEndpoint = "http://127.0.0.1:19471"
	tabBRead.WarnIncompatibleForgeInstall = !tabBRead.WarnIncompatibleForgeInstall
	call(b, CommandSaveSettings, tabBRead, nil)
	before, err := desktop.GetCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	call(a, CommandSaveAppearance, config.AppearancePatch{Theme: config.ThemeDark}, nil)
	var after config.AppSettings
	call(b, CommandGetSettings, nil, &after)
	tabBRead.Theme = config.ThemeDark
	if after != tabBRead {
		t.Fatalf("appearance save changed other settings: got %+v, want %+v", after, tabBRead)
	}
	checkpoint, err := desktop.GetCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if checkpoint.VersionedWorkspace.RegistryScopeToken != before.VersionedWorkspace.RegistryScopeToken {
		t.Fatal("appearance save changed Registry admission")
	}
}
