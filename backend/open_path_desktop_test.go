//go:build !server

package backend

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestOpenPathOpensFileWithDefaultHandler(t *testing.T) {
	file := testPathWithSpaces(t)
	var calls *[]desktopLaunch
	var windowsCalls *[]windowsLaunch
	if runtime.GOOS == "windows" {
		windowsCalls = captureWindowsLauncher(t, nil)
	} else {
		calls = captureDesktopLauncher(t, nil)
	}
	if err := (&App{}).OpenPath(file); err != nil {
		t.Fatalf("open file: %v", err)
	}
	if runtime.GOOS == "windows" {
		assertSingleWindowsLaunch(t, windowsCalls, file, false)
	} else {
		name, args := expectedFileLaunch(runtime.GOOS, file)
		assertSingleLaunch(t, calls, name, args)
	}
}

func TestOpenPathOpensDirectoryInFileManager(t *testing.T) {
	dir := t.TempDir()
	var calls *[]desktopLaunch
	var windowsCalls *[]windowsLaunch
	if runtime.GOOS == "windows" {
		windowsCalls = captureWindowsLauncher(t, nil)
	} else {
		calls = captureDesktopLauncher(t, nil)
	}
	if err := (&App{}).OpenPath(dir); err != nil {
		t.Fatalf("open directory: %v", err)
	}
	if runtime.GOOS == "windows" {
		assertSingleWindowsLaunch(t, windowsCalls, dir, true)
	} else {
		name, args := expectedDirectoryLaunch(runtime.GOOS, dir)
		assertSingleLaunch(t, calls, name, args)
	}
}

func TestOpenPathUnavailableHost(t *testing.T) {
	original := runDesktopCommand
	SetDesktopLauncher(nil)
	t.Cleanup(func() { runDesktopCommand = original })
	err := (&App{}).OpenPath(t.TempDir())
	assertErrorCode(t, err, models.Unexpected)
}

func TestOpenPathFailedCommand(t *testing.T) {
	calls := captureDesktopLauncher(t, errors.New("exit status 7"))
	err := (&App{}).OpenPath(t.TempDir())
	assertErrorCode(t, err, models.IOError)
	if len(*calls) != 1 {
		t.Fatalf("launch count = %d, want 1", len(*calls))
	}
}

func TestDesktopCommandWaitsForFailedChild(t *testing.T) {
	name, args := "sh", []string{"-c", "exit 7"}
	if runtime.GOOS == "windows" {
		name, args = "cmd.exe", []string{"/c", "exit 7"}
	}
	if err := runDesktopCommand(name, args...); err == nil {
		t.Fatal("expected non-zero child exit to be reported")
	}
}

func TestDesktopCommandAcceptsLongLivedLinuxHandler(t *testing.T) {
	requireLinuxDesktop(t)
	started := time.Now()
	if err := runNativeDesktopCommand("sh", "-c", "sleep 1"); err != nil {
		t.Fatalf("launch long-lived handler: %v", err)
	}
	if elapsed := time.Since(started); elapsed >= 800*time.Millisecond {
		t.Fatalf("handoff took %v; want return before handler exits", elapsed)
	}
	// Let the accepted child exit so the async Wait goroutine can reap it before
	// the test process ends.
	time.Sleep(900 * time.Millisecond)
}

func TestDesktopCommandReportsImmediateLinuxFailure(t *testing.T) {
	requireLinuxDesktop(t)
	if err := runNativeDesktopCommand("sh", "-c", "exit 7"); err == nil {
		t.Fatal("expected immediate handler failure")
	}
}

func TestOpenPathWindowsFileWithSpaces(t *testing.T) {
	originalOS := desktopOS
	desktopOS = "windows"
	t.Cleanup(func() { desktopOS = originalOS })
	file := filepath.Join(t.TempDir(), "file with spaces.txt")
	if err := os.WriteFile(file, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := captureWindowsLauncher(t, nil)
	if err := (&App{}).OpenPath(file); err != nil {
		t.Fatalf("open Windows file: %v", err)
	}
	assertSingleWindowsLaunch(t, calls, file, false)
}

func TestOpenPathWindowsDirectoryHandoff(t *testing.T) {
	originalOS := desktopOS
	desktopOS = "windows"
	t.Cleanup(func() { desktopOS = originalOS })
	dir := t.TempDir()
	calls := captureWindowsLauncher(t, nil)
	if err := (&App{}).OpenPath(dir); err != nil {
		t.Fatalf("open Windows directory: %v", err)
	}
	assertSingleWindowsLaunch(t, calls, dir, true)
}

func TestOpenPathWindowsFileHandoffFailure(t *testing.T) {
	originalOS := desktopOS
	desktopOS = "windows"
	t.Cleanup(func() { desktopOS = originalOS })
	file := testPathWithSpaces(t)
	calls := captureWindowsLauncher(t, errors.New("ShellExecute rejected file"))
	err := (&App{}).OpenPath(file)
	assertErrorCode(t, err, models.IOError)
	assertSingleWindowsLaunch(t, calls, file, false)
}

func TestOpenPathLinuxRelativeOptionLikeFile(t *testing.T) {
	requireLinuxDesktop(t)
	dir := changeToTempDir(t)
	file := "--help"
	if err := os.WriteFile(filepath.Join(dir, file), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalOS := desktopOS
	desktopOS = "linux"
	t.Cleanup(func() { desktopOS = originalOS })
	calls := captureDesktopLauncher(t, nil)
	if err := (&App{}).OpenPath(file); err != nil {
		t.Fatalf("open option-like file: %v", err)
	}
	assertSingleLaunch(t, calls, "xdg-open", []string{"./--help"})
}

func TestOpenPathLinuxRelativeOptionLikeDirectory(t *testing.T) {
	requireLinuxDesktop(t)
	dir := changeToTempDir(t)
	folder := "--folder"
	if err := os.Mkdir(filepath.Join(dir, folder), 0o700); err != nil {
		t.Fatal(err)
	}
	originalOS := desktopOS
	desktopOS = "linux"
	t.Cleanup(func() { desktopOS = originalOS })
	calls := captureDesktopLauncher(t, nil)
	if err := (&App{}).OpenPath(folder); err != nil {
		t.Fatalf("open option-like directory: %v", err)
	}
	assertSingleLaunch(t, calls, "xdg-open", []string{"./--folder"})
}

func requireLinuxDesktop(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("relative xdg-open option protection is Linux-specific")
	}
}

func changeToTempDir(t *testing.T) string {
	t.Helper()
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	return dir
}

type desktopLaunch struct {
	name string
	args []string
}

type windowsLaunch struct {
	path  string
	isDir bool
}

func captureWindowsLauncher(t *testing.T, launchErr error) *[]windowsLaunch {
	t.Helper()
	original := runWindowsShellExecute
	calls := []windowsLaunch{}
	runWindowsShellExecute = func(path string, isDir bool) error {
		calls = append(calls, windowsLaunch{path: path, isDir: isDir})
		return launchErr
	}
	t.Cleanup(func() { runWindowsShellExecute = original })
	return &calls
}

func assertSingleWindowsLaunch(t *testing.T, calls *[]windowsLaunch, wantPath string, wantIsDir bool) {
	t.Helper()
	if len(*calls) != 1 {
		t.Fatalf("Windows launch count = %d, want 1", len(*calls))
	}
	got := (*calls)[0]
	if got.path != wantPath || got.isDir != wantIsDir {
		t.Fatalf("Windows launch = (%q, %t), want (%q, %t)", got.path, got.isDir, wantPath, wantIsDir)
	}
}

func captureDesktopLauncher(t *testing.T, launchErr error) *[]desktopLaunch {
	t.Helper()
	original := runDesktopCommand
	calls := []desktopLaunch{}
	runDesktopCommand = func(name string, args ...string) error {
		calls = append(calls, desktopLaunch{name: name, args: append([]string(nil), args...)})
		return launchErr
	}
	t.Cleanup(func() { runDesktopCommand = original })
	return &calls
}

func assertSingleLaunch(t *testing.T, calls *[]desktopLaunch, wantName string, wantArgs []string) {
	t.Helper()
	if len(*calls) != 1 {
		t.Fatalf("launch count = %d, want 1", len(*calls))
	}
	got := (*calls)[0]
	if got.name != wantName || !reflect.DeepEqual(got.args, wantArgs) {
		t.Fatalf("launch = %q %q, want %q %q", got.name, got.args, wantName, wantArgs)
	}
}

func expectedFileLaunch(goos, path string) (string, []string) {
	switch goos {
	case "windows":
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", path}
	case "darwin":
		return "open", []string{path}
	default:
		return "xdg-open", []string{path}
	}
}

func expectedDirectoryLaunch(goos, path string) (string, []string) {
	switch goos {
	case "windows":
		return "explorer.exe", []string{path}
	case "darwin":
		return "open", []string{path}
	default:
		return "xdg-open", []string{path}
	}
}

func testPathWithSpaces(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file with spaces.txt")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
