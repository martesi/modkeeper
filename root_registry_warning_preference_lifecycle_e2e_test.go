//go:build e2e && !server

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

const (
	registryCleanupChildRootEnv  = "MODKEEPER_E2E_REGISTRY_CLEANUP_ROOT"
	registryCleanupChildNonceEnv = "MODKEEPER_E2E_REGISTRY_CLEANUP_NONCE"
	registryCleanupChildModeEnv  = "MODKEEPER_E2E_REGISTRY_CLEANUP_MODE"
	registryCleanupChildMarker   = ".registry-cleanup-sandbox"
)

func drainRegistryWarningPreferenceLifecycle(
	waitRegistrySubmissions func() error,
	waitBackendTasks func(),
	closeForgeServer func(),
) error {
	if waitRegistrySubmissions != nil {
		if err := waitRegistrySubmissions(); err != nil {
			return fmt.Errorf("wait for Registry submissions: %w", err)
		}
	}
	if waitBackendTasks != nil {
		waitBackendTasks()
	}
	if closeForgeServer != nil {
		closeForgeServer()
	}
	return nil
}

func TestRegistryWarningPreferenceCleanupWaitsForBackendTasksBeforeClosingForgeServer(t *testing.T) {
	requestStarted := make(chan struct{})
	releaseResponse := make(chan struct{})
	var releaseOnce sync.Once
	releaseTask := func() { releaseOnce.Do(func() { close(releaseResponse) }) }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-task":
			close(requestStarted)
			select {
			case <-releaseResponse:
			case <-r.Context().Done():
				return
			}
			_, _ = fmt.Fprint(w, "finished")
		case "/probe":
			_, _ = fmt.Fprint(w, "still-serving")
		default:
			http.NotFound(w, r)
		}
	}))
	serverClosed := make(chan struct{})
	var closeOnce sync.Once
	closeForgeServer := func() {
		closeOnce.Do(func() {
			server.Close()
			close(serverClosed)
		})
	}
	taskDone := make(chan struct{})
	taskErr := make(chan error, 1)
	taskCtx, taskCancel := context.WithTimeout(context.Background(), 10*time.Second)
	taskRequest, err := http.NewRequestWithContext(taskCtx, http.MethodGet, server.URL+"/backend-task", nil)
	if err != nil {
		taskCancel()
		t.Fatal(err)
	}
	go func() {
		defer close(taskDone)
		response, err := http.DefaultClient.Do(taskRequest)
		if err == nil {
			_, err = io.Copy(io.Discard, response.Body)
			if closeErr := response.Body.Close(); err == nil {
				err = closeErr
			}
		}
		taskErr <- err
	}()
	defer func() {
		releaseTask()
		taskCancel()
		select {
		case <-taskDone:
			closeForgeServer()
		case <-time.After(5 * time.Second):
			t.Error("simulated backend task did not stop within the bounded lifecycle-test cleanup")
		}
	}()
	select {
	case <-requestStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("simulated backend task did not reach the local Forge server")
	}

	registryDrained := false
	taskJoinStarted := make(chan struct{})
	lifecycleDone := make(chan error, 1)
	go func() {
		lifecycleDone <- drainRegistryWarningPreferenceLifecycle(
			func() error {
				registryDrained = true
				return nil
			},
			func() {
				if !registryDrained {
					t.Error("backend task join started before Registry submissions drained")
				}
				close(taskJoinStarted)
				<-taskDone
			},
			closeForgeServer,
		)
	}()
	select {
	case <-taskJoinStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not begin joining the admitted backend task")
	}
	select {
	case <-serverClosed:
		t.Fatal("Forge server closed before the admitted backend task completed")
	default:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/probe", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("Forge server stopped serving while backend task was draining: %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil || response.StatusCode != http.StatusOK || string(body) != "still-serving" {
		t.Fatalf("Forge probe while backend task drains = status %d, body %q, read %v, close %v", response.StatusCode, body, readErr, closeErr)
	}

	releaseTask()
	select {
	case err := <-lifecycleDone:
		if err != nil {
			t.Fatalf("ordered Registry/backend/Forge cleanup: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ordered cleanup did not complete after the backend task joined")
	}
	if err := <-taskErr; err != nil {
		t.Fatalf("simulated backend request failed: %v", err)
	}
	select {
	case <-serverClosed:
	default:
		t.Fatal("Forge server remained open after backend task cleanup completed")
	}
}

func TestRegistryWarningPreferenceCleanupLeavesForgeOpenWhenRegistryDrainFails(t *testing.T) {
	backendWaited := false
	serverClosed := false
	err := drainRegistryWarningPreferenceLifecycle(
		func() error { return errors.New("Registry submission did not drain") },
		func() { backendWaited = true },
		func() { serverClosed = true },
	)
	if err == nil || backendWaited || serverClosed {
		t.Fatalf("failed Registry drain cleanup = err %v, backendWaited %v, serverClosed %v; want stop before backend join and server close", err, backendWaited, serverClosed)
	}
}

func TestRegistryWarningPreferenceCleanupBeforeRootInitializationAllowsFixtureCleanup(t *testing.T) {
	var phases []string
	err := drainRegistryWarningPreferenceLifecycle(
		func() error { return waitForRegistryInstallUIWorkForCleanup(false, nil) },
		func() { phases = append(phases, "backend-joined") },
		func() { phases = append(phases, "forge-server-closed") },
	)
	if err != nil || len(phases) != 2 || phases[0] != "backend-joined" || phases[1] != "forge-server-closed" {
		t.Fatalf("cleanup after setup failure before root startup: err=%v phases=%v; want backend join then Forge close", err, phases)
	}
}

func TestRegistryWarningPreferenceCleanupWhileRootInitializationIsPendingDoesNotAdvance(t *testing.T) {
	backendJoined, forgeClosed := false, false
	err := drainRegistryWarningPreferenceLifecycle(
		func() error { return waitForRegistryInstallUIWorkForCleanup(true, nil) },
		func() { backendJoined = true },
		func() { forgeClosed = true },
	)
	if err == nil || backendJoined || forgeClosed {
		t.Fatalf("cleanup while root initialization is pending: err=%v backendJoined=%v forgeClosed=%v; want no cleanup advance", err, backendJoined, forgeClosed)
	}
}

func TestRegistryWarningPreferenceCleanupControlledChildDrainBoundary(t *testing.T) {
	t.Run("release drains in order", func(t *testing.T) {
		runRegistryCleanupDrainChild(t, "release", 15*time.Second, true)
	})
	t.Run("timeout kills and reaps without cleanup", func(t *testing.T) {
		runRegistryCleanupDrainChild(t, "hold", 8*time.Second, false)
	})
}

func runRegistryCleanupDrainChild(t *testing.T, mode string, timeout time.Duration, release bool) {
	t.Helper()
	root := t.TempDir()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, registryCleanupChildMarker), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	binary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestRegistryWarningPreferenceCleanupDrainChild$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == registryCleanupChildRootEnv || key == registryCleanupChildNonceEnv || key == registryCleanupChildModeEnv {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env,
		registryCleanupChildRootEnv+"="+root,
		registryCleanupChildNonceEnv+"="+nonce,
		registryCleanupChildModeEnv+"="+mode,
	)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start bounded Registry cleanup child: %v", err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	waited := false
	defer func() {
		cancel()
		if !waited {
			// Cancel the CommandContext and wait for Wait to reap the child before
			// the parent test is allowed to clean its private sandbox.
			if err := <-waitDone; err != nil && ctx.Err() == nil {
				t.Errorf("reap Registry cleanup child after test failure: %v", err)
			}
		}
	}()

	waitForRegistryCleanupMarker(t, root, nonce, "registry-wait-started", 3*time.Second)
	markers := registryCleanupReadMarkers(t, root)
	if !registryCleanupMarkersEqual(markers, []string{"registry-action-started", "registry-wait-started"}) {
		t.Fatalf("held Registry drain allowed cleanup to advance: markers=%v", markers)
	}
	serverURL, err := os.ReadFile(filepath.Join(root, "server-url"))
	if err != nil {
		t.Fatalf("read held child Forge URL: %v", err)
	}
	assertRegistryCleanupProbeServes(t, string(serverURL))

	if release {
		if err := os.WriteFile(filepath.Join(root, "release-registry-drain"), []byte(nonce), 0600); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-waitDone:
			waited = true
			if err != nil {
				t.Fatalf("released Registry cleanup child failed: %v\n%s", err, output.String())
			}
		case <-time.After(10 * time.Second):
			waitErr := cancelAndReapRegistryCleanupChild(cancel, waitDone)
			waited = true
			t.Fatalf("released Registry cleanup child did not exit; cancellation wait=%v output=%s", waitErr, output.String())
		}
		if cmd.ProcessState == nil || !cmd.ProcessState.Success() {
			t.Fatalf("released Registry cleanup child did not exit successfully: process state=%v", cmd.ProcessState)
		}
		want := []string{"registry-action-started", "registry-wait-started", "registry-action-released", "registry-drained", "backend-joined", "forge-server-closed", "observer-cleanup"}
		if got := registryCleanupReadMarkers(t, root); !registryCleanupMarkersEqual(got, want) {
			t.Fatalf("released cleanup phases=%v; want exact Registry/backend/server/observer order %v", got, want)
		}
		return
	}

	select {
	case err := <-waitDone:
		waited = true
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) || err == nil {
			t.Fatalf("held Registry cleanup child ended without its forced timeout: context=%v wait=%v output=%s", ctx.Err(), err, output.String())
		}
	case <-time.After(timeout + 5*time.Second):
		waitErr := cancelAndReapRegistryCleanupChild(cancel, waitDone)
		waited = true
		t.Fatalf("CommandContext did not kill the held Registry cleanup child; cancellation wait=%v output=%s", waitErr, output.String())
	}
	if cmd.ProcessState == nil || cmd.ProcessState.Success() {
		t.Fatalf("timed-out Registry cleanup child was not terminated and reaped: process state=%v", cmd.ProcessState)
	}
	if !strings.Contains(output.String(), "registry-cleanup phase=waiting-for-registry-ui") {
		t.Fatalf("timeout output omitted the blocked cleanup phase diagnostic: %s", output.String())
	}
	if got := registryCleanupReadMarkers(t, root); !registryCleanupMarkersEqual(got, []string{"registry-action-started", "registry-wait-started"}) {
		t.Fatalf("forced child timeout allowed backend/server/observer cleanup: markers=%v", got)
	}
}

func TestRegistryWarningPreferenceCleanupDrainChild(t *testing.T) {
	root := os.Getenv(registryCleanupChildRootEnv)
	if root == "" {
		t.Skip("controlled child entry point")
	}
	nonce := os.Getenv(registryCleanupChildNonceEnv)
	if err := validateRegistryCleanupChild(root, nonce); err != nil {
		t.Fatal(err)
	}
	mode := os.Getenv(registryCleanupChildModeEnv)
	if mode != "release" && mode != "hold" {
		t.Fatalf("controlled child mode=%q; want release or hold", mode)
	}
	bus := uiapp.NewEventBus()
	unobserve := bus.Observe(func(uiapp.Event) {})
	t.Cleanup(func() {
		unobserve()
		if err := registryCleanupAppendMarker(root, "observer-cleanup"); err != nil {
			t.Errorf("record observer cleanup: %v", err)
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "serving")
	}))
	if err := os.WriteFile(filepath.Join(root, "server-url"), []byte(server.URL), 0600); err != nil {
		t.Fatal(err)
	}
	libraryID := "registry-cleanup-fixture"
	actionStarted := make(chan struct{})
	actionErr := make(chan error, 1)
	state := &screens.RegistryState{
		ConfirmIncompatible: true,
		PendingLibraryID:    libraryID,
		SelectedVersion:     &models.ForgeVersion{},
		OnInstall: func(id string, _ models.ForgeVersion) {
			if id != libraryID {
				actionErr <- fmt.Errorf("Registry install library ID=%q; want %q", id, libraryID)
				close(actionStarted)
				return
			}
			if err := registryCleanupAppendMarker(root, "registry-action-started"); err != nil {
				actionErr <- err
				close(actionStarted)
				return
			}
			close(actionStarted)
			actionErr <- waitForRegistryCleanupRelease(root, nonce)
		},
	}
	workspace := &models.LibraryWorkspace{ActiveLibraryID: &libraryID}
	tester := ui.NewTester(func(c *ui.Context) {
		if ui.Button(c, "Start Registry action").Clicked() {
			state.ConfirmInstall(c, workspace)
		}
	}, 400, 300)
	if err := tester.Click("Start Registry action"); err != nil {
		t.Fatalf("start controlled Registry action: %v", err)
	}
	select {
	case <-actionStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("controlled Registry install action did not start")
	}
	err := drainRegistryWarningPreferenceLifecycle(
		func() error {
			if err := registryCleanupAppendMarker(root, "registry-wait-started"); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(os.Stderr, "registry-cleanup phase=waiting-for-registry-ui"); err != nil {
				return err
			}
			if err := state.WaitForAsyncWorkForTesting(context.Background()); err != nil {
				return err
			}
			return registryCleanupAppendMarker(root, "registry-drained")
		},
		func() {
			if err := registryCleanupAppendMarker(root, "backend-joined"); err != nil {
				t.Errorf("record backend join: %v", err)
			}
		},
		func() {
			server.Close()
			if err := registryCleanupAppendMarker(root, "forge-server-closed"); err != nil {
				t.Errorf("record Forge close: %v", err)
			}
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-actionErr; err != nil {
		t.Fatalf("controlled Registry action failed: %v", err)
	}
}

func waitForRegistryCleanupRelease(root, nonce string) error {
	for {
		proof, err := os.ReadFile(filepath.Join(root, "release-registry-drain"))
		if err == nil {
			if string(proof) != nonce {
				return fmt.Errorf("Registry drain release proof mismatch")
			}
			return registryCleanupAppendMarker(root, "registry-action-released")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read Registry drain release: %w", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
