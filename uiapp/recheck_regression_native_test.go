//go:build !js

package uiapp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/library"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/testenv"
)

type warningGateBackend struct {
	Backend
	entered chan struct{}
	second  chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
	once    sync.Once
}

func (b *warningGateBackend) unblock() { b.once.Do(func() { close(b.release) }) }

func (b *warningGateBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.GetLibraryWorkspace()
	b.mu.Lock()
	b.calls++
	first := b.calls == 1
	second := b.calls == 2
	b.mu.Unlock()
	if first {
		close(b.entered)
		<-b.release
	} else if second {
		close(b.second)
	}
	return workspace, err
}

func TestConcurrentRealBackendSessionsBothReceiveStartupWarning(t *testing.T) {
	env := testenv.New(t)
	app := backend.NewAppAt(filepath.Join(env.Root, "config.toml"))
	if app.InitErr != nil {
		t.Fatal(app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(env.Root, "active")
	if _, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &active}); err != nil {
		t.Fatal(err)
	}
	brokenRoot := filepath.Join(env.Root, "broken")
	broken, err := library.Create(env.GameRoot, brokenRoot, "Broken")
	if err != nil {
		t.Fatal(err)
	}
	app.Library.Store.Config.UpsertLibrary(config.KnownLibrary{ID: broken.DTO().ID, LibraryRoot: brokenRoot})
	if err := app.Library.Store.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken.BackupsDir, "Broken.install.pending"), []byte("pending\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ActivateLibrary(models.ActivateLibraryInput{LibraryID: broken.DTO().ID}); err == nil {
		t.Fatal("invalid recovery marker accepted")
	}
	bus := NewEventBus()
	gate := &warningGateBackend{Backend: NewDesktopBackend(app, bus), entered: make(chan struct{}), second: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(gate.unblock)
	mux := http.NewServeMux()
	RegisterHandlers(mux, gate, bus)
	request := func(body io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/command", body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Modkeeper-Request", "1")
		req.Header.Set("Origin", "http://example.com")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- request(strings.NewReader(`{"name":"GetLibraryWorkspace"}`)) }()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first workspace request did not reach backend")
	}
	secondBodyRead := make(chan struct{})
	secondBodyStarted := make(chan uint64, 1)
	secondBody := &warningRequestBody{Reader: strings.NewReader(`{"name":"GetLibraryWorkspace"}`), read: secondBodyRead, started: secondBodyStarted}
	second := make(chan *httptest.ResponseRecorder, 1)
	go func() { second <- request(secondBody) }()
	var secondGoroutine uint64
	select {
	case <-secondBodyRead:
		secondGoroutine = <-secondBodyStarted
	case <-time.After(5 * time.Second):
		gate.unblock()
		t.Fatal("second workspace request did not reach command dispatch")
	}
	if err := waitForWarningLock(secondGoroutine, gate.second, 5*time.Second); err != nil {
		gate.unblock()
		t.Fatal(err)
	}
	gate.unblock()
	var firstResponse, secondResponse *httptest.ResponseRecorder
	select {
	case firstResponse = <-first:
	case <-time.After(5 * time.Second):
		t.Fatal("first workspace request did not finish after release")
	}
	select {
	case secondResponse = <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("second workspace request deadlocked after first release")
	}
	warning := func(res *httptest.ResponseRecorder) *string {
		var value struct {
			Result struct {
				ConfigWarning *string `json:"configWarning"`
			} `json:"result"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		return value.Result.ConfigWarning
	}
	if warning(firstResponse) == nil || warning(secondResponse) == nil {
		t.Fatalf("concurrent sessions missed warning: first=%s second=%s", firstResponse.Body, secondResponse.Body)
	}
}

type warningRequestBody struct {
	io.Reader
	read    chan struct{}
	started chan uint64
	once    sync.Once
}

func (b *warningRequestBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n > 0 || err == io.EOF {
		b.once.Do(func() {
			b.started <- currentGoroutineID()
			close(b.read)
		})
	}
	return n, err
}

func currentGoroutineID() uint64 {
	var stack [64]byte
	n := runtime.Stack(stack[:], false)
	var id uint64
	_, _ = fmt.Sscanf(string(stack[:n]), "goroutine %d ", &id)
	return id
}

func waitForWarningLock(goroutine uint64, backendCall <-chan struct{}, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	stack := make([]byte, 1<<20)
	header := fmt.Sprintf("goroutine %d ", goroutine)
	for time.Now().Before(deadline) {
		select {
		case <-backendCall:
			return fmt.Errorf("second workspace request reached the backend before the first released the warning lock")
		default:
		}
		n := runtime.Stack(stack, true)
		for _, goroutineStack := range strings.Split(string(stack[:n]), "\n\n") {
			if strings.HasPrefix(goroutineStack, header) && strings.Contains(goroutineStack, "sync.(*Mutex).Lock") {
				return nil
			}
		}
		runtime.Gosched()
	}
	return fmt.Errorf("second request was not observed waiting at the startup-warning lock")
}
