//go:build linux

package native

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBoundedAutomationCommandStopsHungSnapshot(t *testing.T) {
	home := fakeAutomationHome(t)
	fakeAutomationFIFO(t, filepath.Join(home, "fake.fifo"))
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	output, err := runBoundedAutomationCommand(ctx, "/bin/sh", home, "-c", `printf started; read line < "$HOME/fake.fifo"`)
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("hung snapshot result = %q, %v; context error = %v", output, err, ctx.Err())
	}
	if !strings.Contains(output, "started") {
		t.Fatalf("hung snapshot output = %q, want its partial output", output)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("hung snapshot took %s to stop after its 150ms deadline", elapsed)
	}
}

func TestBoundedAutomationCommandClosesInheritedOutputPipe(t *testing.T) {
	home := fakeAutomationHome(t)
	fakeAutomationFIFO(t, filepath.Join(home, "fake.fifo"))
	pidFile := filepath.Join(home, "descendant.pid")
	t.Cleanup(func() { killFakeDescendant(t, pidFile) })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	script := `(read line < "$HOME/fake.fifo") & echo $! > "$HOME/descendant.pid"; printf parent-exited; exit 0`
	output, err := runAutomationCommandWithWaitDelay(ctx, 100*time.Millisecond, "/bin/sh", home, "-c", script)
	if !errors.Is(err, exec.ErrWaitDelay) {
		t.Fatalf("inherited output pipe error = %v, want %v; output=%q", err, exec.ErrWaitDelay, output)
	}
	if !strings.Contains(output, "parent-exited") {
		t.Fatalf("inherited output pipe output = %q, want parent output", output)
	}
	if ctx.Err() != nil {
		t.Fatalf("inherited pipe test unexpectedly reached its context deadline: %v", ctx.Err())
	}
}

func TestAutomationCommandReturnsNonTimeoutErrors(t *testing.T) {
	home := fakeAutomationHome(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	output, err := runAutomationCommand(ctx, "/bin/sh", home, "-c", "printf failed; exit 7")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 7 {
		t.Fatalf("failed snapshot error = %v, want exit code 7", err)
	}
	if ctx.Err() != nil || !strings.Contains(output, "failed") {
		t.Fatalf("non-timeout snapshot = %q, context error %v", output, ctx.Err())
	}
}

func TestWaitSemanticTreeRetainsLastSuccessfulSnapshotOnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	calls := 0
	tree, err := waitSemanticTree(ctx, "fake transition", func(string) bool { return false }, func(ctx context.Context) (string, error) {
		calls++
		if calls == 1 {
			return "last-good-accessibility-tree", nil
		}
		<-ctx.Done()
		return "partial-timeout-output", ctx.Err()
	})
	if err == nil || tree != "" {
		t.Fatalf("timed out semantic wait = %q, %v; want an error", tree, err)
	}
	if !strings.Contains(err.Error(), "last-good-accessibility-tree") || !strings.Contains(err.Error(), "partial-timeout-output") {
		t.Fatalf("timeout error did not preserve last tree and partial snapshot: %v", err)
	}
}

func fakeAutomationHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, dir := range []string{"config", "cache", "tmp"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func fakeAutomationFIFO(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("create fake snapshot FIFO: %v", err)
	}
}

func killFakeDescendant(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Errorf("read fake descendant PID: %v", err)
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		t.Errorf("parse fake descendant PID %q: %v", data, err)
		return
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Errorf("find fake descendant %d: %v", pid, err)
		return
	}
	if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("kill fake descendant %d: %v", pid, err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		if err != nil {
			t.Errorf("inspect fake descendant %d: %v", pid, err)
			return
		}
		closeName := strings.LastIndexByte(string(stat), ')')
		if closeName < 0 {
			t.Errorf("malformed fake descendant %d process stat", pid)
			return
		}
		fields := strings.Fields(string(stat[closeName+1:]))
		if len(fields) > 0 && fields[0] == "Z" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("fake descendant %d remained alive after cleanup", pid)
}
