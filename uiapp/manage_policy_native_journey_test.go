package uiapp_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/testkit"
)

const policyJourneyRootEnv = "MODKEEPER_NATIVE_POLICY_ROOT"
const policyJourneyNonceEnv = "MODKEEPER_NATIVE_POLICY_NONCE"

type policyBackendResult struct {
	input     models.SetDeploymentPolicyInput
	workspace *models.LibraryWorkspace
	err       error
}

type recordingPolicyBackend struct {
	uiapp.Backend
	results chan policyBackendResult
}

func (b *recordingPolicyBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.SetDeploymentPolicy(input)
	b.results <- policyBackendResult{input: input, workspace: workspace, err: err}
	return workspace, err
}

func TestRootManagePolicyRespectsHostEligibility(t *testing.T) {
	root := os.Getenv(policyJourneyRootEnv)
	if root == "" {
		root = t.TempDir()
		nonce := createPolicySandboxMarker(t, root)
		runPolicySaveChild(t, root, nonce)
		verifyPolicyAfterChildExit(t, root)
		return
	}
	if !filepath.IsAbs(root) {
		t.Fatalf("policy child root must be absolute, got %q", root)
	}
	validatePolicySandbox(t, root, os.Getenv(policyJourneyNonceEnv))
	policySaveJourneyChild(t, root)
}

func createPolicySandboxMarker(t *testing.T, root string) string {
	t.Helper()
	proof := make([]byte, 16)
	if _, err := rand.Read(proof); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(proof)
	if err := os.WriteFile(filepath.Join(root, ".native-policy-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	return nonce
}

func validatePolicySandbox(t *testing.T, root, nonce string) {
	t.Helper()
	marker, err := os.ReadFile(filepath.Join(root, ".native-policy-sandbox"))
	if err != nil || nonce == "" || string(marker) != nonce {
		t.Fatalf("policy child marker has no parent-created disposable sandbox proof at %q: %v", root, err)
	}
}

func runPolicySaveChild(t *testing.T, root, nonce string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRootManagePolicyRespectsHostEligibility$", "-test.count=1")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != policyJourneyRootEnv && key != policyJourneyNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, policyJourneyRootEnv+"="+root, policyJourneyNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("bounded policy-save process exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("policy-save subprocess failed: %v\n%s", err, output)
	}
}

func policySaveJourneyChild(t *testing.T, root string) {
	fixture := testkit.NewFixtureAt(t, root)
	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStartup()
	if err := fixture.App.Library.Registry.WaitForStartupLoad(startupCtx); err != nil {
		t.Fatalf("wait for backend startup readiness: %v", err)
	}
	library := activeLibrary(t, fixture.Workspace())
	if library == nil {
		t.Fatal("policy fixture has no active library")
	}
	if library.PolicyUncertain || library.TargetRuntime == "" || !library.DeploymentMethod.Valid() {
		t.Fatalf("fixture policy state is invalid, so host eligibility cannot be distinguished: %+v", library)
	}
	eligible := library.HostRuntime == "linux"
	baseBackend := uiapp.NewDesktopBackend(fixture.App, nil)
	if eligible && (library.TargetRuntime != models.TargetLinux || library.DeploymentMethod != models.DeploymentMethodLink) {
		if _, err := baseBackend.SetDeploymentPolicy(models.SetDeploymentPolicyInput{
			LibraryID: library.ID, TargetRuntime: models.TargetLinux, DeploymentMethod: models.DeploymentMethodLink,
		}); err != nil {
			t.Fatalf("prepare real eligible policy fixture for UI save: %v", err)
		}
		library = activeLibrary(t, fixture.Workspace())
	}
	bus := uiapp.NewEventBus()
	recorder := &recordingPolicyBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), results: make(chan policyBackendResult, 1)}
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(recorder, bus), 1200, 800)
	waitForRoot(t, tester)
	completions := make(chan manageAsyncCompletion, 2)
	installedManageState.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- manageAsyncCompletion{operation: operation, err: err}
	})
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	if !eligible {
		assertIneligiblePolicyCannotBeSaved(t, tester, recorder)
		return
	}
	selectEligibleLinuxCopyPolicy(t, tester)
	if err := tester.Click("Save deployment policy"); err != nil {
		t.Fatal(err)
	}
	saved := awaitPolicyBackendResult(t, recorder.results)
	completionErr := waitManageAsyncCompletion(t, completions, "policy")
	if saved.err != nil {
		t.Fatalf("save eligible-host deployment policy: %v (wrapper completion error: %v)", saved.err, completionErr)
	}
	if completionErr != nil {
		t.Fatalf("deployment policy wrapper returned an error: %v", completionErr)
	}
	if saved.input.LibraryID != library.ID || saved.input.TargetRuntime != models.TargetLinux || saved.input.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatalf("saved policy input = %+v; want library %q target Linux method copy", saved.input, library.ID)
	}
	if saved.workspace == nil {
		t.Fatal("real policy save returned no workspace")
	}
	waitPolicyLiveState(t, tester, bus)
}

func assertIneligiblePolicyCannotBeSaved(t *testing.T, tester *ui.Tester, recorder *recordingPolicyBackend) {
	t.Helper()
	runtimeControl, runtimeFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	methodControl, methodFound := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	saveControl, saveFound := tester.AccessByRole(ui.RoleButton, "Save deployment policy")
	if !runtimeFound || !methodFound || !saveFound || !runtimeControl.Disabled || !methodControl.Disabled || !saveControl.Disabled {
		t.Fatalf("ineligible host policy controls were not explicitly disabled: runtime=%+v method=%+v save=%+v found=%v/%v/%v", runtimeControl, methodControl, saveControl, runtimeFound, methodFound, saveFound)
	}
	_ = tester.Click("Save deployment policy")
	select {
	case result := <-recorder.results:
		t.Fatalf("ineligible host dispatched a policy write: %+v", result)
	case <-time.After(200 * time.Millisecond):
	}
}

func selectEligibleLinuxCopyPolicy(t *testing.T, tester *ui.Tester) {
	t.Helper()
	focusRootControl(t, tester, "Target runtime")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	focusRootControl(t, tester, "Deployment method")
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyUp)
	tester.Key(0, ui.KeyEnter)
	runtimeSelection, runtimeFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !runtimeFound || runtimeSelection.Value != string(models.TargetLinux) {
		t.Fatalf("UI target runtime = %+v, found=%v; want Linux", runtimeSelection, runtimeFound)
	}
	selection, found := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	if !found || selection.Value != string(models.DeploymentMethodCopy) {
		t.Fatalf("UI deployment method = %+v, found=%v; want copy", selection, found)
	}
	if save, found := tester.AccessByRole(ui.RoleButton, "Save deployment policy"); !found || save.Disabled {
		t.Fatalf("changed eligible policy draft is not saveable: %+v, found=%v", save, found)
	}
}

func awaitPolicyBackendResult(t *testing.T, results <-chan policyBackendResult) policyBackendResult {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("deployment policy save did not reach real desktop backend")
		return policyBackendResult{}
	}
}

func waitPolicyLiveState(t *testing.T, tester *ui.Tester, bus *uiapp.EventBus) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		current := bus.SessionState().Workspace()
		var sessionPolicy *models.LibrarySummary
		if current != nil {
			for _, entry := range current.Libraries {
				if entry.Summary != nil && entry.Summary.TargetRuntime == models.TargetLinux {
					sessionPolicy = entry.Summary
					break
				}
			}
		}
		target, targetFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
		method, methodFound := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
		save, saveFound := tester.AccessByRole(ui.RoleButton, "Save deployment policy")
		if sessionPolicy != nil && sessionPolicy.DeploymentMethod == models.DeploymentMethodCopy &&
			targetFound && target.Value == string(models.TargetLinux) && methodFound && method.Value == string(models.DeploymentMethodCopy) && saveFound && save.Disabled {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("policy save did not reconcile in the live root UI/session: session=%+v texts=%q", bus.SessionState().Workspace(), tester.Texts())
}

func verifyPolicyAfterChildExit(t *testing.T, root string) {
	t.Helper()
	app := backend.NewAppAt(filepath.Join(root, "config", "config.toml"))
	if app.InitErr != nil {
		t.Fatalf("open policy fixture in fresh process: %v", app.InitErr)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("start reopened policy fixture: %v", err)
	}
	defer app.Library.Wait()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := app.Library.Registry.WaitForStartupLoad(ctx); err != nil {
		t.Fatalf("wait for reopened policy backend: %v", err)
	}
	workspace, err := app.GetLibraryWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	library := activeLibrary(t, workspace)
	if library == nil {
		t.Fatal("reopened policy fixture has no active library")
	}
	t.Logf("reopened fixture host runtime: %q", library.HostRuntime)
	if library.HostRuntime != "linux" {
		t.Log("eligible-host save/reopen is not exercised on this host")
		return // The subprocess verified the ineligible disabled/no-write branch.
	}
	if library.TargetRuntime != models.TargetLinux || library.DeploymentMethod != models.DeploymentMethodCopy {
		t.Fatalf("fresh-process policy = %+v; want Linux/copy", library)
	}
	bus := uiapp.NewEventBus()
	installRootScreens(new(uiapp.Theme))
	tester := ui.NewTester(uiapp.NewRootView(uiapp.NewDesktopBackend(app, bus), bus), 1200, 800)
	waitForRoot(t, tester)
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	runtimeControl, runtimeFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	methodControl, methodFound := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	if !runtimeFound || runtimeControl.Value != string(models.TargetLinux) || !methodFound || methodControl.Value != string(models.DeploymentMethodCopy) {
		t.Fatalf("fresh root UI did not show persisted Linux/copy: runtime=%+v method=%+v found=%v/%v", runtimeControl, methodControl, runtimeFound, methodFound)
	}
}

func activeLibrary(t *testing.T, workspace *models.LibraryWorkspace) *models.LibrarySummary {
	t.Helper()
	if workspace == nil || workspace.ActiveLibraryID == nil {
		return nil
	}
	for _, entry := range workspace.Libraries {
		if entry.Summary != nil && entry.Summary.ID == *workspace.ActiveLibraryID {
			return entry.Summary
		}
	}
	return nil
}
