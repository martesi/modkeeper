//go:build server

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"

	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestServerStartupConfiguration(t *testing.T) {
	t.Setenv("MODKEEPER_SERVER_HOST", "")
	t.Setenv("MODKEEPER_SERVER_PORT", "")
	if !serverBuild {
		t.Fatal("server build must select headless startup before application.New")
	}
	if got := serverOptions(); got.Host != "127.0.0.1" || got.Port != 8080 {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	t.Setenv("MODKEEPER_SERVER_HOST", "0.0.0.0")
	t.Setenv("MODKEEPER_SERVER_PORT", "12345")
	if got := serverOptions(); got.Host != "0.0.0.0" || got.Port != 12345 {
		t.Fatalf("unexpected overrides: %+v", got)
	}
	t.Setenv("MODKEEPER_SERVER_PORT", "invalid")
	if got := serverOptions(); got.Port != 8080 {
		t.Fatalf("invalid port did not retain default: %+v", got)
	}
}

func TestServerShutdownAfterInitializationFailure(t *testing.T) {
	app := backend.NewAppAt(t.TempDir())
	if app.InitErr == nil {
		t.Fatal("expected app initialization to fail")
	}
	if app.Library != nil {
		t.Fatal("failed app initialization unexpectedly created a library")
	}

	api := http.NewServeMux()
	bus := uiapp.NewEventBus()
	uiBackend := uiapp.NewDesktopBackend(app, bus)
	lifecycle := registerServerHandlers(api, uiBackend, bus, app)
	stopped := make(chan struct{})
	go func() {
		lifecycle.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("server lifecycle did not stop after initialization failure")
	}
}

func TestServerWebBootstrapRendersBothPagePaths(t *testing.T) {
	static, err := webFS()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := registerWebAssets(mux, static); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/index.html"} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		got := response.Body.String()
		if response.Code != http.StatusOK || !strings.Contains(got, locales.WebLoading()) || strings.Contains(got, "{{.") {
			t.Fatalf("%s did not render the localized bootstrap: HTTP %d, %s", path, response.Code, got)
		}
	}
}
