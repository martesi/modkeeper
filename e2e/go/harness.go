package goe2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/internal/testnetwork"
)

type harness struct {
	root, configDir, dataDir, cacheDir string
	tempDir                            string
	binary, url                        string
	cmd                                *exec.Cmd
	closed                             chan error
	output                             *lockedBuffer
	client                             *http.Client
}

type event struct {
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

type eventPage struct {
	Events []event `json:"events"`
	Next   uint64  `json:"next"`
}

type apiReply struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

type lockedBuffer struct {
	sync.Mutex
	bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.String()
}

func startHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	h := &harness{
		root: root, configDir: filepath.Join(root, "config"),
		dataDir: filepath.Join(root, "data"), cacheDir: filepath.Join(root, "cache"),
		tempDir: filepath.Join(root, "tmp"),
		client:  &http.Client{Timeout: 10 * time.Second},
	}
	t.Cleanup(func() {
		h.stop()
		if t.Failed() && h.output != nil && h.output.String() != "" {
			t.Logf("real server stdout/stderr:\n%s", h.output.String())
		}
	})
	for _, dir := range []string{h.configDir, h.dataDir, h.cacheDir, h.tempDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot find e2e/go harness source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	dist := filepath.Join(repoRoot, "dist")
	if _, err := os.Stat(dist); os.IsNotExist(err) {
		// go:embed requires at least one dist file. The API journeys do not
		// exercise the renderer, so use the same minimal placeholder as Taskfile.
		if err := os.Mkdir(dist, 0o755); err != nil {
			t.Fatalf("create temporary embedded asset directory: %v", err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dist) })
		if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!doctype html><title>Modkeeper</title>"), 0o644); err != nil {
			t.Fatalf("write temporary embedded asset: %v", err)
		}
	}
	h.binary = filepath.Join(root, "bin", serverBinaryName())
	if err := os.MkdirAll(filepath.Dir(h.binary), 0o755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-tags", "server", "-o", h.binary, ".")
	build.Dir = repoRoot
	buildOut, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build real server binary: %v\n%s", err, buildOut)
	}
	if err := h.start(t); err != nil {
		t.Fatalf("start real server: %v\nserver output:\n%s", err, h.output.String())
	}
	return h
}

func serverBinaryName() string {
	if runtime.GOOS == "windows" {
		return "modkeeper-server.exe"
	}
	return "modkeeper-server"
}

func (h *harness) start(t *testing.T) error {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("reserve loopback port: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return fmt.Errorf("release loopback port: %w", err)
	}
	h.url = "http://127.0.0.1:" + strconv.Itoa(port)
	if h.output == nil {
		h.output = &lockedBuffer{}
	}
	h.cmd = exec.Command(h.binary)
	h.cmd.Env = envWith(os.Environ(), map[string]string{
		"HOME": h.root, "USERPROFILE": h.root,
		"APPDATA":         filepath.Join(h.root, "config"),
		"LOCALAPPDATA":    filepath.Join(h.root, "local"),
		"XDG_CONFIG_HOME": h.configDir,
		"XDG_DATA_HOME":   h.dataDir,
		"XDG_CACHE_HOME":  h.cacheDir,
		"TMPDIR":          h.tempDir, "TMP": h.tempDir, "TEMP": h.tempDir,
		"MODKEEPER_SERVER_HOST": "127.0.0.1",
		"MODKEEPER_SERVER_PORT": strconv.Itoa(port),
		testnetwork.PolicyEnv:   testnetwork.PolicyLoopback,
	})
	h.cmd.Stdout, h.cmd.Stderr = h.output, h.output
	if err := h.cmd.Start(); err != nil {
		return fmt.Errorf("launch %s: %w", h.binary, err)
	}
	h.closed = make(chan error, 1)
	go func() { h.closed <- h.cmd.Wait() }()
	return h.waitReady(t)
}

func (h *harness) waitReady(t *testing.T) error {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-h.closed:
			h.closed = nil
			return fmt.Errorf("server exited before health check: %w", err)
		default:
		}
		request, err := http.NewRequest(http.MethodGet, h.url+"/health", nil)
		if err == nil {
			response, requestErr := h.client.Do(request)
			if requestErr == nil {
				_ = response.Body.Close()
				if response.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s/health", h.url)
}

func (h *harness) stop() {
	if h.cmd == nil || h.cmd.Process == nil || h.closed == nil {
		return
	}
	_ = h.cmd.Process.Kill()
	<-h.closed
	h.closed = nil
	h.cmd = nil
}

func (h *harness) restart(t *testing.T) {
	t.Helper()
	h.stop()
	if err := h.start(t); err != nil {
		t.Fatalf("restart real server: %v\nserver output:\n%s", err, h.output.String())
	}
}

func (h *harness) Command(name string, input, output any) error {
	body, err := json.Marshal(struct {
		Name  string `json:"name"`
		Input any    `json:"input"`
	}{Name: name, Input: input})
	if err != nil {
		return fmt.Errorf("encode command %s: %w", name, err)
	}
	response, err := h.post("/api/command", "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("post command %s: %w", name, err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read command %s response: %w", name, err)
	}
	var reply apiReply
	if err := json.Unmarshal(responseBody, &reply); err != nil {
		return fmt.Errorf("command %s returned non-API response (HTTP %d): %s: %w", name, response.StatusCode, strings.TrimSpace(string(responseBody)), err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("command %s returned HTTP %d: %s", name, response.StatusCode, reply.Error)
	}
	if reply.Error != "" {
		return fmt.Errorf("command %s: %s", name, reply.Error)
	}
	if output != nil && len(reply.Result) != 0 && string(reply.Result) != "null" {
		if err := json.Unmarshal(reply.Result, output); err != nil {
			return fmt.Errorf("decode command %s result: %w", name, err)
		}
	}
	return nil
}

func (h *harness) EventsAfter(after uint64) ([]event, uint64, error) {
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/events?after=%d", h.url, after), nil)
	if err != nil {
		return nil, after, err
	}
	response, err := h.client.Do(request)
	if err != nil {
		return nil, after, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		return nil, after, fmt.Errorf("events returned HTTP %d: %s", response.StatusCode, body)
	}
	var page eventPage
	if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
		return nil, after, err
	}
	return page.Events, page.Next, nil
}

func (h *harness) UploadArchive(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open archive %s: %w", path, err)
	}
	defer file.Close()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	response, err := h.post("/api/archive", form.FormDataContentType(), &body)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var result struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK || result.Error != "" {
		return "", fmt.Errorf("upload archive returned HTTP %d: %s", response.StatusCode, result.Error)
	}
	return result.Path, nil
}

func (h *harness) post(path, contentType string, body io.Reader) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodPost, h.url+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Origin", h.url)
	request.Header.Set("X-Modkeeper-Request", "1")
	return h.client.Do(request)
}

func envWith(environment []string, values map[string]string) []string {
	result := make([]string, 0, len(environment)+len(values))
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := values[key]; !replaced {
			result = append(result, entry)
		}
	}
	for key, value := range values {
		result = append(result, key+"="+value)
	}
	return result
}
