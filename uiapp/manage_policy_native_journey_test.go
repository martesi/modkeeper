package uiapp_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/config"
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

type rootInitCallTiming struct {
	Call         string        `json:"call"`
	StartedAfter time.Duration `json:"startedAfter"`
	Elapsed      time.Duration `json:"elapsed"`
	Finished     bool          `json:"finished"`
	Failed       bool          `json:"failed"`
}

type policyRootTimingRecord struct {
	Frames  int                  `json:"frames"`
	Elapsed time.Duration        `json:"elapsed"`
	Calls   []rootInitCallTiming `json:"calls"`
}

const policyRootTimingMarker = "POLICY_ROOT_INIT_TIMING "
const maxPolicyRootTimingRecordBytes = 2048
const maxPolicyRootInitDuration = 15 * time.Second
const policyRootReadinessPollInterval = time.Millisecond

type rootInitTimingBackend struct {
	uiapp.Backend
	startedAt time.Time
	mu        sync.Mutex
	calls     []rootInitCallTiming
}

func (b *rootInitTimingBackend) beginRootInitCall(name string) (int, time.Time) {
	started := time.Now()
	b.mu.Lock()
	index := len(b.calls)
	b.calls = append(b.calls, rootInitCallTiming{Call: name, StartedAfter: started.Sub(b.startedAt)})
	b.mu.Unlock()
	return index, started
}

func (b *rootInitTimingBackend) finishRootInitCall(index int, started time.Time, err error) {
	b.mu.Lock()
	b.calls[index].Elapsed = time.Since(started)
	b.calls[index].Finished = true
	b.calls[index].Failed = err != nil
	b.mu.Unlock()
}

func (b *rootInitTimingBackend) rootInitCallTimings() []rootInitCallTiming {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]rootInitCallTiming(nil), b.calls...)
}

func (b *rootInitTimingBackend) GetSettings() (config.AppSettings, error) {
	index, started := b.beginRootInitCall("GetSettings")
	settings, err := b.Backend.GetSettings()
	b.finishRootInitCall(index, started, err)
	return settings, err
}

func (b *rootInitTimingBackend) GetCheckpoint() (*models.LibraryCheckpoint, error) {
	index, started := b.beginRootInitCall("GetCheckpoint")
	checkpoint, err := b.Backend.GetCheckpoint()
	b.finishRootInitCall(index, started, err)
	return checkpoint, err
}

func (b *rootInitTimingBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	index, started := b.beginRootInitCall("GetLibraryWorkspace")
	workspace, err := b.Backend.GetLibraryWorkspace()
	b.finishRootInitCall(index, started, err)
	return workspace, err
}

func (b *rootInitTimingBackend) ApplyWindowEffect(isDark *bool) error {
	index, started := b.beginRootInitCall("ApplyWindowEffect")
	err := b.Backend.ApplyWindowEffect(isDark)
	b.finishRootInitCall(index, started, err)
	return err
}

func (b *recordingPolicyBackend) SetDeploymentPolicy(input models.SetDeploymentPolicyInput) (*models.LibraryWorkspace, error) {
	workspace, err := b.Backend.SetDeploymentPolicy(input)
	b.results <- policyBackendResult{input: input, workspace: workspace, err: err}
	return workspace, err
}

func TestRootManagePolicySavesSupportedChoice(t *testing.T) {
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
	testBinary, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, testBinary, "-test.run=^TestRootManagePolicySavesSupportedChoice$", "-test.count=1", "-test.v")
	cmd.Dir = root
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key != policyJourneyRootEnv && key != policyJourneyNonceEnv {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, policyJourneyRootEnv+"="+root, policyJourneyNonceEnv+"="+nonce)
	output, err := cmd.CombinedOutput()
	forwardPolicyRootTiming(t, output)
	if ctx.Err() != nil {
		t.Fatalf("bounded policy-save process exceeded 60 seconds: %v\n%s", ctx.Err(), output)
	}
	if err != nil {
		t.Fatalf("policy-save subprocess failed: %v\n%s", err, output)
	}
}

func forwardPolicyRootTiming(t *testing.T, output []byte) {
	t.Helper()
	timing, err := parsePolicyRootTimingOutput(output)
	if err != nil {
		t.Logf("omitted invalid policy child timing record: %v", err)
		return
	}
	if timing == "" {
		return
	}
	t.Logf("policy child root startup timing: %s", timing)
	if summaryPath := os.Getenv("GITHUB_STEP_SUMMARY"); summaryPath != "" {
		file, err := os.OpenFile(summaryPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Logf("could not write policy root timing to CI step summary: %v", err)
			return
		}
		if _, err := fmt.Fprintf(file, "\n### Native policy root startup timing\n\n`%s`\n", timing); err != nil {
			t.Logf("could not write policy root timing to CI step summary: %v", err)
		}
		if err := file.Close(); err != nil {
			t.Logf("could not close policy root timing CI step summary: %v", err)
		}
	}
}

func parsePolicyRootTimingOutput(output []byte) (string, error) {
	for _, line := range strings.Split(string(output), "\n") {
		markerAt := strings.Index(line, policyRootTimingMarker)
		if markerAt < 0 {
			continue
		}
		if markerAt < len(": ") {
			return "", fmt.Errorf("timing marker has an invalid log prefix")
		}
		prefix := strings.TrimSpace(line[:markerAt])
		const sourcePrefix = "manage_policy_native_journey_test.go:"
		if !strings.HasPrefix(prefix, sourcePrefix) {
			return "", fmt.Errorf("timing marker came from an unexpected log line")
		}
		lineAndSeparator := strings.TrimPrefix(prefix, sourcePrefix)
		lineNumber, suffix, ok := strings.Cut(lineAndSeparator, ":")
		if !ok || lineNumber == "" || suffix != "" {
			return "", fmt.Errorf("timing marker has an invalid source line")
		}
		for _, digit := range lineNumber {
			if digit < '0' || digit > '9' {
				return "", fmt.Errorf("timing marker has an invalid source line")
			}
		}
		if _, err := strconv.Atoi(lineNumber); err != nil {
			return "", fmt.Errorf("timing marker has an invalid source line")
		}
		if strings.TrimSpace(line[markerAt-len(": "):markerAt]) != ":" {
			return "", fmt.Errorf("timing marker has an invalid log prefix")
		}
		payload := strings.TrimSpace(line[markerAt+len(policyRootTimingMarker):])
		if len(payload) == 0 || len(payload) > maxPolicyRootTimingRecordBytes {
			return "", fmt.Errorf("timing record length is outside the allowed bound")
		}
		var record policyRootTimingRecord
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			return "", fmt.Errorf("timing record is not valid JSON")
		}
		canonical, err := json.Marshal(record)
		if err != nil || !bytes.Equal(canonical, []byte(payload)) {
			return "", fmt.Errorf("timing record is not in the expected canonical format")
		}
		if err := validatePolicyRootTimingRecord(record); err != nil {
			return "", err
		}
		return string(canonical), nil
	}
	return "", nil
}

func TestParsePolicyRootTimingOutput(t *testing.T) {
	validRecord := policyRootTimingRecord{
		Frames: 4, Elapsed: 12 * time.Millisecond,
		Calls: []rootInitCallTiming{
			{Call: "GetSettings", StartedAfter: time.Millisecond, Elapsed: time.Millisecond, Finished: true},
			{Call: "GetCheckpoint", StartedAfter: 2 * time.Millisecond, Elapsed: time.Millisecond, Finished: true},
			{Call: "GetLibraryWorkspace", StartedAfter: 3 * time.Millisecond, Elapsed: time.Millisecond, Finished: true},
			{Call: "ApplyWindowEffect", StartedAfter: 4 * time.Millisecond, Elapsed: time.Millisecond, Finished: true},
		},
	}
	payload, err := json.Marshal(validRecord)
	if err != nil {
		t.Fatal(err)
	}
	validLine := policyRootTimingLine(t, validRecord)
	invalidCallCount := validRecord
	invalidCallCount.Calls = validRecord.Calls[:3]
	invalidCallOrder := validRecord
	invalidCallOrder.Calls = append([]rootInitCallTiming(nil), validRecord.Calls...)
	invalidCallOrder.Calls[0], invalidCallOrder.Calls[1] = invalidCallOrder.Calls[1], invalidCallOrder.Calls[0]
	invalidElapsed := validRecord
	invalidElapsed.Elapsed = maxPolicyRootInitDuration + time.Nanosecond
	largeFrameCount := validRecord
	largeFrameCount.Frames = 1001
	negativeFrameCount := validRecord
	negativeFrameCount.Frames = -1
	invalidCallElapsed := validRecord
	invalidCallElapsed.Calls = append([]rootInitCallTiming(nil), validRecord.Calls...)
	invalidCallElapsed.Calls[2].Elapsed = maxPolicyRootInitDuration + time.Nanosecond
	failedRequiredCall := validRecord
	failedRequiredCall.Calls = append([]rootInitCallTiming(nil), validRecord.Calls...)
	failedRequiredCall.Calls[0].Failed = true

	tests := []struct {
		name    string
		output  []byte
		wantErr bool
		want    bool
	}{
		{name: "valid timing record", output: []byte(validLine), want: true},
		{name: "valid timing record after 1,000 frames", output: []byte(policyRootTimingLine(t, largeFrameCount)), want: true},
		{name: "negative frame count", output: []byte(policyRootTimingLine(t, negativeFrameCount)), wantErr: true},
		{name: "invalid call count", output: []byte(policyRootTimingLine(t, invalidCallCount)), wantErr: true},
		{name: "invalid call order", output: []byte(policyRootTimingLine(t, invalidCallOrder)), wantErr: true},
		{name: "elapsed duration exceeds startup bound", output: []byte(policyRootTimingLine(t, invalidElapsed)), wantErr: true},
		{name: "backend call duration exceeds startup bound", output: []byte(policyRootTimingLine(t, invalidCallElapsed)), wantErr: true},
		{name: "failed required startup call", output: []byte(policyRootTimingLine(t, failedRequiredCall)), wantErr: true},
		{name: "malformed JSON", output: []byte("manage_policy_native_journey_test.go:232: " + policyRootTimingMarker + "{bad}"), wantErr: true},
		{name: "oversized record", output: []byte("manage_policy_native_journey_test.go:232: " + policyRootTimingMarker + strings.Repeat("x", maxPolicyRootTimingRecordBytes+1)), wantErr: true},
		{name: "unrelated marker-containing input", output: []byte("untrusted output " + policyRootTimingMarker + string(payload)), wantErr: true},
		{name: "marker without log prefix", output: []byte(policyRootTimingMarker + string(payload)), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parsePolicyRootTimingOutput(test.output)
			if (err != nil) != test.wantErr {
				t.Fatalf("parse error = %v, wantErr %t", err, test.wantErr)
			}
			if (got != "") != test.want {
				t.Fatalf("parsed timing present = %t, want %t", got != "", test.want)
			}
		})
	}
}

func policyRootTimingLine(t *testing.T, record policyRootTimingRecord) string {
	t.Helper()
	payload, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return "    manage_policy_native_journey_test.go:232: " + policyRootTimingMarker + string(payload)
}

func validatePolicyRootTimingRecord(record policyRootTimingRecord) error {
	if record.Frames < 0 || record.Elapsed < 0 || record.Elapsed > maxPolicyRootInitDuration {
		return fmt.Errorf("timing record is outside the root startup bounds")
	}
	wantCalls := []string{"GetSettings", "GetCheckpoint", "GetLibraryWorkspace", "ApplyWindowEffect"}
	if len(record.Calls) != len(wantCalls) {
		return fmt.Errorf("timing record has an unexpected backend call count")
	}
	for index, call := range record.Calls {
		if call.Call != wantCalls[index] || !call.Finished || call.StartedAfter < 0 || call.StartedAfter > maxPolicyRootInitDuration || call.Elapsed < 0 || call.Elapsed > maxPolicyRootInitDuration {
			return fmt.Errorf("timing record has an invalid backend call entry")
		}
		if index < 2 && call.Failed {
			return fmt.Errorf("timing record shows a failed required initialization call")
		}
	}
	return nil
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
	if library.TargetRuntime != models.TargetWindows || library.DeploymentMethod != models.DeploymentMethodCopyFirst {
		t.Fatalf("policy regression must start from Windows/copy-first, got %s/%s", library.TargetRuntime, library.DeploymentMethod)
	}
	bus := uiapp.NewEventBus()
	recorder := &recordingPolicyBackend{Backend: uiapp.NewDesktopBackend(fixture.App, bus), results: make(chan policyBackendResult, 1)}
	installRootScreens(new(uiapp.Theme))
	rootStarted := time.Now()
	timedBackend := &rootInitTimingBackend{Backend: recorder, startedAt: rootStarted}
	tester := ui.NewTester(uiapp.NewRootView(timedBackend, bus), 1200, 800)
	waitForPolicyRoot(t, tester, rootStarted, timedBackend)
	completions := make(chan manageAsyncCompletion, 2)
	installedManageState.SetAsyncCompletionHookForTesting(func(operation string, err error) {
		completions <- manageAsyncCompletion{operation: operation, err: err}
	})
	if err := tester.Click("Manage Library"); err != nil {
		t.Fatal(err)
	}
	selectLinuxCopyPolicy(t, tester)
	if err := tester.Click("Save deployment policy"); err != nil {
		t.Fatal(err)
	}
	saved := awaitPolicyBackendResult(t, recorder.results)
	completionErr := waitManageAsyncCompletion(t, completions, "policy")
	if saved.err != nil {
		t.Fatalf("save cross-target deployment policy: %v (wrapper completion error: %v)", saved.err, completionErr)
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

// waitForPolicyRoot bounds readiness by elapsed time, not frame count. Startup
// includes asynchronous backend work, so each poll must yield time for it to run.
// Diagnostics contain only elapsed times and completion flags.
func waitForPolicyRoot(t *testing.T, tester *ui.Tester, started time.Time, backend *rootInitTimingBackend) {
	t.Helper()
	record, err := waitForPolicyRootWithBounds(tester, started, backend, maxPolicyRootInitDuration, policyRootReadinessPollInterval)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Logf("could not encode policy root timing diagnostics: %v", err)
		return
	}
	t.Logf("%s%s", policyRootTimingMarker, encoded)
}

func waitForPolicyRootWithBounds(tester *ui.Tester, started time.Time, backend *rootInitTimingBackend, timeout, pollInterval time.Duration) (policyRootTimingRecord, error) {
	deadline := started.Add(timeout)
	frames := 0
	for {
		if tester.HasText("Library") {
			observedAt := time.Now()
			if observedAt.After(deadline) {
				break
			}
			record := policyRootTimingRecord{Frames: frames, Elapsed: observedAt.Sub(started), Calls: backend.rootInitCallTimings()}
			return record, nil
		}
		if !time.Now().Before(deadline) {
			break
		}
		tester.Frame()
		frames++
		runtime.Gosched()
		if pollInterval > 0 {
			time.Sleep(pollInterval)
		}
	}
	return policyRootTimingRecord{}, fmt.Errorf("policy root did not finish initialization before %s deadline (elapsed %s, frames %d): texts=%q; startup calls=%+v", timeout, time.Since(started), frames, tester.Texts(), backend.rootInitCallTimings())
}

func TestWaitForPolicyRootAllowsMoreThan1000Frames(t *testing.T) {
	framesRendered := 0
	tester := ui.NewTester(func(c *ui.Context) {
		framesRendered++
		if framesRendered > 2000 {
			ui.Text(c, "Library")
		}
	}, 800, 600)
	started := time.Now()
	record, err := waitForPolicyRootWithBounds(tester, started, &rootInitTimingBackend{startedAt: started}, time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	if record.Frames <= 1000 {
		t.Fatalf("readiness completed after %d frames; want more than 1,000", record.Frames)
	}
	if record.Elapsed < 0 || record.Elapsed > time.Second {
		t.Fatalf("recorded elapsed time %s is outside the readiness deadline", record.Elapsed)
	}
}

func TestWaitForPolicyRootTimeoutReportsDiagnostics(t *testing.T) {
	tester := ui.NewTester(func(c *ui.Context) {}, 800, 600)
	started := time.Now()
	_, err := waitForPolicyRootWithBounds(tester, started, &rootInitTimingBackend{startedAt: started}, 2*time.Millisecond, 0)
	if err == nil {
		t.Fatal("wait unexpectedly succeeded without Library readiness")
	}
	for _, diagnostic := range []string{"2ms deadline", "frames", "texts=", "startup calls="} {
		if !strings.Contains(err.Error(), diagnostic) {
			t.Errorf("timeout error %q does not include %q", err, diagnostic)
		}
	}
}

func selectLinuxCopyPolicy(t *testing.T, tester *ui.Tester) {
	t.Helper()
	runtimeSelection, runtimeFound := tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !runtimeFound || runtimeSelection.Value != string(models.TargetWindows) {
		t.Fatalf("target runtime control = %+v, found=%v; want initial Windows", runtimeSelection, runtimeFound)
	}
	focusRootControl(t, tester, "Target runtime")
	tester.Key(0, ui.KeyDown) // open on the current Windows choice
	assertPolicySelectOption(t, tester, "Target runtime", "windows", true)
	tester.Key(0, ui.KeyDown)
	assertPolicySelectOption(t, tester, "Target runtime", "linux", true)
	tester.Key(0, ui.KeyEnter)
	runtimeSelection, runtimeFound = tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !runtimeFound || runtimeSelection.Value != string(models.TargetLinux) || runtimeSelection.Expanded {
		t.Fatalf("target runtime after keyboard selection = %+v, found=%v; want closed Linux choice", runtimeSelection, runtimeFound)
	}
	focusRootControl(t, tester, "Deployment method")
	tester.Key(0, ui.KeyDown)
	assertPolicySelectOption(t, tester, "Deployment method", "copy-first", true)
	tester.Key(0, ui.KeyHome)
	assertPolicySelectOption(t, tester, "Deployment method", "copy", true)
	tester.Key(0, ui.KeyEnter)
	runtimeSelection, runtimeFound = tester.AccessByRole(ui.RolePopUpButton, "Target runtime")
	if !runtimeFound || runtimeSelection.Value != string(models.TargetLinux) {
		t.Fatalf("UI target runtime = %+v, found=%v; want Linux", runtimeSelection, runtimeFound)
	}
	selection, found := tester.AccessByRole(ui.RolePopUpButton, "Deployment method")
	if !found || selection.Value != string(models.DeploymentMethodCopy) || selection.Expanded {
		t.Fatalf("UI deployment method = %+v, found=%v; want copy", selection, found)
	}
	if save, found := tester.AccessByRole(ui.RoleButton, "Save deployment policy"); !found || save.Disabled {
		t.Fatalf("changed eligible policy draft is not saveable: %+v, found=%v", save, found)
	}
}

func assertPolicySelectOption(t *testing.T, tester *ui.Tester, control, option string, expanded bool) {
	t.Helper()
	trigger, found := tester.AccessByRole(ui.RolePopUpButton, control)
	if !found || trigger.Expanded != expanded {
		t.Fatalf("%q expanded=%t, found=%v; want %t; access=%+v", control, trigger.Expanded, found, expanded, tester.AccessAll())
	}
	if !expanded {
		return
	}
	choice, found := tester.AccessByRole(ui.RoleOption, option)
	if !found || !choice.Focused {
		t.Fatalf("%q highlight=%+v, found=%v; want focused option %q; access=%+v", control, choice, found, option, tester.AccessAll())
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
