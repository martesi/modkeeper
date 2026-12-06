//go:build !server

package backend

import (
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

// desktopOS is a small seam for testing platform command selection.
var desktopOS = runtime.GOOS

// DesktopLauncher dispatches a native desktop command and reports startup or
// immediate handoff errors.
type DesktopLauncher func(name string, args ...string) error

// DesktopShellLauncher hands a path to the Windows shell's registered handler.
type DesktopShellLauncher func(path string, isDir bool) error

// runDesktopCommand launches a desktop handler and waits so a failed handler
// is reported rather than being mistaken for a successful open.
var runDesktopCommand DesktopLauncher = func(name string, args ...string) error {
	return runNativeDesktopCommand(name, args...)
}

// runWindowsShellExecute is populated by the Windows-only implementation.
var runWindowsShellExecute DesktopShellLauncher

const desktopHandoffGracePeriod = 150 * time.Millisecond

func runNativeDesktopCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if runtime.GOOS != "linux" {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(desktopHandoffGracePeriod)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		// A still-running xdg-open process accepted the handoff. Keep consuming
		// Wait in the owned goroutine and log any failure reported after acceptance.
		go func() {
			if err := <-done; err != nil {
				slog.Warn("desktop handler failed after handoff acceptance", "command", name, "error", err)
			}
		}()
		return nil
	}
}

// SetDesktopLauncher configures the native desktop host. A nil launcher marks
// the host unavailable. The default launcher waits briefly for Linux handlers
// and reaps accepted handlers asynchronously.
func SetDesktopLauncher(launcher DesktopLauncher) {
	runDesktopCommand = launcher
}

var openPathTarget = func(path string, isDir bool) error {
	if runDesktopCommand == nil {
		return models.Fail(models.Unexpected, "desktop host is unavailable")
	}
	if desktopOS == "windows" {
		if runWindowsShellExecute == nil {
			return models.Fail(models.Unexpected, "desktop host is unavailable")
		}
		if err := runWindowsShellExecute(path, isDir); err != nil {
			return models.Fail(models.IOError, err.Error())
		}
		return nil
	}
	name, args := desktopOpenCommand(path, isDir)
	if err := runDesktopCommand(name, args...); err != nil {
		return models.Fail(models.IOError, err.Error())
	}
	return nil
}

func desktopOpenCommand(path string, isDir bool) (string, []string) {
	switch desktopOS {
	case "windows":
		if !isDir {
			// FileProtocolHandler delegates to the file's registered default application.
			return "rundll32.exe", []string{"url.dll,FileProtocolHandler", path}
		}
		return "explorer.exe", []string{path}
	case "darwin":
		if !isDir {
			// Without -R, Launch Services opens the file with its default application.
			return "open", []string{path}
		}
		// Finder opens directories directly; -R is only needed to reveal a file.
		return "open", []string{path}
	default:
		// xdg-open delegates files and directories to their associated desktop handlers.
		if strings.HasPrefix(path, "-") {
			path = "./" + path
		}
		return "xdg-open", []string{path}
	}
}
