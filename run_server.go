//go:build server

package main

import (
	"context"
	"html/template"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

func runPlatform(appBackend *backend.App) { runServer(appBackend) }

type serverConfig struct {
	Host string
	Port int
}

func serverOptions() serverConfig {
	options := serverConfig{Host: "127.0.0.1", Port: 8080}
	if host := os.Getenv("MODKEEPER_SERVER_HOST"); host != "" {
		options.Host = host
	}
	if port := os.Getenv("MODKEEPER_SERVER_PORT"); port != "" {
		parsed, err := strconv.Atoi(port)
		if err != nil || parsed < 1 || parsed > 65535 {
			log.Printf("modkeeper: ignoring invalid MODKEEPER_SERVER_PORT %q", port)
		} else {
			options.Port = parsed
		}
	}
	return options
}

func runServer(appBackend *backend.App) {
	bus := uiapp.NewEventBus()
	uiBackend := uiapp.NewDesktopBackend(appBackend, bus)
	if appBackend.InitErr != nil {
		log.Printf("modkeeper: config/library initialization failed: %v", appBackend.InitErr)
	} else if err := appBackend.Start(); err != nil {
		log.Printf("modkeeper: startup load failed: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	api := http.NewServeMux()
	lifecycle := registerServerHandlers(api, uiBackend, bus, appBackend)
	defer lifecycle.Stop()
	mux.Handle("/api/", sameOriginMutations(api))
	static, err := webFS()
	if err != nil {
		log.Printf("modkeeper: load embedded web assets: %v", err)
		return
	}
	if err := registerWebAssets(mux, static); err != nil {
		log.Printf("modkeeper: load web bootstrap: %v", err)
		return
	}
	options := serverOptions()
	address := options.Host + ":" + strconv.Itoa(options.Port)
	log.Printf("Server mode enabled; listening on %s", address)
	server := &http.Server{Addr: address, Handler: mux}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)
	select {
	case sig := <-shutdown:
		log.Printf("modkeeper: received %s; shutting down", sig)
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			log.Printf("modkeeper: server failed: %v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("modkeeper: stop HTTP server: %v", err)
		_ = server.Close()
	}
	lifecycle.Stop()
}

func registerServerHandlers(api *http.ServeMux, uiBackend uiapp.Backend, bus *uiapp.EventBus, appBackend *backend.App) *uiapp.ServerLifecycle {
	lifecycle := uiapp.RegisterWebHandlers(api, uiBackend, bus, appBackend.TaskWaiter())
	return lifecycle
}

func registerWebAssets(mux *http.ServeMux, static fs.FS) error {
	index, err := template.ParseFS(static, "index.html")
	if err != nil {
		return err
	}
	// The bootstrap runs before MyGo can resolve the browser's locale.
	msgs := locales.In("")
	data := struct{ Title, Loading, StartFailed string }{
		msgs.CommonWindowTitle(), msgs.WebLoading(), msgs.WebStartFailed(),
	}
	serveIndex := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := index.Execute(w, data); err != nil {
			log.Printf("modkeeper: render web bootstrap: %v", err)
		}
	}
	mux.HandleFunc("GET /{$}", serveIndex)
	mux.HandleFunc("GET /index.html", serveIndex)
	mux.Handle("/", http.FileServer(http.FS(static)))
	return nil
}

func webFS() (fs.FS, error) {
	return fs.Sub(webAssets, webAssetsDir)
}

func sameOriginMutations(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			origin, err := url.Parse(r.Header.Get("Origin"))
			if err != nil || origin.Host == "" || origin.Host != r.Host || (origin.Scheme != "http" && origin.Scheme != "https") {
				http.Error(w, "same-origin request required", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func init() {
	_ = mime.AddExtensionType(".wasm", "application/wasm")
}
