//go:build !js

package testkit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

const (
	readinessTimeout = 10 * time.Second
	requestTimeout   = 300 * time.Millisecond
	maxReadyBody     = 8 << 10
)

func NewHTTPFixture(t testing.TB, register func(*http.ServeMux)) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	register(mux)
	server := httptest.NewServer(mux)
	logs := &logBuffer{}
	server.Config.ErrorLog = log.New(logs, "http fixture: ", 0)
	t.Cleanup(func() {
		server.Close()
		if t.Failed() {
			t.Logf("HTTP fixture %s logs:\n%s", server.URL, logs.String())
		}
	})
	return server
}

type logBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}
func (b *logBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.buffer.String() }

type BinaryProcess struct {
	URL         string
	Logs        *logBuffer
	ConfigHome  string
	TempRoot    string
	WorkDir     string
	Environment map[string]string
	cmd         *exec.Cmd
	done        chan struct{}
	mu          sync.Mutex
	waitErr     error
	stopAsked   bool
}

// Stop terminates the child and reaps it once. Only an exit caused by this
// requested termination is treated as successful shutdown.
func (p *BinaryProcess) Stop() error {
	p.mu.Lock()
	if p.done == nil {
		p.mu.Unlock()
		return nil
	}
	done := p.done
	select {
	case <-done:
		err, requested := p.waitErr, p.stopAsked
		p.mu.Unlock()
		var exitErr *exec.ExitError
		if requested && errors.As(err, &exitErr) {
			return nil
		}
		return err
	default:
	}
	p.stopAsked = true
	process := p.cmd.Process
	p.mu.Unlock()
	if process != nil {
		if err := process.Kill(); err != nil {
			if errors.Is(err, os.ErrProcessDone) {
				<-done
				p.mu.Lock()
				waitErr := p.waitErr
				p.mu.Unlock()
				return waitErr
			}
			return err
		}
	}
	p.mu.Lock()
	p.stopAsked = true
	p.mu.Unlock()
	<-done
	p.mu.Lock()
	err := p.waitErr
	requested := p.stopAsked
	p.mu.Unlock()
	var exitErr *exec.ExitError
	if requested && errors.As(err, &exitErr) {
		return nil
	}
	return err
}

func StartBinary(t testing.TB, binary string, extraEnv ...string) *BinaryProcess {
	t.Helper()
	listener, host, port, err := reserveLoopback()
	if err != nil {
		t.Fatal(err)
	}
	process, startErr := startBinaryWithTimeout(t, binary, listener, host, port, readinessTimeout, extraEnv...)
	if startErr != nil {
		t.Fatal(startErr)
	}
	return process
}

func reserveLoopback() (net.Listener, string, int, error) {
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return nil, "", 0, err
	}
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || addr.IP == nil || !addr.IP.IsLoopback() {
		_ = listener.Close()
		return nil, "", 0, fmt.Errorf("listener address %q is not a loopback IP", listener.Addr())
	}
	return listener, addr.IP.String(), addr.Port, nil
}

func startBinary(t testing.TB, binary string, listener net.Listener, host string, port int, extraEnv ...string) (*BinaryProcess, error) {
	return startBinaryWithTimeout(t, binary, listener, host, port, readinessTimeout, extraEnv...)
}

func startBinaryWithTimeout(t testing.TB, binary string, listener net.Listener, host string, port int, readyTimeout time.Duration, extraEnv ...string) (*BinaryProcess, error) {
	t.Helper()
	if err := validateExtraEnv(extraEnv); err != nil {
		_ = listener.Close()
		return nil, err
	}
	root := t.TempDir()
	paths := map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"XDG_CONFIG_HOME": filepath.Join(root, "config"),
		"XDG_DATA_HOME":   filepath.Join(root, "data"),
		"XDG_CACHE_HOME":  filepath.Join(root, "cache"),
		"TMPDIR":          filepath.Join(root, "tmp"),
		"TMP":             filepath.Join(root, "tmp"),
		"TEMP":            filepath.Join(root, "tmp"),
		"USERPROFILE":     filepath.Join(root, "home"),
		"APPDATA":         filepath.Join(root, "appdata"),
		"LOCALAPPDATA":    filepath.Join(root, "localappdata"),
	}
	for _, path := range paths {
		if err := os.MkdirAll(path, 0700); err != nil {
			_ = listener.Close()
			return nil, err
		}
	}
	configHome := paths["XDG_CONFIG_HOME"]
	if runtime.GOOS == "windows" {
		configHome = paths["APPDATA"]
	}
	logs := &logBuffer{}
	cmd := exec.Command(binary)
	cmd.Dir = root
	cmd.Env = isolatedEnvironment(os.Environ(), paths, host, port, extraEnv)
	cmd.Stdout, cmd.Stderr = logs, logs
	// Release the reservation immediately before Start. The bind race cannot be
	// removed on platforms where the server cannot inherit this listener.
	if err := listener.Close(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %q: %w", binary, err)
	}
	parsedURL := &url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port))}
	childEnv := make(map[string]string, len(paths)+3)
	for key, value := range paths {
		childEnv[key] = value
	}
	childEnv["MODKEEPER_SERVER_HOST"] = host
	childEnv["MODKEEPER_SERVER_PORT"] = strconv.Itoa(port)
	childEnv[testnetwork.PolicyEnv] = testnetwork.PolicyLoopback
	process := &BinaryProcess{URL: parsedURL.String(), Logs: logs, ConfigHome: configHome, TempRoot: root, WorkDir: root, Environment: childEnv, cmd: cmd, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		process.mu.Lock()
		process.waitErr = err
		close(process.done)
		process.mu.Unlock()
	}()
	t.Cleanup(func() {
		_ = process.Stop()
		if t.Failed() {
			t.Logf("binary %s logs:\n%s", process.URL, logs.String())
		}
	})
	client := &http.Client{Timeout: requestTimeout}
	deadline := time.Now().Add(readyTimeout)
	for time.Now().Before(deadline) {
		select {
		case <-process.done:
			return nil, fmt.Errorf("binary exited before readiness: %v\n%s", process.waitErr, logs.String())
		default:
		}
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, process.URL+"/", nil)
		response, requestErr := client.Do(request)
		cancel()
		if requestErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxReadyBody))
			_ = response.Body.Close()
			select {
			case <-process.done:
				return nil, fmt.Errorf("binary exited during readiness: %v\n%s", process.waitErr, logs.String())
			default:
			}
			if response.StatusCode == http.StatusOK {
				return process, nil
			}
		}
		select {
		case <-process.done:
			return nil, fmt.Errorf("binary exited before readiness: %v\n%s", process.waitErr, logs.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	return nil, fmt.Errorf("binary did not become ready at %s\n%s", process.URL, logs.String())
}

var protectedEnvironment = map[string]bool{
	"HOME": true, "USERPROFILE": true, "XDG_CONFIG_HOME": true, "XDG_DATA_HOME": true,
	"XDG_CACHE_HOME": true, "TMPDIR": true, "TMP": true, "TEMP": true,
	"APPDATA": true, "LOCALAPPDATA": true, "MODKEEPER_SERVER_HOST": true, "MODKEEPER_SERVER_PORT": true,
	testnetwork.PolicyEnv: true,
}

func validateExtraEnv(extra []string) error {
	for _, entry := range extra {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			return fmt.Errorf("invalid child environment entry %q", entry)
		}
		if protectedEnvironment[strings.ToUpper(key)] {
			return fmt.Errorf("child environment cannot override isolation variable %q", key)
		}
	}
	return nil
}

func isolatedEnvironment(parent []string, paths map[string]string, host string, port int, extra []string) []string {
	env := make(map[string]string, len(parent)+len(paths)+len(extra)+3)
	for _, entry := range parent {
		key, value, ok := strings.Cut(entry, "=")
		if ok && !protectedEnvironment[strings.ToUpper(key)] {
			env[key] = value
		}
	}
	for key, value := range paths {
		env[key] = value
	}
	env["MODKEEPER_SERVER_HOST"] = host
	env["MODKEEPER_SERVER_PORT"] = strconv.Itoa(port)
	env[testnetwork.PolicyEnv] = testnetwork.PolicyLoopback
	for _, entry := range extra {
		key, value, _ := strings.Cut(entry, "=")
		env[key] = value
	}
	result := make([]string, 0, len(env))
	for key, value := range env {
		result = append(result, key+"="+value)
	}
	return result
}
