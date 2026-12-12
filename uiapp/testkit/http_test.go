//go:build !js

package testkit

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

func TestMain(m *testing.M) {
	if os.Getenv("MODKEEPER_TESTKIT_HELPER") == "1" {
		if os.Getenv("MODKEEPER_TESTKIT_EARLY_EXIT") == "1" {
			println("intentional early exit")
			os.Exit(23)
		}
		root, err := os.Getwd()
		if err != nil {
			println(err.Error())
			os.Exit(24)
		}
		gameRoot := filepath.Join(root, "game")
		files := map[string]string{
			filepath.Join("SPT", "SPT.Server.exe"):                       "test server",
			filepath.Join("SPT", "user", "sptRegistry", "registry.json"): `{"SPT_Version":"SPT 4.0.11 - 278e72"}`,
			"EscapeFromTarkov.exe":                                       "test game",
		}
		for _, dir := range []string{"BepInEx/config", "BepInEx/plugins", "SPT/user/mods"} {
			if err := os.MkdirAll(filepath.Join(gameRoot, dir), 0700); err != nil {
				println(err.Error())
				os.Exit(24)
			}
		}
		for name, content := range files {
			path := filepath.Join(gameRoot, name)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				println(err.Error())
				os.Exit(24)
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				println(err.Error())
				os.Exit(24)
			}
		}
		configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "config.toml")
		app := backend.NewAppAt(configPath)
		if app.InitErr != nil {
			println(app.InitErr.Error())
			os.Exit(24)
		}
		bus := uiapp.NewEventBus()
		uiBackend := uiapp.NewDesktopBackend(app, bus)
		if err := app.Start(); err != nil {
			println(err.Error())
			os.Exit(24)
		}
		libraryRoot := filepath.Join(root, "library")
		if _, err := app.CreateLibrary(models.CreateLibraryInput{GameRoot: gameRoot, LibraryRoot: &libraryRoot}); err != nil {
			println(err.Error())
			os.Exit(24)
		}
		mux := http.NewServeMux()
		uiapp.RegisterHandlers(mux, uiBackend, bus)
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
			if os.Getenv("MODKEEPER_TESTKIT_STALL") == "1" {
				time.Sleep(time.Second)
			}
			_, _ = w.Write([]byte("ready"))
		})
		println("testkit helper ready")
		_ = http.ListenAndServe(net.JoinHostPort(os.Getenv("MODKEEPER_SERVER_HOST"), os.Getenv("MODKEEPER_SERVER_PORT")), mux)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestHTTPFixtureServesRealWorkspace(t *testing.T) {
	f := NewFixture(t)
	server := NewHTTPFixture(t, func(mux *http.ServeMux) {
		mux.HandleFunc("/workspace", func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(f.Workspace())
		})
	})
	response, err := http.Get(server.URL + "/workspace")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var workspace struct {
		ActiveLibraryID *string `json:"activeLibraryId"`
	}
	if err := json.NewDecoder(response.Body).Decode(&workspace); err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("HTTP handler did not serve real active workspace")
	}
}

func TestStartBinaryReadinessLogsAndStop(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	process := StartBinary(t, binary, "MODKEEPER_TESTKIT_HELPER=1")
	if process.URL == "" {
		t.Fatal("helper URL is empty")
	}
	if !within(process.TempRoot, process.ConfigHome) {
		t.Fatalf("binary config home %q is outside temp root %q", process.ConfigHome, process.TempRoot)
	}
	if process.WorkDir != process.TempRoot {
		t.Fatalf("child workdir %q is not temp root %q", process.WorkDir, process.TempRoot)
	}
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP", "APPDATA", "LOCALAPPDATA"} {
		if value := process.Environment[key]; !within(process.TempRoot, value) {
			t.Errorf("child %s=%q is outside temp root %q", key, value, process.TempRoot)
		}
	}
	if got := process.Environment["MODKEEPER_TEST_NETWORK_POLICY"]; got != "loopback" {
		t.Fatalf("child test network policy = %q, want loopback", got)
	}
	if got := os.Getenv("XDG_CONFIG_HOME"); got == process.ConfigHome {
		t.Fatal("helper changed parent process environment")
	}
	if err := process.Stop(); err != nil {
		t.Fatalf("stop helper binary: %v", err)
	}
	if err := process.Stop(); err != nil {
		t.Fatalf("second stop should be idempotent: %v", err)
	}
	if got := process.Logs.String(); got == "" {
		t.Fatal("expected captured helper logs")
	}
	if _, err := os.Stat(filepath.Join(process.TempRoot, "tmp")); err != nil {
		t.Fatalf("isolated temp dir missing: %v", err)
	}
}

func TestStartBinaryRunsRealBackendHTTPArchiveFlowInsideTempRoot(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	process := StartBinary(t, binary, "MODKEEPER_TESTKIT_HELPER=1")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: time.Second}
	postJSON := func(path string, body []byte) *http.Response {
		t.Helper()
		request, err := http.NewRequest(http.MethodPost, process.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", process.URL)
		request.Header.Set("X-Modkeeper-Request", "1")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	response := postJSON("/api/command", []byte(`{"name":"GetLibraryWorkspace","input":{}}`))
	var workspaceResponse struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&workspaceResponse); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if workspaceResponse.Error != "" {
		t.Fatal(workspaceResponse.Error)
	}
	var workspace models.LibraryWorkspace
	if err := json.Unmarshal(workspaceResponse.Result, &workspace); err != nil {
		t.Fatal(err)
	}
	if workspace.ActiveLibraryID == nil {
		t.Fatal("child server has no active library")
	}
	eventsResponse, err := client.Get(process.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	var eventCursor struct {
		Next uint64 `json:"next"`
	}
	if err := json.NewDecoder(eventsResponse.Body).Decode(&eventCursor); err != nil {
		t.Fatal(err)
	}
	_ = eventsResponse.Body.Close()

	var archiveBytes bytes.Buffer
	zipWriter := zip.NewWriter(&archiveBytes)
	entry, err := zipWriter.Create("SPT/user/mods/process-mod/plugin.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("process archive")); err != nil {
		t.Fatal(err)
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	var multipartBody bytes.Buffer
	form := multipart.NewWriter(&multipartBody)
	file, err := form.CreateFormFile("file", "process.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(archiveBytes.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	upload, err := http.NewRequest(http.MethodPost, process.URL+"/api/archive", &multipartBody)
	if err != nil {
		t.Fatal(err)
	}
	upload.Header.Set("Content-Type", form.FormDataContentType())
	upload.Header.Set("Origin", process.URL)
	upload.Header.Set("X-Modkeeper-Request", "1")
	uploadResponse, err := client.Do(upload)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(uploadResponse.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	_ = uploadResponse.Body.Close()
	if uploaded.Path == "" {
		t.Fatal("child server returned no archive handle")
	}
	input, err := json.Marshal(models.InstallModArchivesInput{TaskID: "process-install", LibraryID: *workspace.ActiveLibraryID, ArchivePaths: []string{uploaded.Path}})
	if err != nil {
		t.Fatal(err)
	}
	commandBody, err := json.Marshal(struct {
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}{"InstallModArchives", input})
	if err != nil {
		t.Fatal(err)
	}
	installResponse := postJSON("/api/command", commandBody)
	var installResult struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(installResponse.Body).Decode(&installResult); err != nil {
		t.Fatal(err)
	}
	_ = installResponse.Body.Close()
	if installResult.Error != "" {
		t.Fatal(installResult.Error)
	}

	deadline := time.Now().Add(3 * time.Second)
	completed := false
	for time.Now().Before(deadline) {
		eventsURL := process.URL + "/api/events?after=" + strconv.FormatUint(eventCursor.Next, 10)
		response, err := client.Get(eventsURL)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Events []struct {
				Kind string `json:"kind"`
				Data struct {
					Type      string `json:"type"`
					TaskID    string `json:"taskId"`
					LibraryID string `json:"libraryId"`
				} `json:"data"`
			} `json:"events"`
			Next uint64 `json:"next"`
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		eventCursor.Next = page.Next
		for _, event := range page.Events {
			if event.Kind == "workspace" && event.Data.Type == models.WorkspaceEventModInstallCompleted && event.Data.TaskID == "process-install" && event.Data.LibraryID == *workspace.ActiveLibraryID {
				completed = true
			}
		}
		if completed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !completed {
		t.Fatal("real server emitted no matching archive install completion before deadline")
	}
	response = postJSON("/api/command", []byte(`{"name":"GetLibraryWorkspace","input":{}}`))
	var current struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&current); err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if current.Error != "" {
		t.Fatal(current.Error)
	}
	var got models.LibraryWorkspace
	if err := json.Unmarshal(current.Result, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.ModsByLibraryID[*workspace.ActiveLibraryID]) == 0 {
		t.Fatal("event completed but real workspace has no installed mod")
	}
	// The helper process uses the isolated config, home, working directory and
	// OS temp roots exposed by StartBinary.
	for _, childPath := range []string{process.ConfigHome, filepath.Join(process.TempRoot, "home"), filepath.Join(process.TempRoot, "config"), filepath.Join(process.TempRoot, "data"), filepath.Join(process.TempRoot, "cache"), filepath.Join(process.TempRoot, "tmp"), filepath.Join(process.TempRoot, "game"), filepath.Join(process.TempRoot, "library")} {
		if !within(process.TempRoot, childPath) {
			t.Fatalf("child path escaped temp root: %s", childPath)
		}
	}
	tempEntries, err := os.ReadDir(filepath.Join(process.TempRoot, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tempEntries) == 0 {
		t.Fatal("real child archive upload did not create temp data under isolated TMPDIR")
	}
	if process.Logs.String() == "" {
		t.Fatalf("child server emitted no logs: %s", process.URL)
	}
}

func TestStartBinaryReapsEarlyExitAndBoundsStalledResponse(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	listener, host, port, err := reserveLoopback()
	if err != nil {
		t.Fatal(err)
	}
	process, err := startBinaryWithTimeout(t, binary, listener, host, port, time.Second, "MODKEEPER_TESTKIT_HELPER=1", "MODKEEPER_TESTKIT_EARLY_EXIT=1")
	if err == nil || process != nil || !bytes.Contains([]byte(err.Error()), []byte("intentional early exit")) {
		t.Fatalf("early exit result = process %v, error %v", process, err)
	}

	listener, host, port, err = reserveLoopback()
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	process, err = startBinaryWithTimeout(t, binary, listener, host, port, 150*time.Millisecond, "MODKEEPER_TESTKIT_HELPER=1", "MODKEEPER_TESTKIT_STALL=1")
	if err == nil || process != nil {
		t.Fatalf("stalled response unexpectedly became ready: %v", process)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("stalled readiness took %s", elapsed)
	}
}

func TestStartBinaryRejectsIsolationOverrides(t *testing.T) {
	for _, entry := range []string{"HOME=/outside", "USERPROFILE=/outside", "XDG_CONFIG_HOME=/outside", "XDG_DATA_HOME=/outside", "XDG_CACHE_HOME=/outside", "TMPDIR=/outside", "TMP=/outside", "TEMP=/outside", "APPDATA=/outside", "LOCALAPPDATA=/outside", "MODKEEPER_SERVER_HOST=elsewhere", "MODKEEPER_SERVER_PORT=1", "MODKEEPER_TEST_NETWORK_POLICY=allow-external"} {
		if err := validateExtraEnv([]string{entry}); err == nil {
			t.Errorf("accepted protected override %q", entry)
		}
	}
}

func TestIsolatedEnvironmentForcesLoopbackPolicy(t *testing.T) {
	environment := isolatedEnvironment(
		[]string{"MODKEEPER_TEST_NETWORK_POLICY=allow-external"},
		map[string]string{}, "127.0.0.1", 8080, nil,
	)
	for _, entry := range environment {
		if strings.HasPrefix(entry, "MODKEEPER_TEST_NETWORK_POLICY=") {
			if entry != "MODKEEPER_TEST_NETWORK_POLICY=loopback" {
				t.Fatalf("isolated child policy = %q, want loopback", entry)
			}
			return
		}
	}
	t.Fatal("isolated child environment omitted the loopback network policy")
}

func TestStartBinaryDetectsPortContention(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	reserved, _, _, err := reserveLoopback()
	if err != nil {
		t.Fatal(err)
	}
	occupied, host, port, err := reserveLoopback()
	if err != nil {
		_ = reserved.Close()
		t.Fatal(err)
	}
	defer occupied.Close()
	process, err := startBinaryWithTimeout(t, binary, reserved, host, port, time.Second, "MODKEEPER_TESTKIT_HELPER=1")
	if err == nil || process != nil {
		t.Fatalf("server became ready on a contended port: %v", process)
	}
	if !bytes.Contains([]byte(err.Error()), []byte("exited")) {
		t.Fatalf("contention error lacks child exit detail: %v", err)
	}
}
