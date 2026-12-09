//go:build e2e && !server

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActivationSelectionRootPreflightRejectsUnsafeRoots(t *testing.T) {
	privateRoot := newPrivateE2ERoot(t, "activation-selection-private-")
	validators := []struct {
		name string
		call func(string) error
	}{
		{name: "parent", call: preflightActivationSelectionParent},
		{name: "child", call: func(root string) error { return validateActivationSelectionSandbox(root, "") }},
	}

	unprivateRoot := filepath.Join(filepath.Dir(privateRoot), "activation-selection-unprivate")
	if err := os.Mkdir(unprivateRoot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unprivateRoot, 0755); err != nil {
		t.Fatal(err)
	}
	for _, validator := range validators {
		if err := validator.call(unprivateRoot); err == nil || !strings.Contains(err.Error(), "permissions 0755") {
			t.Errorf("%s preflight for mode-0755 root = %v; want private-mode rejection", validator.name, err)
		}
	}

	symlinkRoot := filepath.Join(filepath.Dir(privateRoot), "activation-selection-root-link")
	if err := os.Symlink(privateRoot, symlinkRoot); err != nil {
		t.Fatal(err)
	}
	for _, validator := range validators {
		if err := validator.call(symlinkRoot); err == nil || !strings.Contains(err.Error(), "is a symlink") {
			t.Errorf("%s preflight for symlink root = %v; want symlink rejection", validator.name, err)
		}
	}
}

func TestActivationSelectionIntermediateSymlinkRootRejectedByParentAndChild(t *testing.T) {
	privateRoot := newPrivateE2ERoot(t, "activation-selection-intermediate-target-")
	intermediateLink := filepath.Join(filepath.Dir(privateRoot), "activation-selection-intermediate-link")
	if err := os.Symlink(privateRoot, intermediateLink); err != nil {
		t.Fatal(err)
	}
	rootThroughLink := filepath.Join(intermediateLink, "not-created")
	validators := []struct {
		name string
		call func(string) error
	}{
		{name: "parent", call: preflightActivationSelectionParent},
		{name: "child", call: func(root string) error { return validateActivationSelectionSandbox(root, "") }},
	}
	for _, validator := range validators {
		t.Run(validator.name, func(t *testing.T) {
			err := validator.call(rootThroughLink)
			if err == nil || !strings.Contains(err.Error(), "is a symlink") {
				t.Fatalf("activation root %q through intermediate symlink error = %v; want symlink-specific rejection", rootThroughLink, err)
			}
		})
	}
}

func TestActivationSelectionCompleteParentAndChildPreflight(t *testing.T) {
	root := newPrivateE2ERoot(t, "activation-selection-complete-")
	if err := preflightActivationSelectionParent(root); err != nil {
		t.Fatalf("fresh parent-owned activation sandbox preflight: %v", err)
	}
	nonce := "activation-selection-complete-validation-nonce"
	if err := os.WriteFile(filepath.Join(root, ".library-activation-selection-sandbox"), []byte(nonce), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "parent-sentinel.txt"), []byte(activationSelectionSentinel), 0600); err != nil {
		t.Fatal(err)
	}
	if err := createActivationSelectionEnvironment(root); err != nil {
		t.Fatal(err)
	}
	for _, entry := range activationSelectionEnvironment(root) {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("invalid isolated environment entry %q", entry)
		}
		t.Setenv(key, value)
	}
	previousDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previousDirectory); err != nil {
			t.Errorf("restore test working directory: %v", err)
		}
	})
	if err := validateActivationSelectionSandbox(root, nonce); err != nil {
		t.Fatalf("complete child activation sandbox validation: %v", err)
	}
	if err := validateActivationSelectionSandbox(root, nonce+"-wrong"); err == nil || !strings.Contains(err.Error(), "nonce") {
		t.Errorf("child validation with a mismatched nonce = %v; want nonce rejection", err)
	}
	t.Setenv("TMPDIR", filepath.Join(root, "wrong-tmp"))
	if err := validateActivationSelectionSandbox(root, nonce); err == nil || !strings.Contains(err.Error(), "TMPDIR") {
		t.Errorf("child validation with a non-isolated TMPDIR = %v; want environment rejection", err)
	}
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	resultPath := filepath.Join(root, activationSelectionResultFile)
	if err := os.WriteFile(resultPath, []byte("unexpected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateActivationSelectionSandbox(root, nonce); err == nil || !strings.Contains(err.Error(), "child result path must remain fresh") {
		t.Errorf("child validation with a preexisting result path = %v; want fresh-result rejection", err)
	}
}
