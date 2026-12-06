package uiapp

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/stager"
)

func TestUploadStoreKeepsDisplayNameAndPinsPerTaskInstance(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	handle, err := store.Save("../important-mod.zip", strings.NewReader("archive"))
	if err != nil {
		t.Fatal(err)
	}
	path, name, ok := store.Pin(handle, "task-1", "instance-1")
	if !ok {
		t.Fatal("pin failed")
	}
	if name != "important-mod.zip" || filepath.Base(path) != name {
		t.Fatalf("upload path=%q display name=%q", path, name)
	}
	store.Release("older-instance")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unrelated task instance released upload: %v", err)
	}
	store.Release("instance-1")
	waitForUploadRemoval(t, path)
}

func TestUploadStoreDoesNotTransferAHandleOwnedByAnotherExecution(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	handle, err := store.Save("owned.zip", strings.NewReader("archive"))
	if err != nil {
		t.Fatal(err)
	}
	path, _, ok := store.Pin(handle, "reused-task", "execution-a")
	if !ok {
		t.Fatal("first execution could not reserve upload")
	}
	if _, _, ok := store.Pin(handle, "reused-task", "execution-b"); ok {
		t.Fatal("second execution stole an upload that is still owned")
	}
	store.Release("execution-b")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("rejected execution changed the first execution's upload: %v", err)
	}
}

func TestUploadStoreReservesHandleSetsAtomically(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	one, err := store.Save("one.zip", strings.NewReader("one"))
	if err != nil {
		t.Fatal(err)
	}
	two, err := store.Save("two.zip", strings.NewReader("two"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Reserve([]string{one}, "same-task", "execution-a"); !ok {
		t.Fatal("initial reservation failed")
	}
	if _, ok := store.Reserve([]string{two, one}, "same-task", "execution-b"); ok {
		t.Fatal("partially owned handle set was accepted")
	}
	if _, ok := store.Reserve([]string{two, two}, "same-task", "execution-c"); ok {
		t.Fatal("duplicate handle set was accepted")
	}
	if _, ok := store.Reserve([]string{two}, "same-task", "execution-d"); !ok {
		t.Fatal("failed reservation changed ownership of its unowned handle")
	}
	if _, ok := store.Reserve([]string{one}, "same-task", "execution-e"); ok {
		t.Fatal("failed reservation changed existing owner")
	}
}

func TestUploadedDisplayNameIsUsedByRealStager(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("SPT/user/mods/InstalledMod/InstalledMod.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("binary")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	store := newUploadStore()
	t.Cleanup(store.Close)
	handle, err := store.Save("important-mod.zip", bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	path, displayName, ok := store.Pin(handle, "task", "instance")
	if !ok {
		t.Fatal("pin failed")
	}
	if displayName != "important-mod.zip" {
		t.Fatalf("display name=%q", displayName)
	}
	staged, err := stager.Resolve([]string{path}, t.TempDir(), "SPT/user/mods", "BepInEx/plugins", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(staged) != 1 || staged[0].Name != "important-mod" {
		t.Fatalf("stager used upload name: %#v", staged)
	}
}

func TestUploadStoreEnforcesAggregateQuotaWhileReceivingConcurrentFiles(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	store.maxFileBytes = 8
	store.maxTotalBytes = 10
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	quotaErrors := 0
	names := make(map[string]bool)
	for _, name := range []string{"first.zip", "second.zip"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			<-start
			handle, err := store.Save(name, strings.NewReader("123456"))
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if !strings.Contains(err.Error(), "quota") {
					t.Errorf("Save error=%v", err)
				}
				quotaErrors++
				return
			}
			success++
			store.mu.Lock()
			record := store.entries[handle]
			names[record.displayName] = true
			store.mu.Unlock()
		}(name)
	}
	close(start)
	wg.Wait()
	if success != 1 || quotaErrors != 1 || len(names) != 1 {
		t.Fatalf("concurrent quota result success=%d rejected=%d names=%v", success, quotaErrors, names)
	}
}

type stalledUploadReader struct {
	entered chan struct{}
	release chan struct{}
}

func (r stalledUploadReader) Read([]byte) (int, error) {
	select {
	case <-r.entered:
	default:
		close(r.entered)
	}
	<-r.release
	return 0, io.EOF
}

func TestStalledUploadReceiveDoesNotBlockTerminalRelease(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	handle, err := store.Save("active.zip", strings.NewReader("active"))
	if err != nil {
		t.Fatal(err)
	}
	path, _, ok := store.Pin(handle, "task", "execution")
	if !ok {
		t.Fatal("pin failed")
	}
	reader := stalledUploadReader{entered: make(chan struct{}), release: make(chan struct{})}
	saved := make(chan error, 1)
	go func() { _, err := store.Save("stalled.zip", reader); saved <- err }()
	<-reader.entered
	released := make(chan struct{})
	go func() { store.Release("execution"); close(released) }()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("terminal upload release waited for a stalled receive")
	}
	close(reader.release)
	if err := <-saved; err != nil {
		t.Fatalf("empty stalled upload: %v", err)
	}
	waitForUploadRemoval(t, path)
}

func TestUploadStoreDoesNotExpireLivePinAndExpiresUnownedEntries(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	handle, err := store.Save("expire.zip", strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	path, _, ok := store.Pin(handle, "task", "instance")
	if !ok {
		t.Fatal("pin failed")
	}
	store.mu.Lock()
	store.entries[handle].expires = time.Now().Add(-time.Second)
	store.mu.Unlock()
	store.mu.Lock()
	store.expireLocked(time.Now())
	store.mu.Unlock()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expiry sweep removed live execution pin: %v", err)
	}
	store.Release("instance")
	waitForUploadRemoval(t, path)
	unowned, err := store.Save("abandoned.zip", strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.entries[unowned].expires = time.Now().Add(-time.Second)
	unownedPath := store.entries[unowned].path
	store.expireLocked(time.Now())
	store.mu.Unlock()
	waitForUploadRemoval(t, unownedPath)
	store.mu.Lock()
	_, exists := store.entries[unowned]
	store.mu.Unlock()
	if exists {
		t.Fatal("expired unowned entry remains registered")
	}
}

func waitForUploadRemoval(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("upload still exists after cleanup: %s", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat upload: %v", err)
	}
}

func TestUploadStoreLeaseOnlyRemovesExpiredOwnerDirectories(t *testing.T) {
	live := newUploadStore()
	t.Cleanup(live.Close)
	path := live.dir
	old, err := os.MkdirTemp(os.TempDir(), "modkeeper-archives-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(old) })
	lease := filepath.Join(old, ".lease")
	if err := os.WriteFile(lease, []byte("modkeeper-upload-owner:expired"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-leaseLifetime - time.Minute)
	if err := os.Chtimes(lease, stale, stale); err != nil {
		t.Fatal(err)
	}
	other := newUploadStore()
	t.Cleanup(other.Close)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("live owner directory removed: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("expired lease directory remains: %v", err)
	}
}

func TestUploadLeaseRenewsWhileExpiryScanWaitsForStoreLock(t *testing.T) {
	store := newUploadStoreWithIntervals(10*time.Millisecond, 10*time.Millisecond)
	t.Cleanup(store.Close)
	store.mu.Lock()
	defer store.mu.Unlock()
	stale := time.Now().Add(-leaseLifetime - time.Minute)
	if err := os.Chtimes(store.lease, stale, stale); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		info, err := os.Stat(store.lease)
		if err != nil {
			t.Fatal(err)
		}
		if info.ModTime().After(stale) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("lease timestamp was not renewed while expiry scan waited for the store lock")
}

func TestUploadStoreCloseAfterInitializationFailure(t *testing.T) {
	writeUploadStoreLease = func(string, []byte, os.FileMode) error {
		return errors.New("injected lease write failure")
	}
	t.Cleanup(func() { writeUploadStoreLease = os.WriteFile })

	store := newUploadStore()
	if store.dir != "" {
		t.Fatalf("store initialized despite lease write failure: %q", store.dir)
	}
	if !store.leaseStarted || !store.expiryStarted || !store.cleanupStarted {
		t.Fatalf("lease write failed before workers started: lease=%t expiry=%t cleanup=%t", store.leaseStarted, store.expiryStarted, store.cleanupStarted)
	}
	closed := make(chan struct{})
	go func() {
		store.Close()
		store.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close blocked after lease initialization failure")
	}
}

func TestUploadStoreRejectsOversizeAndNamesErrors(t *testing.T) {
	store := newUploadStore()
	t.Cleanup(store.Close)
	store.maxFileBytes = 3
	store.maxTotalBytes = 10
	_, err := store.Save("original-name.zip", io.LimitReader(strings.NewReader("123456"), 6))
	if err == nil || !strings.Contains(err.Error(), "original-name.zip") {
		t.Fatalf("upload error=%v", err)
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		t.Fatalf("quota failure unexpectedly became path error: %v", err)
	}
}
