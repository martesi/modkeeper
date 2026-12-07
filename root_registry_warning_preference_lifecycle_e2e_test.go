//go:build e2e && !server

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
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
