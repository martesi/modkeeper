//go:build e2e && !server

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/screens"
)

const (
	registryWarningPreferenceFailureModeEnv = "MODKEEPER_E2E_REGISTRY_WARNING_PREFERENCE_FAILURE_MODE"
	registryWarningPreferenceFailSecondRoot = "second-root-initialization"
	registryWarningPreferenceCleanupMarker  = ".registry-warning-preference-fixture-cleanup"
)

type registryWarningPreferenceRootWork struct {
	ordinal                 int
	started                 bool
	ready                   bool
	registry                *screens.RegistryState
	settingsSaveStarted     bool
	settingsSaveCompleted   bool
	settingsSaveCompletions chan error
}

type registryWarningPreferenceRootLifecycle struct {
	mu                       sync.Mutex
	roots                    []*registryWarningPreferenceRootWork
	nextFactoryRoot          int
	failureMode              string
	secondRootFactoryEntered chan struct{}
	secondRootFactoryRelease chan struct{}
}

func newRegistryWarningPreferenceRootLifecycle(failureMode string) *registryWarningPreferenceRootLifecycle {
	return &registryWarningPreferenceRootLifecycle{
		failureMode:              failureMode,
		secondRootFactoryEntered: make(chan struct{}),
		secondRootFactoryRelease: make(chan struct{}),
	}
}

func (l *registryWarningPreferenceRootLifecycle) BeginRoot() *registryWarningPreferenceRootWork {
	l.mu.Lock()
	defer l.mu.Unlock()
	work := &registryWarningPreferenceRootWork{
		ordinal:                 len(l.roots) + 1,
		started:                 true,
		settingsSaveCompletions: make(chan error, 1),
	}
	l.roots = append(l.roots, work)
	return work
}

func (l *registryWarningPreferenceRootLifecycle) MarkRootReady(work *registryWarningPreferenceRootWork) {
	l.mu.Lock()
	work.ready = true
	l.mu.Unlock()
}

func (l *registryWarningPreferenceRootLifecycle) RegistryState(work *registryWarningPreferenceRootWork) *screens.RegistryState {
	l.mu.Lock()
	defer l.mu.Unlock()
	return work.registry
}

func (l *registryWarningPreferenceRootLifecycle) MarkSettingsSaveStarted(work *registryWarningPreferenceRootWork) {
	l.mu.Lock()
	work.settingsSaveStarted = true
	l.mu.Unlock()
}

func (l *registryWarningPreferenceRootLifecycle) RegisterRootScreens() {
	uiapp.RegisterRootScreens(func(b uiapp.Backend, eventBus *uiapp.EventBus, manage func()) uiapp.RootScreens {
		work := l.nextRootForFactory()
		rootScreens := desktopRootScreensWithHooks(b, eventBus, manage,
			func(state *screens.RegistryState) {
				l.mu.Lock()
				work.registry = state
				l.mu.Unlock()
			},
			func(state *screens.Settings) {
				state.SetAsyncCompletionHookForTesting(func(err error) {
					work.settingsSaveCompletions <- err
				})
			}, nil, nil)
		if l.failureMode == registryWarningPreferenceFailSecondRoot && work.ordinal == 2 {
			close(l.secondRootFactoryEntered)
			<-l.secondRootFactoryRelease
		}
		return rootScreens
	})
}

func (l *registryWarningPreferenceRootLifecycle) WaitForSecondRootFactory(ctx context.Context) error {
	select {
	case <-l.secondRootFactoryEntered:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *registryWarningPreferenceRootLifecycle) WaitForRootReadiness() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, work := range l.roots {
		if work.started && !work.ready {
			return fmt.Errorf("production desktop root %d readiness was not established", work.ordinal)
		}
		if work.started && work.registry == nil {
			return fmt.Errorf("production desktop root %d did not publish Registry state", work.ordinal)
		}
	}
	return nil
}

func (l *registryWarningPreferenceRootLifecycle) WaitForSettingsSaves(ctx context.Context) error {
	var saveErrors []error
	for _, work := range l.snapshot() {
		l.mu.Lock()
		pending := work.settingsSaveStarted && !work.settingsSaveCompleted
		l.mu.Unlock()
		if !pending {
			continue
		}
		select {
		case err := <-work.settingsSaveCompletions:
			l.mu.Lock()
			work.settingsSaveCompleted = true
			l.mu.Unlock()
			if err != nil {
				saveErrors = append(saveErrors, fmt.Errorf("production Settings save on root %d: %w", work.ordinal, err))
			}
		case <-ctx.Done():
			return fmt.Errorf("wait for production Settings save on root %d: %w", work.ordinal, ctx.Err())
		}
	}
	return errors.Join(saveErrors...)
}

func (l *registryWarningPreferenceRootLifecycle) WaitForRegistryWork(ctx context.Context) error {
	for _, work := range l.snapshot() {
		l.mu.Lock()
		started := work.started
		l.mu.Unlock()
		if !started {
			continue
		}
		state := l.RegistryState(work)
		if state == nil {
			return fmt.Errorf("production desktop root %d has no Registry state to drain", work.ordinal)
		}
		if err := state.WaitForAsyncWorkForTesting(ctx); err != nil {
			return fmt.Errorf("wait for Registry work on root %d: %w", work.ordinal, err)
		}
	}
	return nil
}

func (l *registryWarningPreferenceRootLifecycle) nextRootForFactory() *registryWarningPreferenceRootWork {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.nextFactoryRoot >= len(l.roots) {
		panic("production desktop root factory ran without a tracked root")
	}
	work := l.roots[l.nextFactoryRoot]
	l.nextFactoryRoot++
	return work
}

func (l *registryWarningPreferenceRootLifecycle) snapshot() []*registryWarningPreferenceRootWork {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]*registryWarningPreferenceRootWork(nil), l.roots...)
}

func waitForRegistryWarningPreferenceBackendStartup(ctx context.Context, app *backend.App) error {
	if app == nil || app.Library == nil {
		return fmt.Errorf("backend or library service is unavailable before initial load")
	}
	return waitForRegistryWarningPreferenceBackend(ctx, "initial library load", func() error {
		return app.Library.WaitForInitialLoad()
	})
}

func waitForRegistryWarningPreferenceBackendTasks(ctx context.Context, app *backend.App) error {
	if app == nil || app.Library == nil {
		return fmt.Errorf("backend or library service is unavailable before task drain")
	}
	return waitForRegistryWarningPreferenceBackend(ctx, "backend tasks", func() error {
		app.Library.Wait()
		return nil
	})
}

func waitForRegistryWarningPreferenceBackend(ctx context.Context, phase string, wait func() error) error {
	done := make(chan error, 1)
	go func() { done <- wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("wait for %s: %w", phase, err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for %s: %w", phase, ctx.Err())
	}
}

func exitRegistryWarningPreferenceChildBeforeFixtureCleanup(phase string, err error) {
	_, _ = fmt.Fprintf(os.Stderr, "registry-warning-preference cleanup phase=%s failed; exiting before fixture cleanup: %v\n", phase, err)
	os.Exit(1)
}
