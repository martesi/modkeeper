package uiapp

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxUploadFileBytes  = int64(512 << 20)
	maxUploadTotalBytes = int64(2 << 30)
	uploadLifetime      = 24 * time.Hour
	leaseInterval       = time.Minute
	leaseLifetime       = 5 * time.Minute
)

var writeUploadStoreLease = os.WriteFile

type uploadRecord struct {
	path        string
	displayName string
	size        int64
	expires     time.Time
	taskID      string
	instance    string
}

type uploadStore struct {
	mu             sync.Mutex
	dir            string
	ownerDir       string
	lease          string
	owner          string
	used           int64
	reserved       int64
	entries        map[string]*uploadRecord
	maxFileBytes   int64
	maxTotalBytes  int64
	leaseEvery     time.Duration
	expiryEvery    time.Duration
	leaseStop      chan struct{}
	leaseDone      chan struct{}
	expiryStop     chan struct{}
	expiryDone     chan struct{}
	leaseStarted   bool
	expiryStarted  bool
	cleanupStarted bool
	closeOnce      sync.Once
	ownerLock      *uploadOwnerLock
	cleanupWake    chan struct{}
	cleanupStop    chan struct{}
	cleanupDone    chan struct{}
	deletions      []pendingUploadDeletion
}

type pendingUploadDeletion struct {
	dir  string
	size int64
}

func newUploadStore() *uploadStore {
	return newUploadStoreWithIntervals(leaseInterval, time.Minute)
}

func newUploadStoreWithIntervals(leaseEvery, expiryEvery time.Duration) *uploadStore {
	dir, err := os.MkdirTemp("", "modkeeper-archives-")
	if err != nil {
		return &uploadStore{entries: make(map[string]*uploadRecord)}
	}
	owner, err := randomToken()
	if err != nil {
		_ = os.RemoveAll(dir)
		return &uploadStore{entries: make(map[string]*uploadRecord)}
	}
	ownerLock, locked, err := acquireUploadOwnerLock(filepath.Join(dir, ".owner-lock"))
	if err != nil || !locked {
		_ = os.RemoveAll(dir)
		return &uploadStore{entries: make(map[string]*uploadRecord)}
	}
	s := &uploadStore{dir: dir, ownerDir: dir, lease: filepath.Join(dir, ".lease"), owner: owner, entries: make(map[string]*uploadRecord), maxFileBytes: maxUploadFileBytes, maxTotalBytes: maxUploadTotalBytes, leaseEvery: leaseEvery, expiryEvery: expiryEvery, leaseStop: make(chan struct{}), leaseDone: make(chan struct{}), expiryStop: make(chan struct{}), expiryDone: make(chan struct{}), ownerLock: ownerLock, cleanupWake: make(chan struct{}, 1), cleanupStop: make(chan struct{}), cleanupDone: make(chan struct{})}
	cleanupExpiredUploadDirs()
	go s.leaseLoop()
	s.leaseStarted = true
	go s.expiryLoop()
	s.expiryStarted = true
	go s.cleanupLoop()
	s.cleanupStarted = true
	if err := writeUploadStoreLease(s.lease, []byte("modkeeper-upload-owner:"+owner+"\n"), 0600); err != nil {
		s.dir = ""
		return s
	}
	return s
}

func cleanupExpiredUploadDirs() {
	roots, _ := filepath.Glob(filepath.Join(os.TempDir(), "modkeeper-archives-*"))
	for _, root := range roots {
		lease := filepath.Join(root, ".lease")
		before, beforeErr := os.ReadFile(lease)
		if beforeErr != nil || !strings.HasPrefix(string(before), "modkeeper-upload-owner:") || strings.TrimSpace(strings.TrimPrefix(string(before), "modkeeper-upload-owner:")) == "" {
			continue
		}
		lock, locked, lockErr := acquireUploadOwnerLock(filepath.Join(root, ".owner-lock"))
		if lockErr != nil || !locked {
			continue
		}
		info, err := os.Stat(lease)
		marker, readErr := os.ReadFile(lease)
		if err == nil && readErr == nil && string(marker) == string(before) && strings.HasPrefix(string(marker), "modkeeper-upload-owner:") && strings.TrimSpace(strings.TrimPrefix(string(marker), "modkeeper-upload-owner:")) != "" && time.Since(info.ModTime()) > leaseLifetime {
			if removeErr := os.RemoveAll(root); removeErr != nil {
				slog.Warn("remove expired upload owner directory", "path", root, "error", removeErr)
			}
		}
		lock.Close()
	}
}

func (s *uploadStore) leaseLoop() {
	leaseTicker := time.NewTicker(s.leaseEvery)
	defer leaseTicker.Stop()
	defer close(s.leaseDone)
	for {
		select {
		case <-s.leaseStop:
			return
		case <-leaseTicker.C:
			s.refreshLease()
		}
	}
}

func (s *uploadStore) expiryLoop() {
	ticker := time.NewTicker(s.expiryEvery)
	defer ticker.Stop()
	defer close(s.expiryDone)
	for {
		select {
		case <-s.expiryStop:
			return
		case <-ticker.C:
			s.mu.Lock()
			s.expireLocked(time.Now())
			s.mu.Unlock()
			cleanupExpiredUploadDirs()
		}
	}
}

func (s *uploadStore) refreshLease() {
	if s.lease == "" {
		return
	}
	now := time.Now()
	_ = os.Chtimes(s.lease, now, now)
}

func (s *uploadStore) Close() {
	s.closeOnce.Do(func() {
		if s.leaseStarted {
			close(s.leaseStop)
			<-s.leaseDone
		}
		if s.expiryStarted {
			close(s.expiryStop)
			<-s.expiryDone
		}
		if s.cleanupStarted {
			close(s.cleanupStop)
			select {
			case s.cleanupWake <- struct{}{}:
			default:
			}
			<-s.cleanupDone
		}
		if s.ownerDir != "" {
			if err := os.RemoveAll(s.ownerDir); err != nil {
				slog.Warn("remove upload owner directory", "path", s.ownerDir, "error", err)
			}
		}
		if s.ownerLock != nil {
			s.ownerLock.Close()
		}
	})
}

func (s *uploadStore) Save(filename string, source io.Reader) (string, error) {
	name := sanitizeArchiveName(filename)
	if s.dir == "" {
		return "", fmt.Errorf("upload %q: archive storage is unavailable", name)
	}
	handle, err := randomToken()
	if err != nil {
		return "", err
	}
	fileDir, err := os.MkdirTemp(s.dir, "upload-")
	if err != nil {
		return "", fmt.Errorf("create upload directory for %q: %w", name, err)
	}
	path := filepath.Join(fileDir, name)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.RemoveAll(fileDir)
		return "", fmt.Errorf("create upload %q: %w", name, err)
	}
	var written int64
	buffer := make([]byte, 32<<10)
	var saveErr error
	for {
		read, readErr := source.Read(buffer)
		if read > 0 {
			s.mu.Lock()
			s.expireLocked(time.Now())
			if written+int64(read) > s.maxFileBytes || s.used+s.reserved+int64(read) > s.maxTotalBytes {
				s.mu.Unlock()
				saveErr = fmt.Errorf("upload %q exceeds archive quota", name)
				break
			}
			s.reserved += int64(read)
			s.mu.Unlock()

			n, writeErr := file.Write(buffer[:read])
			s.mu.Lock()
			s.reserved -= int64(read)
			s.used += int64(n)
			s.mu.Unlock()
			written += int64(n)
			if writeErr != nil {
				saveErr = writeErr
				break
			}
			if n != read {
				saveErr = io.ErrShortWrite
				break
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				saveErr = readErr
			}
			break
		}
	}
	closeErr := file.Close()
	if saveErr == nil {
		saveErr = closeErr
	}
	if saveErr != nil {
		s.queueDeletion(fileDir, written)
		return "", fmt.Errorf("write upload %q: %w", name, saveErr)
	}
	s.mu.Lock()
	s.entries[handle] = &uploadRecord{path: path, displayName: name, size: written, expires: time.Now().Add(uploadLifetime)}
	s.mu.Unlock()
	s.refreshLease()
	return handle, nil
}

func sanitizeArchiveName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`:/?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	if name == "" || name == "." || name == ".." {
		return "archive.zip"
	}
	return name
}

func (s *uploadStore) Pin(handle, taskID, instance string) (string, string, bool) {
	s.mu.Lock()
	s.expireLocked(time.Now())
	e, ok := s.entries[handle]
	if !ok || e.instance != "" {
		s.mu.Unlock()
		return "", "", false
	}
	e.taskID = taskID
	e.instance = instance
	e.expires = time.Now().Add(uploadLifetime)
	s.mu.Unlock()
	s.refreshLease()
	return e.path, e.displayName, true
}

// Reserve atomically transfers all handles to one execution. Validation runs
// before ownership changes, so a partial request cannot steal an earlier pin.
func (s *uploadStore) Reserve(handles []string, taskID, executionID string) ([]string, bool) {
	s.mu.Lock()
	now := time.Now()
	s.expireLocked(now)
	seen := make(map[string]struct{}, len(handles))
	paths := make([]string, len(handles))
	for i, handle := range handles {
		if _, duplicate := seen[handle]; duplicate {
			s.mu.Unlock()
			return nil, false
		}
		seen[handle] = struct{}{}
		e, ok := s.entries[handle]
		if !ok || e.instance != "" {
			s.mu.Unlock()
			return nil, false
		}
		paths[i] = e.path
	}
	for _, handle := range handles {
		e := s.entries[handle]
		e.taskID, e.instance, e.expires = taskID, executionID, now.Add(uploadLifetime)
	}
	s.mu.Unlock()
	if len(handles) > 0 {
		s.refreshLease()
	}
	return paths, true
}

func (s *uploadStore) Unpin(instance string) {
	s.mu.Lock()
	for _, e := range s.entries {
		if e.instance == instance {
			e.instance = ""
			e.taskID = ""
			e.expires = time.Now().Add(uploadLifetime)
		}
	}
	s.mu.Unlock()
}

func (s *uploadStore) Release(instance string) {
	s.mu.Lock()
	for id, e := range s.entries {
		if e.instance == instance {
			s.removeLocked(id, e)
		}
	}
	s.mu.Unlock()
}

func (s *uploadStore) Discard(handle string) {
	s.mu.Lock()
	if e, ok := s.entries[handle]; ok && e.instance == "" {
		s.removeLocked(handle, e)
	}
	s.mu.Unlock()
}

func (s *uploadStore) expireLocked(now time.Time) {
	for id, e := range s.entries {
		if e.instance == "" && !now.Before(e.expires) {
			s.removeLocked(id, e)
		}
	}
}

func (s *uploadStore) removeLocked(id string, e *uploadRecord) {
	s.deletions = append(s.deletions, pendingUploadDeletion{dir: filepath.Dir(e.path), size: e.size})
	delete(s.entries, id)
	select {
	case s.cleanupWake <- struct{}{}:
	default:
	}
}

func (s *uploadStore) queueDeletion(dir string, size int64) {
	s.mu.Lock()
	s.deletions = append(s.deletions, pendingUploadDeletion{dir: dir, size: size})
	s.mu.Unlock()
	select {
	case s.cleanupWake <- struct{}{}:
	default:
	}
}

func (s *uploadStore) cleanupLoop() {
	defer close(s.cleanupDone)
	for {
		select {
		case <-s.cleanupStop:
			return
		case <-s.cleanupWake:
		}
		for {
			s.mu.Lock()
			if len(s.deletions) == 0 {
				s.mu.Unlock()
				break
			}
			deletion := s.deletions[0]
			s.deletions = s.deletions[1:]
			s.mu.Unlock()
			if err := os.RemoveAll(deletion.dir); err != nil {
				slog.Warn("remove expired archive upload", "path", deletion.dir, "error", err)
				s.mu.Lock()
				s.deletions = append(s.deletions, deletion)
				s.mu.Unlock()
				time.Sleep(time.Second)
				select {
				case s.cleanupWake <- struct{}{}:
				default:
				}
				break
			}
			s.mu.Lock()
			s.used -= deletion.size
			if s.used < 0 {
				s.used = 0
			}
			s.mu.Unlock()
		}
	}
}

func randomToken() (string, error) {
	var value [24]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}
