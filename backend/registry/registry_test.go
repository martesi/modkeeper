package registry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/store"
)

func TestConfigStoreRoundTripAndLegacyDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := store.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Settings.EnableModsOnInstall || cfg.Settings.Language != "en-US" {
		t.Fatalf("defaults: %+v", cfg.Settings)
	}
	cfg.Settings.EnableModsOnInstall = false
	cfg.Settings.AccentColor = "#e91e63"
	if err = store.SaveTo(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings.EnableModsOnInstall || got.Settings.AccentColor != "#e91e63" {
		t.Fatalf("round trip: %+v", got.Settings)
	}
	if err = os.WriteFile(path, []byte("[settings]\ntheme='dark'\nlanguage='en'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = store.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings.Language != "en-US" || !got.Settings.EnableModsOnInstall {
		t.Fatalf("legacy migration: %+v", got.Settings)
	}
}

func TestAttemptAdmissionRetriesLostResponseWithoutRepeatingWork(t *testing.T) {
	registry := NewTaskRegistry()
	calls := 0
	request := func() (models.OperationAccepted, error) {
		calls++
		return models.OperationAccepted{Accepted: true, ClientAttemptID: "attempt-1", ExecutionID: "execution-1", AdmissionCursor: 7, ServerEpoch: "epoch"}, nil
	}

	// The caller discards the first return value, simulating an accepted command
	// whose response is lost in transit.
	_, created, err := registry.AdmitAttempt("attempt-1", "sync:library:task", request)
	if err != nil || !created {
		t.Fatalf("initial admission = created %v, err %v", created, err)
	}
	retry, created, err := registry.AdmitAttempt("attempt-1", "sync:library:task", request)
	if err != nil || created {
		t.Fatalf("same-attempt retry = created %v, err %v", created, err)
	}
	if calls != 1 {
		t.Fatalf("admission callback ran %d times, want once", calls)
	}
	if !retry.Accepted || retry.ExecutionID != "execution-1" || retry.AdmissionCursor != 7 || retry.ClientAttemptID != "attempt-1" {
		t.Fatalf("retry did not recover original receipt: %+v", retry)
	}
}

func TestAttemptAdmissionRejectsAttemptIDReuseAndRetainsOutcome(t *testing.T) {
	registry := NewTaskRegistry()
	calls := 0
	failure := errors.New("library busy")
	admit := func() (models.OperationAccepted, error) {
		calls++
		return models.OperationAccepted{}, failure
	}
	_, created, err := registry.AdmitAttempt("attempt-1", "sync:library-a:task", admit)
	if !created || !errors.Is(err, failure) {
		t.Fatalf("initial rejection = created %v, err %v", created, err)
	}
	_, created, err = registry.AdmitAttempt("attempt-1", "sync:library-b:task", admit)
	var coded *models.Error
	if created || !errors.As(err, &coded) || coded.Code != models.ClientAttemptConflict {
		t.Fatalf("different request reuse = created %v, err %v; want duplicate rejection", created, err)
	}
	_, created, err = registry.AdmitAttempt("attempt-1", "sync:library-a:task", admit)
	if created || !errors.Is(err, failure) {
		t.Fatalf("same request did not retain rejection = created %v, err %v", created, err)
	}
	if calls != 1 {
		t.Fatalf("admission callback ran %d times, want once", calls)
	}
}

func TestTaskRegistryGuardsAndStartupWait(t *testing.T) {
	r := NewTaskRegistry()
	if err := r.AssertActiveLibrary("lib"); err == nil {
		t.Fatal("expected no active library error")
	}
	r.SetActive("lib", true)
	if err := r.AssertActiveLibrary("lib"); err != nil {
		t.Fatal(err)
	}
	if err := r.AssertActiveLibrary("other"); err == nil {
		t.Fatal("expected active library mismatch")
	}
	if err := r.AcquireTaskID("task"); err != nil {
		t.Fatal(err)
	}
	if err := r.AcquireTaskID("task"); err == nil {
		t.Fatal("expected duplicate task ID error")
	}
	r.FinishTaskID("task")
	if err := r.AcquireTaskID("task"); err != nil {
		t.Fatal(err)
	}
	r.FinishStartupLoad(nil)
	if err := r.WaitForStartupLoad(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptConfigPreservedAndFailedSaveDoesNotMutate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.toml")
	bad := []byte("invalid = [")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadFrom(path); err == nil {
		t.Fatal("expected parse failure")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(bad) {
		t.Fatal("corrupt file changed")
	}

	target := filepath.Join(t.TempDir(), "blocked")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveTo(target, config.Default()); err == nil {
		t.Fatal("expected save failure")
	}
}

func TestMigrationUsesManifestIDsAndPathHandle(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "manifest.toml"), []byte(`id = "stable-id"`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := MigrateLegacy([]string{root}, root)
	if len(cfg.KnownLibraries) != 1 || cfg.KnownLibraries[0].ID != "stable-id" || cfg.AppState.ActiveLibraryID == nil {
		t.Fatalf("migration: %+v", cfg)
	}
	if cfg.FindLibraryByHandle(root) == nil {
		t.Fatal("path should be valid removal handle")
	}
}

func TestSettingsRollbackOnSaveError(t *testing.T) {
	s := Service{Store: &store.AppConfigStore{Path: filepath.Join(t.TempDir(), "missing", "directory"), Config: config.Default()}}
	// Make destination path a directory so rename cannot replace it.
	parent := filepath.Dir(s.Store.Path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Store.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveSettings(config.AppSettings{Theme: config.ThemeDark}); err == nil {
		t.Fatal("expected save failure")
	}
	if s.Store.Config.Settings.Theme != config.ThemeSystem {
		t.Fatal("settings were not rolled back")
	}
}

func TestTaskCancellationGateRespectsCancellationBeforeCallbackReturns(t *testing.T) {
	registry := NewTaskRegistry()
	called := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	if _, err := registry.AdmitTask("forge", "lib", func() {
		close(called)
		<-release
	}, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- registry.CancelTask("forge", "lib") }()
	select {
	case <-called:
	case err := <-done:
		t.Fatalf("cancel never reached callback: %v", err)
	}
	if err := registry.DisableTaskCancellation("forge", "lib"); !errors.Is(err, context.Canceled) {
		t.Fatalf("commit gate admitted a cancelled task before its callback returned: %v", err)
	}
}

func TestTaskCancellationGateRejectsCancelAfterCommitWins(t *testing.T) {
	registry := NewTaskRegistry()
	if _, err := registry.AdmitTask("forge", "lib", func() {
		t.Error("cancellation crossed the commit gate")
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := registry.DisableTaskCancellation("forge", "lib"); err != nil {
		t.Fatal(err)
	}
	err := registry.CancelTask("forge", "lib")
	var taskErr *models.Error
	if !errors.As(err, &taskErr) || taskErr.Code != models.TaskNotCancellable {
		t.Fatalf("late cancel = %v", err)
	}
	if err := registry.DisableTaskCancellation("forge", "lib"); err != nil {
		t.Fatalf("late cancel changed the original outcome: %v", err)
	}
}
