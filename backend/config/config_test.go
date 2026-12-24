package config

import (
	"bytes"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestWarnIncompatibleForgeInstallDefaultsAndPersists(t *testing.T) {
	settings := DefaultSettings()
	if !settings.WarnIncompatibleForgeInstall {
		t.Fatal("incompatible Forge install warning must be enabled by default")
	}

	settings.WarnIncompatibleForgeInstall = false
	settings.ForgeEndpoint = "https://forge.example/api/v0"
	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(settings); err != nil {
		t.Fatal(err)
	}
	var decoded AppSettings
	if _, err := toml.NewDecoder(&encoded).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.WarnIncompatibleForgeInstall {
		t.Fatal("disabled incompatible Forge install warning was not persisted")
	}
	if decoded.ForgeEndpoint != settings.ForgeEndpoint {
		t.Fatalf("Forge endpoint %q was not persisted", decoded.ForgeEndpoint)
	}
}

func TestCompileIgnoredFiles(t *testing.T) {
	match, err := CompileIgnoredFiles("README.md, LICENSE\r\nre:(?i)^notice(\\..*)?$\nre:^doc[0-9]{1,3}\\.txt$\nre:^Exact$")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"readme.MD", "license", "NOTICE", "notice.html", "doc1.txt", "doc123.txt", "Exact"} {
		if !match(name) {
			t.Errorf("should ignore %q", name)
		}
	}
	for _, name := range []string{"README.md.bak", "doc1234.txt", "DOC1.txt", "exact", "BepInEx/plugins/A/README.md", "nested/notice.html", "nested/doc1.txt"} {
		if match(name) {
			t.Errorf("must keep %q", name)
		}
	}
	empty, err := CompileIgnoredFiles("")
	if err != nil || empty("README.md") {
		t.Fatalf("empty list: %v", err)
	}
	mixed, err := CompileIgnoredFiles("README.md, bad/path, LICENSE\nre:[\nre:^doc[0-9]{1,3}\\.txt$\nre:")
	if err == nil || !strings.Contains(err.Error(), "Line 1:") || !strings.Contains(err.Error(), "Line 2:") || !strings.Contains(err.Error(), "Line 4:") {
		t.Fatalf("missing per-rule errors: %v", err)
	}
	for _, name := range []string{"README.MD", "LICENSE", "doc123.txt"} {
		if !mixed(name) {
			t.Fatalf("invalid rule disabled valid rule %q", name)
		}
	}
	if mixed("bad/path") || mixed("other.txt") || mixed("doc1234.txt") {
		t.Fatal("invalid rule matched unrelated files")
	}
	for _, invalid := range []string{"re:", "re:[", "doc/README.md", "a*", "README.md\nre:(?=a)"} {
		if err := ValidateIgnoredFiles(invalid); err == nil {
			t.Errorf("invalid entry accepted: %q", invalid)
		}
	}
}
