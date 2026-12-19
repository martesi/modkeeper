//go:build linux

package native

import (
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	nativeE2EModulePath       = "github.com/martes/modkeeper"
	nativeSourceBuildEnv      = "MODKEEPER_NATIVE_E2E_SOURCE_BUILD"
	nativeProbeMarker         = "MODKEEPER_NATIVE_E2E_NETWORK_PROBE"
	nativeProbeFixture        = "MODKEEPER_NATIVE_E2E_NETWORK_PROBE_FIXTURE"
	nativeProbePassText       = "modkeeper: native E2E network policy probe passed"
	nativeProbeFailureTimeout = 15 * time.Second
)

var nativeBinaryBuild struct {
	buildOnce sync.Once
	probeOnce sync.Once
	directory string
	path      string
	buildErr  error
	probeErr  error
}

func TestMain(m *testing.M) {
	exitCode := m.Run()
	if nativeBinaryBuild.directory != "" {
		if err := os.RemoveAll(nativeBinaryBuild.directory); err != nil {
			fmt.Fprintf(os.Stderr, "remove trusted native E2E build directory: %v\n", err)
			if exitCode == 0 {
				exitCode = 1
			}
		}
	}
	os.Exit(exitCode)
}

// trustedNativeE2EBinary rebuilds the app from this checkout and probes its
// actual process behavior before any native journey launches it.
func trustedNativeE2EBinary(t *testing.T) string {
	t.Helper()
	nativeBinaryBuild.buildOnce.Do(buildTrustedNativeBinary)
	if nativeBinaryBuild.buildErr != nil {
		t.Fatalf("build native E2E app from the checked-out repository: %v", nativeBinaryBuild.buildErr)
	}
	info, err := buildinfo.ReadFile(nativeBinaryBuild.path)
	if err != nil {
		t.Fatalf("inspect trusted native E2E app build: %v", err)
	}
	if err := validateNativeE2EBuildInfo(info); err != nil {
		t.Fatalf("trusted native E2E app has unexpected build metadata: %v", err)
	}
	nativeBinaryBuild.probeOnce.Do(func() {
		nativeBinaryBuild.probeErr = runNativeNetworkPolicyProbe(nativeBinaryBuild.path)
	})
	if nativeBinaryBuild.probeErr != nil {
		t.Fatalf("trusted native E2E app failed its child-process network policy proof: %v", nativeBinaryBuild.probeErr)
	}
	return nativeBinaryBuild.path
}

func buildTrustedNativeBinary() {
	root, err := nativeModuleRoot()
	if err != nil {
		nativeBinaryBuild.buildErr = err
		return
	}
	nativeBinaryBuild.directory, err = os.MkdirTemp("", "modkeeper-native-e2e-source-")
	if err != nil {
		nativeBinaryBuild.buildErr = fmt.Errorf("create isolated build directory: %w", err)
		return
	}
	nativeBinaryBuild.path = filepath.Join(nativeBinaryBuild.directory, "modkeeper-native-e2e")
	command := exec.Command("go", "build", "-trimpath", "-tags", "e2e,modkeeper_test_network", "-o", nativeBinaryBuild.path, ".")
	command.Dir = root
	output, err := command.CombinedOutput()
	if err != nil {
		nativeBinaryBuild.buildErr = fmt.Errorf("go build failed: %w\n%s", err, output)
	}
}

func nativeModuleRoot() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get native test working directory: %w", err)
	}
	for {
		info, statErr := os.Stat(filepath.Join(directory, "go.mod"))
		if statErr == nil && !info.IsDir() {
			return directory, nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("inspect module root %q: %w", directory, statErr)
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", fmt.Errorf("could not find go.mod above %q", directory)
		}
		directory = parent
	}
}

func runNativeNetworkPolicyProbe(binary string) error {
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

	root, err := os.MkdirTemp("", "mkn-network-probe-")
	if err != nil {
		return fmt.Errorf("create isolated child environment: %w", err)
	}
	defer os.RemoveAll(root)
	for _, directory := range []string{"config", "data", "cache", "runtime", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o700); err != nil {
			return fmt.Errorf("create isolated child directory: %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), nativeProbeFailureTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, binary)
	command.WaitDelay = time.Second
	command.Env = envWith(os.Environ(), map[string]string{
		"CI":                            "",
		"HOME":                          root,
		"USERPROFILE":                   root,
		"XDG_CONFIG_HOME":               filepath.Join(root, "config"),
		"XDG_DATA_HOME":                 filepath.Join(root, "data"),
		"XDG_CACHE_HOME":                filepath.Join(root, "cache"),
		"XDG_RUNTIME_DIR":               filepath.Join(root, "runtime"),
		"TMPDIR":                        filepath.Join(root, "tmp"),
		"TMP":                           filepath.Join(root, "tmp"),
		"TEMP":                          filepath.Join(root, "tmp"),
		"MODKEEPER_TEST_NETWORK_POLICY": "",
		nativeProbeMarker:               "1",
		nativeProbeFixture:              fixture.URL,
	})
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		return fmt.Errorf("native child network policy probe timed out: %w\n%s", ctx.Err(), output)
	}
	if err != nil {
		return fmt.Errorf("native child network policy probe failed: %w\n%s", err, output)
	}
	if !strings.Contains(string(output), nativeProbePassText) {
		return fmt.Errorf("native child did not report a successful network policy probe:\n%s", output)
	}
	if got := fixtureRequests.Load(); got != 2 {
		return fmt.Errorf("loopback Forge fixture received %d requests, want mods and addons", got)
	}
	return nil
}

func validateNativeE2EBuildInfo(info *debug.BuildInfo) error {
	if info == nil {
		return errors.New("Go build metadata is unavailable")
	}
	if info.Main.Path != nativeE2EModulePath {
		return fmt.Errorf("main module is %q, want %q", info.Main.Path, nativeE2EModulePath)
	}
	for _, tag := range []string{"e2e", "modkeeper_test_network"} {
		if !hasBuildTag(info, tag) {
			return fmt.Errorf("binary lacks required Go build tag %q", tag)
		}
	}
	// Reject older prebuilt HTTP server artifacts before launching them.
	if hasBuildTag(info, "server") {
		return fmt.Errorf("binary has the server build tag, not a desktop build")
	}
	return nil
}

func hasBuildTag(info *debug.BuildInfo, wanted string) bool {
	for _, setting := range info.Settings {
		if setting.Key != "-tags" {
			continue
		}
		for _, tag := range strings.Split(setting.Value, ",") {
			if strings.TrimSpace(tag) == wanted {
				return true
			}
		}
	}
	return false
}

func TestNativeE2EBuildMetadataValidation(t *testing.T) {
	valid := &debug.BuildInfo{
		Main: debug.Module{Path: nativeE2EModulePath},
		Settings: []debug.BuildSetting{{
			Key: "-tags", Value: "e2e,modkeeper_test_network",
		}},
	}
	if err := validateNativeE2EBuildInfo(valid); err != nil {
		t.Fatalf("guarded desktop build was rejected: %v", err)
	}

	for _, test := range []struct {
		name string
		info *debug.BuildInfo
	}{
		{
			name: "untagged binary",
			info: &debug.BuildInfo{Main: debug.Module{Path: nativeE2EModulePath}},
		},
		{
			name: "server binary",
			info: &debug.BuildInfo{
				Main:     debug.Module{Path: nativeE2EModulePath},
				Settings: []debug.BuildSetting{{Key: "-tags", Value: "e2e,modkeeper_test_network,server"}},
			},
		},
		{
			name: "foreign module",
			info: &debug.BuildInfo{
				Main:     debug.Module{Path: "example.invalid/untrusted"},
				Settings: valid.Settings,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateNativeE2EBuildInfo(test.info); err == nil {
				t.Fatal("unsafe binary build metadata was accepted")
			}
		})
	}
}

func TestNativeE2ETrustedRepoBuildBlocksDefaultForgeEndpoint(t *testing.T) {
	if os.Getenv(nativeSourceBuildEnv) != "1" {
		t.Skipf("set %s by running task test:native-e2e", nativeSourceBuildEnv)
	}
	_ = trustedNativeE2EBinary(t)
}
