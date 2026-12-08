//go:build !js || !wasm

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/internal/testnetwork"
	"github.com/martes/modkeeper/uiapp"
)

type testBackend struct {
	uiapp.Backend
}

func (b testBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return nil, fmt.Errorf("outer backend context: %w", models.Fail("WrappedContractFailure", map[string]string{"detail": "structured"}))
}

type testProxy struct {
	mu                  sync.Mutex
	mode                string
	eventRequests       int
	checkpointRequests  int
	responseEpochs      []string
	checkpointDetails   []string
	failWorkspace       bool
	queries             []string
	replacement         http.Handler
	eventCounts         []int
	afterCheckpoint     func()
	checkpointPublished bool
	uploadNames         []string
	uploadBytes         [][]byte
	installInputs       []models.InstallModArchivesInput
	commandResponses    []string
}

func (p *testProxy) serve(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.mode == "picker" && r.URL.Path == "/api/archive" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read test upload", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			contentType := r.Header.Get("Content-Type")
			request, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
			if err != nil {
				http.Error(w, "rebuild test upload", http.StatusBadRequest)
				return
			}
			request.Header = r.Header.Clone()
			request.Header.Set("Content-Type", contentType)
			request.Host = r.Host
			request.ContentLength = int64(len(body))
			media, params, _ := mime.ParseMediaType(contentType)
			if media == "multipart/form-data" {
				reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
				if part, partErr := reader.NextPart(); partErr == nil {
					data, _ := io.ReadAll(part)
					p.mu.Lock()
					p.uploadNames = append(p.uploadNames, part.FileName())
					p.uploadBytes = append(p.uploadBytes, data)
					p.mu.Unlock()
				}
			}
			response := httptest.NewRecorder()
			next.ServeHTTP(response, request)
			copyResponse(w, response)
			return
		}
		if p.mode == "picker" && r.URL.Path == "/api/command" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read test command", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			var command struct {
				Name  string                         `json:"name"`
				Input models.InstallModArchivesInput `json:"input"`
			}
			_ = json.Unmarshal(body, &command)
			request, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
			if err != nil {
				http.Error(w, "rebuild test command", http.StatusBadRequest)
				return
			}
			request.Header = r.Header.Clone()
			request.Host = r.Host
			request.ContentLength = int64(len(body))
			response := httptest.NewRecorder()
			next.ServeHTTP(response, request)
			p.mu.Lock()
			p.commandResponses = append(p.commandResponses, fmt.Sprintf("%s status=%d body=%s", command.Name, response.Code, strings.TrimSpace(response.Body.String())))
			p.mu.Unlock()
			if command.Name == "InstallModArchives" && response.Code == http.StatusOK {
				p.mu.Lock()
				p.installInputs = append(p.installInputs, command.Input)
				p.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "{") // Accepted by the server, but the receipt is lost.
				return
			}
			copyResponse(w, response)
			return
		}
		if r.URL.Path == "/api/events" {
			p.mu.Lock()
			p.eventRequests++
			count := p.eventRequests
			p.queries = append(p.queries, r.URL.Query().Get("after"))
			mode := p.mode
			nextHandler := next
			if mode == "restart" && count >= 2 && p.replacement != nil {
				nextHandler = p.replacement
			}
			p.mu.Unlock()
			if mode == "future" && count == 2 {
				r.URL.RawQuery = "after=1"
			}
			response := httptest.NewRecorder()
			nextHandler.ServeHTTP(response, r)
			var eventPage struct {
				Epoch string `json:"epoch"`
			}
			if json.Unmarshal(response.Body.Bytes(), &eventPage) == nil && eventPage.Epoch != "" {
				p.mu.Lock()
				p.responseEpochs = append(p.responseEpochs, eventPage.Epoch)
				p.mu.Unlock()
			}
			if mode == "replay" {
				var page struct {
					Events []json.RawMessage `json:"events"`
				}
				if json.Unmarshal(response.Body.Bytes(), &page) == nil {
					p.mu.Lock()
					p.eventCounts = append(p.eventCounts, len(page.Events))
					p.mu.Unlock()
				}
			}
			copyResponse(w, response)
			return
		}
		if r.URL.Path == "/api/checkpoint" && (p.mode == "restart" || p.mode == "replay") {
			p.mu.Lock()
			p.checkpointRequests++
			nextHandler := next
			if p.mode == "restart" && p.eventRequests >= 2 && p.replacement != nil {
				nextHandler = p.replacement
			}
			fail := p.mode == "restart" && p.eventRequests >= 2 && !p.failWorkspace
			if fail {
				p.failWorkspace = true
			}
			publishAfterCheckpoint := p.afterCheckpoint
			if p.checkpointPublished {
				publishAfterCheckpoint = nil
			} else if publishAfterCheckpoint != nil {
				p.checkpointPublished = true
			}
			p.mu.Unlock()
			if fail {
				http.Error(w, "test proxy transient failure", http.StatusServiceUnavailable)
				return
			}
			response := httptest.NewRecorder()
			nextHandler.ServeHTTP(response, r)
			var checkpoint struct {
				Error  string `json:"error"`
				Result struct {
					Epoch     string `json:"epoch"`
					Workspace struct {
						ServerEpoch string `json:"serverEpoch"`
						Revision    uint64 `json:"workspaceRevision"`
					} `json:"versionedWorkspace"`
				} `json:"result"`
			}
			if json.Unmarshal(response.Body.Bytes(), &checkpoint) == nil {
				p.mu.Lock()
				p.checkpointDetails = append(p.checkpointDetails, fmt.Sprintf("error=%q epoch=%q workspaceEpoch=%q revision=%d", checkpoint.Error, checkpoint.Result.Epoch, checkpoint.Result.Workspace.ServerEpoch, checkpoint.Result.Workspace.Revision))
				p.mu.Unlock()
			}
			if publishAfterCheckpoint != nil {
				publishAfterCheckpoint()
			}
			copyResponse(w, response)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func copyResponse(w http.ResponseWriter, response *httptest.ResponseRecorder) {
	for name, values := range response.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(response.Code)
	_, _ = w.Write(response.Body.Bytes())
}

func main() {
	if os.Getenv("MODKEEPER_WASM_CONTRACT_NETWORK_PROBE_ONLY") == "1" {
		if err := runHostNetworkPolicyProbe(); err != nil {
			fmt.Fprintln(os.Stderr, "WASM contract host network policy proof failed:", err)
			os.Exit(1)
		}
		fmt.Println("WASM contract host backend network policy proof passed")
		return
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "WASM contract proof failed:", err)
		os.Exit(1)
	}
	fmt.Println("WASM contract proofs passed in Chromium: loopback network policy, restart failure recovery, future_cursor, replay_expired, typed wrapped error, browser archive picker")
}

func runHostNetworkPolicyProbe() error {
	if !wasmContractHostNetworkPolicyTagged {
		return fmt.Errorf("WASM contract host requires the modkeeper_test_network build tag")
	}
	temp, err := os.MkdirTemp("", "modkeeper-wasm-host-network-policy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	return verifyBackendForgeNetworkPolicy(filepath.Join(temp, "config.toml"))
}

func run() error {
	if !wasmContractHostNetworkPolicyTagged {
		return fmt.Errorf("WASM contract host requires the modkeeper_test_network build tag")
	}
	root, err := filepath.Abs(filepath.Join("uiapp", "wasmcontract"))
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "modkeeper-wasm-contract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if err := verifyBackendForgeNetworkPolicy(filepath.Join(temp, "host-network-policy.toml")); err != nil {
		return fmt.Errorf("verify WASM contract host backend network policy: %w", err)
	}
	wasmPath := filepath.Join(temp, "contract.wasm")
	build := exec.Command("go", "build", "-tags", "modkeeper_test_network", "-trimpath", "-o", wasmPath, "./uiapp/wasmcontract")
	build.Dir = filepath.Dir(filepath.Dir(root))
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if output, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build browser contract proof: %w\n%s", err, output)
	}
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		return err
	}
	goRoot, err := goRoot()
	if err != nil {
		return err
	}
	wasmExec, err := os.ReadFile(filepath.Join(goRoot, "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	for _, mode := range []string{"picker", "restart", "future", "replay", "typed-error"} {
		if err := runCase(temp, mode, wasm, wasmExec); err != nil {
			return err
		}
	}
	return nil
}

func verifyBackendForgeNetworkPolicy(configPath string) error {
	if !testnetwork.Enabled() {
		return fmt.Errorf("test network policy is disabled; run the WASM contract host with modkeeper_test_network")
	}
	app := backend.NewAppAt(configPath)
	if app.InitErr != nil {
		return fmt.Errorf("create fixture backend: %w", app.InitErr)
	}
	if app.Forge == nil || app.Forge.Client == nil || app.Forge.Client.HTTP == nil {
		return fmt.Errorf("fixture backend has no Forge HTTP client")
	}
	app.Forge.Endpoint = nil
	app.Forge.BaseURL = forge.APIBase
	app.Forge.ActiveVersion = func() (string, error) { return "4.0.11", nil }
	probe := &hostForgeTransportProbe{}
	app.Forge.Client.HTTP.Transport = probe.transport()
	if _, err := app.Forge.Search("inert WASM host policy proof", 1, 1, 20); err == nil || !strings.Contains(err.Error(), "test network policy") {
		return fmt.Errorf("default Forge endpoint error = %v, want loopback-only rejection", err)
	}
	if err := probe.assertUnused(); err != nil {
		return err
	}

	var fixtureRequests atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mods" && r.URL.Path != "/addons" {
			http.NotFound(w, r)
			return
		}
		fixtureRequests.Add(1)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer fixture.Close()
	app.Forge.BaseURL = fixture.URL
	if _, err := app.Forge.Search("inert local fixture proof", 1, 1, 20); err != nil {
		return fmt.Errorf("loopback Forge fixture request failed: %w", err)
	}
	if got := fixtureRequests.Load(); got != 2 {
		return fmt.Errorf("loopback Forge fixture received %d requests, want mods and addons", got)
	}
	return probe.assertUnused()
}

type hostForgeTransportProbe struct {
	proxyCalls atomic.Int32
	dialCalls  atomic.Int32
}

func (p *hostForgeTransportProbe) transport() *http.Transport {
	return &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) {
			p.proxyCalls.Add(1)
			return nil, nil
		},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			p.dialCalls.Add(1)
			return nil, fmt.Errorf("inert WASM host Forge dial hook reached")
		},
	}
}

func (p *hostForgeTransportProbe) assertUnused() error {
	if calls := p.proxyCalls.Load(); calls != 0 {
		return fmt.Errorf("Forge proxy hook ran %d times, want zero", calls)
	}
	if calls := p.dialCalls.Load(); calls != 0 {
		return fmt.Errorf("Forge dial hook ran %d times, want zero", calls)
	}
	return nil
}

func goRoot() (string, error) {
	output, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func runCase(temp, mode string, wasm, wasmExec []byte) (caseErr error) {
	bus := uiapp.NewEventBus()
	if mode == "restart" {
		for range 6 {
			_ = bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted})
		}
	}
	configPath := filepath.Join(temp, mode+"-config.toml")
	var pickerGameRoot string
	if mode != "typed-error" {
		libraryRoot := "/fixture/library-root"
		if mode == "picker" {
			pickerGameRoot = filepath.Join(temp, "picker-game")
			for path, content := range map[string]string{
				filepath.Join("SPT", "SPT.Server.exe"):                       "fixture",
				filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
			} {
				fullPath := filepath.Join(pickerGameRoot, path)
				if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
					return fmt.Errorf("create picker game fixture: %w", err)
				}
				if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
					return fmt.Errorf("write picker game fixture: %w", err)
				}
			}
		}
		config := "knownLibraries = [{ id = \"fixture-active-library\", libraryRoot = " + strconv.Quote(libraryRoot) + " }]\n" +
			"[appState]\nactiveLibraryId = \"fixture-active-library\"\n" +
			"[settings]\ntheme = \"dark\"\naccentColor = \"fixture-accent\"\nlanguage = \"fixture-language\"\n" +
			"enableModsOnInstall = false\nwarnIncompatibleForgeInstall = false\nforgeEndpoint = \"https://fixture.invalid/api\"\n"
		if mode == "picker" {
			config = ""
		}
		if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
			return fmt.Errorf("write seeded workspace config: %w", err)
		}
	}
	app := backend.NewAppAt(configPath)
	base := uiapp.NewDesktopBackend(app, bus)
	if app.InitErr == nil {
		if err := app.Start(); err != nil {
			return fmt.Errorf("start fixture backend: %w", err)
		}
	}
	if mode == "picker" {
		if _, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: pickerGameRoot}); err != nil {
			return fmt.Errorf("create active picker fixture library: %w", err)
		}
	}
	var apiBackend uiapp.Backend = base
	if mode == "typed-error" {
		apiBackend = testBackend{Backend: base}
	}
	api := http.NewServeMux()
	lifecycle := uiapp.RegisterHandlers(api, apiBackend, bus)
	proxy := &testProxy{mode: mode}
	if mode == "replay" {
		proxy.afterCheckpoint = func() {
			for i := 0; i < 4100; i++ {
				_ = bus.PublishWorkspace(models.WorkspaceEvent{Type: models.WorkspaceEventSyncCompleted})
			}
		}
	}
	expectedEpoch := bus.Epoch()
	if mode != "typed-error" {
		checkpoint, err := base.GetCheckpoint()
		if err != nil {
			return fmt.Errorf("get fixture checkpoint: %w", err)
		}
		expectedEpoch = checkpoint.Epoch
	}
	var replacementLifecycle *uiapp.ServerLifecycle
	var replacementApp *backend.App
	if mode == "restart" {
		replacementBus := uiapp.NewEventBus()
		// Give the replacement epoch a shorter cursor than the old server. The
		// checkpoint covers three retained events; a fourth arrives after it.
		for range 3 {
			_ = replacementBus.PublishWorkspace(models.WorkspaceEvent{
				Type:   models.WorkspaceEventSyncCompleted,
				TaskID: "restart-recovery-event",
			})
		}
		replacementApp = backend.NewAppAt(configPath)
		if replacementApp.InitErr == nil {
			if err := replacementApp.Start(); err != nil {
				return fmt.Errorf("start replacement fixture backend: %w", err)
			}
		}
		replacementBackend := uiapp.NewDesktopBackend(replacementApp, replacementBus)
		replacementAPI := http.NewServeMux()
		replacementLifecycle = uiapp.RegisterHandlers(replacementAPI, replacementBackend, replacementBus)
		proxy.replacement = replacementAPI
		checkpoint, err := replacementBackend.GetCheckpoint()
		if err != nil {
			return fmt.Errorf("get replacement fixture checkpoint: %w", err)
		}
		expectedEpoch = checkpoint.Epoch
		if err := replacementBus.PublishWorkspace(models.WorkspaceEvent{
			Type:   models.WorkspaceEventSyncCompleted,
			TaskID: "restart-recovery-event",
		}); err != nil {
			return fmt.Errorf("publish post-checkpoint recovery event: %w", err)
		}
	}
	server := httptest.NewServer(proxy.serve(api))
	defer func() {
		if err := runCleanupStep("close HTTP server", server.Close); err != nil && caseErr == nil {
			caseErr = fmt.Errorf("cleanup %s case: %w", mode, err)
		}
		if err := runCleanupStep("stop server lifecycle", lifecycle.Stop); err != nil && caseErr == nil {
			caseErr = fmt.Errorf("cleanup %s case: %w", mode, err)
		}
		if replacementLifecycle != nil {
			if err := runCleanupStep("stop replacement server lifecycle", replacementLifecycle.Stop); err != nil && caseErr == nil {
				caseErr = fmt.Errorf("cleanup %s case: %w", mode, err)
			}
		}
		if replacementApp != nil && replacementApp.Library != nil {
			if err := waitForLibraryTasks(replacementApp); err != nil && caseErr == nil {
				caseErr = fmt.Errorf("stop replacement backend for %s case: %w", mode, err)
			}
		}
		if app.Library != nil {
			if err := waitForLibraryTasks(app); err != nil && caseErr == nil {
				caseErr = fmt.Errorf("stop backend for %s case: %w", mode, err)
			}
		}
	}()
	// Chromium's --dump-dom prints at the page's load event. Keep that event
	// pending until the contract posts its result so the dumped DOM always
	// contains the final proof instead of the initial RUNNING placeholder.
	resultPosted := make(chan string, 1)
	page := `<!doctype html>
<meta charset="utf-8">
<pre id="result">RUNNING</pre>
<script>
window.finishContract = value => {
  document.getElementById('result').textContent = value;
  fetch('/notify?result=' + encodeURIComponent(value)).then(() =>
    location.replace('/done?result=' + encodeURIComponent(value))
  );
};
window.reportJSError = message => {
  if (document.getElementById('result').textContent === 'RUNNING')
    window.finishContract(message);
};
window.onerror = (message, source, line, column, error) =>
  window.reportJSError('JS ERROR: ' + message + ' at ' + source + ':' + line + ':' + column + ' ' + (error && error.stack || ''));
window.onunhandledrejection = event =>
  window.reportJSError('JS REJECTION: ' + (event.reason && event.reason.stack || event.reason));

// Prevent a broken WASM guard from reaching the network during this proof.
window.__modkeeperBlockedExternalFetches = 0;
const nativeFetch = window.fetch.bind(window);
window.fetch = (input, options) => {
  const url = new URL(typeof input === 'string' ? input : input.url, window.location.href);
  if (url.origin !== window.location.origin) {
    window.__modkeeperBlockedExternalFetches++;
    return Promise.reject(new TypeError('test harness blocked a non-loopback browser fetch'));
  }
  return nativeFetch(input, options);
};
</script>`
	page += `<script src="/wasm_exec.js"></script><script>
(async()=>{try{const go=new Go();const response=await fetch('/contract.wasm');const bytes=await response.arrayBuffer();const instance=await WebAssembly.instantiate(bytes,go.importObject);await go.run(instance.instance)}catch(e){window.finishContract('FAIL: '+e.stack)}})();
</script><script src="/hold"></script>`
	// Route browser API calls and test assets through one origin.
	root := http.NewServeMux()
	root.Handle("/api/", proxy.serve(api))
	root.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/selected.zip":
			fixture := filepath.Join("e2e", "go", "testdata", "fixture-mod.zip")
			http.ServeFile(w, r, fixture)
		case "/notify":
			select {
			case resultPosted <- r.URL.Query().Get("result"):
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		case "/hold":
			select {
			case <-resultPosted:
			case <-time.After(12 * time.Second):
			}
			w.Header().Set("Content-Type", "text/javascript")
		case "/done":
			_, _ = fmt.Fprintf(w, `<!doctype html><pre id="result">%s</pre>`, html.EscapeString(r.URL.Query().Get("result")))
		case "/contract.wasm":
			w.Header().Set("Content-Type", "application/wasm")
			_, _ = w.Write(wasm)
		case "/wasm_exec.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(wasmExec)
		default:
			_, _ = io.WriteString(w, strings.Replace(page, "RUNNING", "RUNNING", 1))
		}
	})
	server.Config.Handler = root
	query := url.Values{"case": {mode}, "epoch": {expectedEpoch}}
	url := server.URL + "?" + query.Encode()
	chromium, err := chromiumPath()
	if err != nil {
		return err
	}
	caseCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Reject each non-loopback browser hop even if an image or a redirected
	// request bypasses the in-page Fetch check.
	browserDenyProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Connection", "close")
		http.Error(w, "test browser proxy does not forward requests", http.StatusForbidden)
	}))
	defer browserDenyProxy.Close()
	profile, err := os.MkdirTemp(temp, "browser-")
	if err != nil {
		return err
	}
	command := exec.CommandContext(caseCtx, chromium, "--headless", "--disable-dev-shm-usage", "--disable-gpu",
		"--disable-background-networking", "--disable-quic", "--user-data-dir="+profile,
		"--proxy-server="+browserDenyProxy.URL, "--proxy-bypass-list=127.0.0.0/8;[::1]",
		"--timeout=15000", "--dump-dom", url)
	command.WaitDelay = 2 * time.Second
	output, err := command.CombinedOutput()
	if err != nil {
		if caseCtx.Err() != nil {
			return fmt.Errorf("Chromium %s case timed out after 30 seconds: %w\n%s", mode, caseCtx.Err(), output)
		}
		return fmt.Errorf("Chromium %s case failed: %w\n%s", mode, err, output)
	}
	if !bytes.Contains(output, []byte(`<pre id="result">PASS:`)) {
		proxy.mu.Lock()
		eventCounts := append([]int(nil), proxy.eventCounts...)
		queries := append([]string(nil), proxy.queries...)
		requestCount, checkpointCount, failedCheckpoint := proxy.eventRequests, proxy.checkpointRequests, proxy.failWorkspace
		epochs := append([]string(nil), proxy.responseEpochs...)
		checkpoints := append([]string(nil), proxy.checkpointDetails...)
		uploadNames := append([]string(nil), proxy.uploadNames...)
		installInputs := append([]models.InstallModArchivesInput(nil), proxy.installInputs...)
		commandResponses := append([]string(nil), proxy.commandResponses...)
		proxy.mu.Unlock()
		return fmt.Errorf("Chromium %s case did not pass (event requests %d after=%v epochs=%v, checkpoints %d failed=%v details=%v, response event counts %v, uploads=%v admissions=%#v command responses=%v):\n%s", mode, requestCount, queries, epochs, checkpointCount, failedCheckpoint, checkpoints, eventCounts, uploadNames, installInputs, commandResponses, output)
	}
	if mode == "restart" {
		proxy.mu.Lock()
		queries := append([]string(nil), proxy.queries...)
		failed := proxy.failWorkspace
		proxy.mu.Unlock()
		if !failed || len(queries) < 4 || queries[0] != "6" || queries[1] != "6" || queries[2] != "0" || queries[3] != "4" {
			return fmt.Errorf("restart cursor/recovery proof incomplete: failed=%v event after queries=%v", failed, queries)
		}
	}
	if mode == "replay" {
		proxy.mu.Lock()
		queries := append([]string(nil), proxy.queries...)
		eventCounts := append([]int(nil), proxy.eventCounts...)
		proxy.mu.Unlock()
		if len(queries) == 0 || queries[0] != "0" {
			return fmt.Errorf("replay proof did not request the unfiltered event stream: queries=%v", queries)
		}
		if len(eventCounts) == 0 || eventCounts[0] != 4097 {
			return fmt.Errorf("unfiltered replay response has %v events, want 4097", eventCounts)
		}
	}
	if mode == "picker" {
		proxy.mu.Lock()
		defer proxy.mu.Unlock()
		if len(proxy.uploadNames) != 1 || proxy.uploadNames[0] != "fixture-mod.zip" {
			return fmt.Errorf("picker upload names = %v, want one selected fixture archive", proxy.uploadNames)
		}
		fixture, err := os.ReadFile(filepath.Join("e2e", "go", "testdata", "fixture-mod.zip"))
		if err != nil {
			return fmt.Errorf("read expected picker fixture: %w", err)
		}
		if len(proxy.uploadBytes) != 1 || !bytes.Equal(proxy.uploadBytes[0], fixture) {
			got := 0
			if len(proxy.uploadBytes) > 0 {
				got = len(proxy.uploadBytes[0])
			}
			return fmt.Errorf("picker uploaded %d bytes, want selected file's %d bytes", got, len(fixture))
		}
		if len(proxy.installInputs) != 1 || len(proxy.installInputs[0].ArchivePaths) != 1 || proxy.installInputs[0].ClientAttemptID == "" {
			return fmt.Errorf("picker admission inputs = %#v, want one handle and client attempt", proxy.installInputs)
		}
	}
	fmt.Printf("PASS Chromium WASM %s\n", mode)
	return nil
}

func runCleanupStep(name string, cleanup func()) error {
	done := make(chan struct{})
	go func() {
		cleanup()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("%s timed out after 5 seconds", name)
	}
}

func waitForLibraryTasks(app *backend.App) error {
	done := make(chan struct{})
	go func() {
		app.Library.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("timed out waiting for library tasks after 5 seconds")
	}
}

func chromiumPath() (string, error) {
	if path := os.Getenv("PLAYWRIGHT_CHROMIUM_EXECUTABLE"); path != "" {
		return path, nil
	}
	path, err := exec.LookPath("chromium")
	if err == nil {
		return path, nil
	}
	return "", fmt.Errorf("Chromium not found: set PLAYWRIGHT_CHROMIUM_EXECUTABLE or put chromium on PATH: %w", err)
}
