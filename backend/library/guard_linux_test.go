//go:build linux

package library

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/backend/process"
	"github.com/martes/modkeeper/backend/testenv"
)

func TestSyncRefusesWhileNativeSPTServerRuns(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	env, svc := deleteFixture(t)
	server := filepath.Join(env.GameRoot, "SPT_Runtime")
	if err := os.RemoveAll(filepath.Join(env.GameRoot, "SPT")); err != nil {
		t.Fatal(err)
	}
	env.WriteServerExe("SPT_Runtime")
	testenv.WriteTree(t, svc.active.ModsDir, map[string]string{
		"fixture/SPT/user/mods/Fixture/mod.dll": "payload",
	})
	svc.active.manifest.Mods["fixture"] = models.Mod{ID: "fixture", Enabled: true, Type: models.ModTypeServer}
	target := filepath.Join(server, "user", "mods", "Fixture", "mod.dll")
	linux := filepath.Join(server, "SPT.Server.Linux")
	if err := os.WriteFile(linux, data, 0755); err != nil {
		t.Fatal(err)
	}
	// Keep the child alive until the parent closes its input. Some systems
	// provide sleep as a multicall executable that cannot run when renamed.
	cmd := exec.CommandContext(t.Context(), linux, "-test.run=^TestNativeSPTProcessFixture$")
	cmd.Env = append(os.Environ(), "MODKEEPER_NATIVE_SPT_PROCESS_FIXTURE=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	svc.Inspector = process.Linux{}
	if running, err := svc.Inspector.IsRunning([]string{linux}); err != nil || !running {
		t.Fatalf("native fixture not visible in /proc: %t (%v)", running, err)
	}
	id := svc.active.manifest.ID
	_, err = svc.SyncMods(models.SyncModsInput{TaskID: "native-spt-running", LibraryID: id}, nil)
	var coded *models.Error
	if !errors.As(err, &coded) || coded.Code != models.GameOrServerRunning {
		svc.Wait()
		t.Fatalf("Sync with native server running: got %v, want GameOrServerRunning", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("refused Sync touched its target: %v", err)
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SyncMods(models.SyncModsInput{TaskID: "native-spt-stopped", LibraryID: id}, nil); err != nil {
		t.Fatalf("Sync with native server stopped: %v", err)
	}
	svc.Wait()
	if content, err := os.ReadFile(target); err != nil || string(content) != "payload" {
		t.Fatalf("Sync after stopping server: read %q (%v)", content, err)
	}
}

func TestNativeSPTProcessFixture(t *testing.T) {
	if os.Getenv("MODKEEPER_NATIVE_SPT_PROCESS_FIXTURE") != "1" {
		return
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
}
