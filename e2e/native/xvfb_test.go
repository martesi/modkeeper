//go:build linux

package native

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// These helpers keep private-display discovery and process identity checks
// shared by native-window journeys without growing shell_test.go further.
type xvfbProcess struct {
	pid        int
	parentPID  int
	display    string
	displayArg string
	startTime  uint64
}

func requireIsolatedXvfb(t *testing.T) xvfbProcess {
	t.Helper()
	if os.Getenv("MODKEEPER_NATIVE_E2E_ISOLATED_XVFB") != "1" {
		t.Fatal("native E2E must run through task test:native-e2e on its private xvfb-run display")
	}
	if os.Getenv("GDK_BACKEND") != "x11" {
		t.Fatalf("GDK_BACKEND=%q, want x11", os.Getenv("GDK_BACKEND"))
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		t.Fatalf("WAYLAND_DISPLAY must be unset, got %q", os.Getenv("WAYLAND_DISPLAY"))
	}
	display := os.Getenv("DISPLAY")
	match := regexp.MustCompile(`^:([0-9]+)(?:\.[0-9]+)?$`).FindStringSubmatch(display)
	if len(match) != 2 {
		t.Fatalf("DISPLAY=%q is not the private local display provided by xvfb-run", display)
	}
	displayArg := ":" + match[1]
	output, err := runNativeDiagnosticCommand("xdpyinfo")
	if err != nil {
		t.Fatalf("cannot query isolated X display %s: %v; output=%q", display, err, output)
	}
	width, height, err := parseXDisplayDimensions(output)
	if err != nil {
		t.Fatalf("cannot parse isolated X display %s dimensions: %v; output=%q", display, err, output)
	}
	t.Logf("verified_xvfb_display=%s dimensions=%dx%d", display, width, height)
	if width < 1200 || height < 800 {
		t.Fatalf("isolated X display is %dx%d; native journey requires at least 1200x800", width, height)
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatalf("read process table to identify Xvfb: %v", err)
	}
	var matches []xvfbProcess
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "Xvfb" {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if len(args) < 2 || filepath.Base(args[0]) != "Xvfb" || !contains(args[1:], displayArg) {
			continue
		}
		startTime, parentPID, err := procIdentity(pid)
		if err == nil && parentIsXvfbRun(parentPID) {
			matches = append(matches, xvfbProcess{pid: pid, parentPID: parentPID, display: display, displayArg: displayArg, startTime: startTime})
		}
	}
	if len(matches) != 1 {
		t.Fatalf("expected exactly one Xvfb process for DISPLAY=%s (%s); found %d", display, displayArg, len(matches))
	}
	if err := matches[0].verify(); err != nil {
		t.Fatal(err)
	}
	return matches[0]
}

func parseXDisplayDimensions(output string) (int, int, error) {
	match := regexp.MustCompile(`(?m)^\s*dimensions:\s*([0-9]+)x([0-9]+) pixels`).FindStringSubmatch(output)
	if len(match) != 3 {
		return 0, 0, fmt.Errorf("xdpyinfo dimensions line not found")
	}
	width, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, 0, fmt.Errorf("parse display width: %w", err)
	}
	height, err := strconv.Atoi(match[2])
	if err != nil {
		return 0, 0, fmt.Errorf("parse display height: %w", err)
	}
	return width, height, nil
}

func TestParseXDisplayDimensions(t *testing.T) {
	width, height, err := parseXDisplayDimensions("name of display: :99\n  dimensions: 1280x900 pixels (338x238 millimeters)\n")
	if err != nil || width != 1280 || height != 900 {
		t.Fatalf("display dimensions = %dx%d, %v; want 1280x900", width, height, err)
	}
	if _, _, err := parseXDisplayDimensions("no dimensions here"); err == nil {
		t.Fatal("malformed xdpyinfo output unexpectedly parsed")
	}
}

func (x xvfbProcess) verify() error {
	if os.Getenv("DISPLAY") != x.display || os.Getenv("GDK_BACKEND") != "x11" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return fmt.Errorf("isolated X11 environment changed: DISPLAY=%q GDK_BACKEND=%q WAYLAND_DISPLAY=%q", os.Getenv("DISPLAY"), os.Getenv("GDK_BACKEND"), os.Getenv("WAYLAND_DISPLAY"))
	}
	comm, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(x.pid), "comm"))
	if err != nil || strings.TrimSpace(string(comm)) != "Xvfb" {
		return fmt.Errorf("verified Xvfb PID %d is no longer available", x.pid)
	}
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(x.pid), "cmdline"))
	if err != nil {
		return fmt.Errorf("read verified Xvfb PID %d command line: %w", x.pid, err)
	}
	args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	if len(args) < 2 || filepath.Base(args[0]) != "Xvfb" || !contains(args[1:], x.displayArg) {
		return fmt.Errorf("PID %d no longer identifies Xvfb for %s", x.pid, x.display)
	}
	startTime, parentPID, err := procIdentity(x.pid)
	if err != nil || startTime != x.startTime || parentPID != x.parentPID || !parentIsXvfbRun(parentPID) {
		return fmt.Errorf("Xvfb process identity changed for PID %d", x.pid)
	}
	return nil
}

func procIdentity(pid int) (startTime uint64, parentPID int, err error) {
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, 0, err
	}
	closeName := strings.LastIndexByte(string(stat), ')')
	if closeName < 0 {
		return 0, 0, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	fields := strings.Fields(string(stat[closeName+1:]))
	if len(fields) <= 19 {
		return 0, 0, fmt.Errorf("short /proc/%d/stat", pid)
	}
	parentPID, err = strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, err
	}
	startTime, err = strconv.ParseUint(fields[19], 10, 64)
	return startTime, parentPID, err
}

func parentIsXvfbRun(parentPID int) bool {
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(parentPID), "cmdline"))
	return err == nil && strings.Contains(strings.ReplaceAll(string(cmdline), "\x00", " "), "xvfb-run")
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
