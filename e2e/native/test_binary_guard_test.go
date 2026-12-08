//go:build linux

package native

import (
	"debug/buildinfo"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

const nativeE2EModulePath = "github.com/martes/modkeeper"

func requireGuardedNativeBinary(t *testing.T, path string) string {
	t.Helper()
	resolvedPath, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("resolve native E2E binary %q; refusing to launch without verified test-network policy: %v", path, err)
	}
	fileInfo, err := os.Stat(resolvedPath)
	if err != nil {
		t.Fatalf("inspect native E2E binary %q; refusing to launch without verified test-network policy: %v", resolvedPath, err)
	}
	if !fileInfo.Mode().IsRegular() {
		t.Fatalf("native E2E binary %q is not a regular file; refusing to launch", resolvedPath)
	}
	info, err := buildinfo.ReadFile(resolvedPath)
	if err != nil {
		t.Fatalf("inspect native E2E binary %q; refusing to launch without verified test-network policy: %v", resolvedPath, err)
	}
	if err := validateNativeE2EBuildInfo(info); err != nil {
		t.Fatalf("refusing to launch native E2E binary %q: %v; build it with task build:native-e2e", resolvedPath, err)
	}
	return resolvedPath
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

func TestNativeE2EBinaryRequiresGuardedDesktopBuild(t *testing.T) {
	if binary := os.Getenv("MODKEEPER_NATIVE_E2E_BINARY"); binary != "" {
		_ = requireGuardedNativeBinary(t, binary)
	}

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
