package library

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/martes/modkeeper/backend/deployment"
	"github.com/martes/modkeeper/backend/linker"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/process"
	"github.com/martes/modkeeper/backend/testenv"
)

func TestDeploymentPolicyLinkDefaultsAndRoundTripsPerLibrary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux policy fixture")
	}
	env := testenv.New(t)
	service, err := New(filepath.Join(env.Root, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot}); err != nil {
		t.Fatal(err)
	}
	id := service.active.manifest.ID
	if got := service.active.manifest; got.TargetRuntime != models.TargetWindows || got.DeploymentMethod != models.DeploymentMethodLink {
		t.Fatalf("new-library default policy = %s/%s", got.TargetRuntime, got.DeploymentMethod)
	}
	restarted, err := Load(env.LibraryRoot)
	if err != nil || restarted.manifest.DeploymentMethod != models.DeploymentMethodLink {
		t.Fatalf("new library reopen = %+v, %v", restarted, err)
	}
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	}); err != nil {
		t.Fatal(err)
	}
	if !service.active.manifest.IsDirty {
		t.Fatal("policy change did not mark deployment stale")
	}
	reloaded, err := Load(env.LibraryRoot)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.manifest.TargetRuntime != models.TargetLinux || reloaded.manifest.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatalf("persisted policy = %s/%s", reloaded.manifest.TargetRuntime, reloaded.manifest.DeploymentMethod)
	}
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot}); err != nil {
		t.Fatal(err)
	}
	if service.active.manifest.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatal("reopening an existing Copy library changed its policy")
	}
	secondRoot := filepath.Join(env.Root, "second-library")
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &secondRoot}); err != nil {
		t.Fatal(err)
	}
	firstReload, err := Load(env.LibraryRoot)
	if err != nil || firstReload.manifest.TargetRuntime != models.TargetLinux || firstReload.manifest.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatalf("first library policy changed when switching: %+v, %v", firstReload, err)
	}
	if service.active.manifest.TargetRuntime != models.TargetWindows || service.active.manifest.DeploymentMethod != models.DeploymentMethodLink {
		t.Fatal("second library inherited the first library's policy")
	}
}

func TestTargetOnlyPolicyChangeRetainsLegacyCopyFirst(t *testing.T) {
	env := testenv.New(t)
	service := createPolicyService(t, env)
	// Simulate an existing library created before Link became the default.
	service.active.manifest.DeploymentMethod = models.DeploymentMethodCopyFirst
	if err := service.active.Persist(); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot}); err != nil {
		t.Fatal(err)
	}
	id := service.active.manifest.ID
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopyFirst,
	}); err != nil {
		t.Fatalf("target-only update rejected legacy method: %v", err)
	}
	if service.active.manifest.TargetRuntime != models.TargetLinux || service.active.manifest.DeploymentMethod != models.DeploymentMethodCopyFirst {
		t.Fatalf("target-only update changed policy to %s/%s", service.active.manifest.TargetRuntime, service.active.manifest.DeploymentMethod)
	}
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	}); err != nil {
		t.Fatalf("explicit migration from copy-first rejected: %v", err)
	}
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodCopyFirst,
	}); err == nil {
		t.Fatal("newly selecting copy-first was accepted")
	}
}

func TestLegacyManifestDefaultsAndRejectsUnknownPolicyValues(t *testing.T) {
	env := testenv.New(t)
	if _, err := Create(env.GameRoot, env.LibraryRoot, "legacy"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(env.LibraryRoot, "manifest.toml"))
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.ReplaceAll(string(data), "targetRuntime = \"windows\"\n", "")
	legacy = strings.ReplaceAll(legacy, "deploymentMethod = \"link\"\n", "")
	if err := os.WriteFile(filepath.Join(env.LibraryRoot, "manifest.toml"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(env.LibraryRoot)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.manifest.TargetRuntime != models.TargetWindows || loaded.manifest.DeploymentMethod != models.DeploymentMethodCopyFirst {
		t.Fatalf("legacy manifest defaults=%s/%s", loaded.manifest.TargetRuntime, loaded.manifest.DeploymentMethod)
	}
	invalid := strings.ReplaceAll(legacy, "isDirty = false", "isDirty = false\ntargetRuntime = \"unknown-os\"")
	if err := os.WriteFile(filepath.Join(env.LibraryRoot, "manifest.toml"), []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(env.LibraryRoot); err == nil {
		t.Fatal("unknown persisted runtime was accepted")
	}
	invalid = strings.ReplaceAll(legacy, "isDirty = false", "isDirty = false\ndeploymentMethod = \"unknown\"")
	if err := os.WriteFile(filepath.Join(env.LibraryRoot, "manifest.toml"), []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(env.LibraryRoot); err == nil {
		t.Fatal("unknown persisted deployment method was accepted")
	}
	invalid = strings.ReplaceAll(legacy, "isDirty = false", "isDirty = false\ntargetRuntime = \"\"")
	if err := os.WriteFile(filepath.Join(env.LibraryRoot, "manifest.toml"), []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(env.LibraryRoot); err == nil {
		t.Fatal("explicit empty runtime was accepted as a legacy default")
	}
}

func TestDeploymentPolicyRejectsInvalidChoicesAndAllowsCrossTargetPolicies(t *testing.T) {
	env := testenv.New(t)
	service, err := New(filepath.Join(env.Root, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot}); err != nil {
		t.Fatal(err)
	}
	id := service.active.manifest.ID
	for _, input := range []models.SetDeploymentPolicyInput{
		{LibraryID: id, TargetRuntime: "macos", DeploymentMethod: models.DeploymentMethodCopy},
		{LibraryID: "inactive", TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy},
		{LibraryID: id, TargetRuntime: models.TargetWindows, DeploymentMethod: "invalid"},
	} {
		if err := service.SetDeploymentPolicy(input); err == nil {
			t.Fatalf("accepted invalid policy %+v", input)
		}
	}
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetWindows, DeploymentMethod: models.DeploymentMethodLink,
	}); err != nil {
		t.Fatalf("Windows/link policy rejected: %v", err)
	}
	if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	}); err != nil {
		t.Fatalf("Linux/copy policy rejected: %v", err)
	}
	if service.active.manifest.TargetRuntime != models.TargetLinux || service.active.manifest.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatalf("accepted cross-target policy not persisted: %s/%s", service.active.manifest.TargetRuntime, service.active.manifest.DeploymentMethod)
	}
	service.libraryMu.RLock()
	err = service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: id, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	})
	service.libraryMu.RUnlock()
	var coded *models.Error
	if !errors.As(err, &coded) || coded.Code != models.LibraryBusy {
		t.Fatalf("busy setting change = %v, want LibraryBusy", err)
	}
}

func TestDeploymentPolicySaveFailureBeforeReplacementRetainsOldPolicy(t *testing.T) {
	env := testenv.New(t)
	service := createPolicyService(t, env)
	oldManifest, err := os.ReadFile(filepath.Join(env.LibraryRoot, "manifest.toml"))
	if err != nil {
		t.Fatal(err)
	}
	service.policySyncDir = func(string) error { return errors.New("injected directory sync failure") }
	err = service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: service.active.manifest.ID, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	})
	if err == nil {
		t.Fatal("expected pre-replacement failure")
	}
	gotManifest, readErr := os.ReadFile(filepath.Join(env.LibraryRoot, "manifest.toml"))
	if readErr != nil || string(gotManifest) != string(oldManifest) {
		t.Fatalf("manifest changed on failed pre-replacement save: %v", readErr)
	}
	if service.active.manifest.TargetRuntime != models.TargetWindows || service.active.manifest.DeploymentMethod != models.DeploymentMethodLink {
		t.Fatal("in-memory policy changed before replacement")
	}
}

func TestDeploymentPolicyPostReplacementFailureBlocksSyncUntilRecovery(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux policy fixture")
	}
	env := testenv.New(t)
	service := createPolicyService(t, env)
	calls := 0
	service.policySyncDir = func(path string) error {
		calls++
		if calls == 2 {
			return errors.New("injected post-replacement directory sync failure")
		}
		return syncLibraryDir(path)
	}
	err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
		LibraryID: service.active.manifest.ID, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodCopy,
	})
	if err == nil || !service.active.PolicyUncertain {
		t.Fatalf("post-replacement failure err=%v uncertain=%t", err, service.active.PolicyUncertain)
	}
	if service.active.manifest.TargetRuntime != models.TargetLinux {
		t.Fatal("in-memory state falsely rolled back after visible replacement")
	}
	reloaded, err := Load(env.LibraryRoot)
	if err != nil || !reloaded.PolicyUncertain || reloaded.manifest.TargetRuntime != "" || reloaded.manifest.DeploymentMethod != "" {
		t.Fatalf("restart policy=%+v err=%v", reloaded, err)
	}
	service.Inspector = process.Fake{}
	if _, err := service.SyncMods(models.SyncModsInput{TaskID: "blocked-sync", LibraryID: service.active.manifest.ID}, nil); err == nil {
		t.Fatal("Sync admitted while policy recovery is required")
	}
	restarted, err := New(filepath.Join(env.Root, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Start(); err != nil {
		t.Fatal(err)
	}
	if err := restarted.WaitForInitialLoad(); err != nil {
		t.Fatal(err)
	}
	if restarted.active == nil || !restarted.active.PolicyUncertain {
		t.Fatal("restart did not preserve the uncertain policy state")
	}
	if _, err := restarted.SyncMods(models.SyncModsInput{TaskID: "blocked-after-restart", LibraryID: restarted.active.manifest.ID}, nil); err == nil {
		t.Fatal("Sync admitted after restart with unresolved policy marker")
	}
}

func TestLibrarySyncModsUsesPersistedDeploymentPolicy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native Linux filesystem fixture")
	}
	for _, target := range []models.TargetRuntime{models.TargetWindows, models.TargetLinux} {
		for _, method := range []models.DeploymentMethod{models.DeploymentMethodCopy, models.DeploymentMethodLink} {
			t.Run(string(target)+"/"+string(method), func(t *testing.T) {
				env := testenv.New(t)
				service := createPolicyService(t, env)
				service.Inspector = process.Fake{}
				id := service.active.manifest.ID
				if err := service.SetDeploymentPolicy(models.SetDeploymentPolicyInput{LibraryID: id, TargetRuntime: target, DeploymentMethod: method}); err != nil {
					t.Fatal(err)
				}
				reopened, err := Load(env.LibraryRoot)
				if err != nil || reopened.manifest.TargetRuntime != target || reopened.manifest.DeploymentMethod != method {
					t.Fatalf("reopened policy = %+v, %v", reopened, err)
				}
				mod := models.Mod{ID: "fixture", Enabled: true, Type: models.ModTypeServer, Source: models.ModSourceLocal}
				service.active.manifest.Mods[mod.ID] = mod
				source := filepath.Join(service.active.ModsDir, mod.ID, "SPT", "user", "mods", "Sentinel", "content.txt")
				if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(source, []byte("sentinel"), 0644); err != nil {
					t.Fatal(err)
				}
				if err := service.active.Persist(); err != nil {
					t.Fatalf("persist fixture mod: %v", err)
				}
				unrelated := filepath.Join(env.GameRoot, "user-owned.txt")
				if err := os.WriteFile(unrelated, []byte("keep"), 0644); err != nil {
					t.Fatal(err)
				}
				restarted, err := New(filepath.Join(env.Root, "config.toml"))
				if err != nil {
					t.Fatal(err)
				}
				if err := restarted.Start(); err != nil {
					t.Fatal(err)
				}
				if err := restarted.WaitForInitialLoad(); err != nil {
					t.Fatal(err)
				}
				if restarted.active == nil || restarted.active.manifest.TargetRuntime != target || restarted.active.manifest.DeploymentMethod != method {
					t.Fatalf("restarted policy = %+v", restarted.active)
				}
				restarted.Inspector = process.Fake{}
				var events []models.WorkspaceEvent
				restarted.SetEventSenders(nil, func(event models.WorkspaceEvent) error { events = append(events, event); return nil })
				accepted, err := restarted.SyncMods(models.SyncModsInput{TaskID: "selected-policy-sync", LibraryID: id}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if accepted == nil || !accepted.Accepted {
					t.Fatalf("sync acceptance = %+v", accepted)
				}
				restarted.Wait()
				if len(events) != 1 || events[0].Type != models.WorkspaceEventSyncCompleted || events[0].TaskID != "selected-policy-sync" || events[0].LibraryID != id || events[0].Status != models.SyncSuccess || events[0].Cause != "" {
					t.Fatalf("sync terminal event = %+v", events)
				}
				if failures, ok := events[0].Failures.([]models.ModFailure); !ok || len(failures) != 0 {
					t.Fatalf("successful sync failures = %#v; want no mod failures", events[0].Failures)
				}
				deployed := filepath.Join(env.GameRoot, "SPT", "user", "mods", "Sentinel", "content.txt")
				contents, err := os.ReadFile(deployed)
				if err != nil || string(contents) != "sentinel" {
					t.Fatalf("deployed read = %q, %v", contents, err)
				}
				if contents, err := os.ReadFile(unrelated); err != nil || string(contents) != "keep" {
					t.Fatalf("unrelated file = %q, %v", contents, err)
				}
				state, err := deployment.LoadState(deployment.Layout{LibraryRoot: env.LibraryRoot, GameRoot: env.GameRoot})
				wantKind := linker.Copy
				if method == models.DeploymentMethodLink {
					wantKind = linker.Symlink
				}
				if err != nil || state.Method != method || state.TargetRuntime != target || len(state.Artifacts) == 0 || state.Artifacts[0].Kind != wantKind {
					t.Fatalf("deployment state = %+v, %v", state, err)
				}
			})
		}
	}
}

func createPolicyService(t *testing.T, env *testenv.Env) *Service {
	t.Helper()
	service, err := New(filepath.Join(env.Root, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	if err := service.CreateLibrary(models.CreateLibraryInput{GameRoot: env.GameRoot, LibraryRoot: &env.LibraryRoot}); err != nil {
		t.Fatal(err)
	}
	return service
}
