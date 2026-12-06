package i18n

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var sourceFiles = []string{
	"common-text.ts",
	"error-text.ts",
	"library-text.ts",
	"registry-text.ts",
	"settings-text.ts",
	"task-history-text.ts",
	"task-progress-text.ts",
}

func TestCatalogContainsEverySourceKey(t *testing.T) {
	catalog := Default()
	keyPattern := regexp.MustCompile(`id:\s*'([^']+)'`)

	for _, name := range sourceFiles {
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range keyPattern.FindAllSubmatch(source, -1) {
				key := string(match[1])
				if _, ok := catalog.message(key); !ok {
					t.Errorf("source key %q is missing from the Go catalog", key)
				}
			}
		})
	}
}

func TestCatalogInterpolatesNamedPlaceholders(t *testing.T) {
	got := Default().T("error.modNotFound", "sample-mod")
	if got != "Mod not found: sample-mod" {
		t.Fatalf("T() = %q, want %q", got, "Mod not found: sample-mod")
	}

	got = Default().T("registry.toolbar.pageInfo", 2, 5)
	if got != "Page 2 of 5" {
		t.Fatalf("T() = %q, want %q", got, "Page 2 of 5")
	}

	got = Default().T("error.fileCollision", []string{"a.dll", "b.dll"})
	if got != "These files are claimed by more than one mod: a.dll, b.dll" {
		t.Fatalf("T() = %q, want comma-separated file names", got)
	}
}

func TestCatalogBindsPlaceholderValuesByName(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		message string
		args    map[string]any
		want    string
	}{
		{
			name:    "reordered",
			key:     "registry.toolbar.pageInfo",
			message: "Of {total}, page {current}",
			args:    map[string]any{"current": 2, "total": 5},
			want:    "Of 5, page 2",
		},
		{
			name:    "repeated",
			key:     "error.modNotFound",
			message: "{modId} was not found; {modId} is unavailable",
			args:    map[string]any{"modId": "sample-mod"},
			want:    "sample-mod was not found; sample-mod is unavailable",
		},
		{
			name:    "missing and unknown values",
			key:     "error.modNotFound",
			message: "Mod not found: {modId}",
			args:    map[string]any{"unused": "ignored"},
			want:    "Mod not found: {modId}",
		},
		{
			name:    "unknown placeholder",
			key:     "error.modNotFound",
			message: "Mod not found: {other}",
			args:    map[string]any{"modId": "sample-mod"},
			want:    "Mod not found: {other}",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			catalog := Default()
			catalog.group(test.key)[test.key] = test.message
			if got := catalog.T(test.key, test.args); got != test.want {
				t.Fatalf("T() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLoadFallsBackWhenPlaceholderSetDiffersFromSource(t *testing.T) {
	tests := []struct {
		name       string
		key        string
		message    string
		wantError  bool
		wantOutput string
	}{
		{
			name:       "reordered required placeholders are valid",
			key:        "registry.toolbar.pageInfo",
			message:    "Of {total}, page {current}",
			wantOutput: "Of 5, page 2",
		},
		{
			name:       "missing required placeholder falls back",
			key:        "error.modNotFound",
			message:    "Mod not found",
			wantError:  true,
			wantOutput: "Mod not found: sample-mod",
		},
		{
			name:       "unknown placeholder falls back",
			key:        "error.modNotFound",
			message:    "Mod not found: {other}",
			wantError:  true,
			wantOutput: "Mod not found: sample-mod",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, err := json.Marshal(Default())
			if err != nil {
				t.Fatal(err)
			}
			var catalogJSON map[string]map[string]string
			if err := json.Unmarshal(data, &catalogJSON); err != nil {
				t.Fatal(err)
			}
			group := "error"
			args := map[string]any{"modId": "sample-mod"}
			if test.key == "registry.toolbar.pageInfo" {
				group = "registry"
				args = map[string]any{"current": 2, "total": 5}
			}
			catalogJSON[group][test.key] = test.message
			data, err = json.Marshal(catalogJSON)
			if err != nil {
				t.Fatal(err)
			}

			catalog, err := Load(strings.NewReader(string(data)))
			if (err != nil) != test.wantError {
				t.Fatalf("Load() error = %v, want error %v", err, test.wantError)
			}
			if got := catalog.T(test.key, args); got != test.wantOutput {
				t.Fatalf("catalog T() = %q, want %q", got, test.wantOutput)
			}
		})
	}
}

func TestUnknownKeyReturnsReadableFallback(t *testing.T) {
	if got := Default().T("missing.key"); got != "[missing.key]" {
		t.Fatalf("T() = %q, want readable key fallback", got)
	}
}

func TestInvalidCatalogLoadFallsBackToUsableEnglishCatalog(t *testing.T) {
	for name, input := range map[string]struct {
		reader interface{ Read([]byte) (int, error) }
	}{
		"malformed JSON":  {reader: strings.NewReader("not JSON")},
		"invalid catalog": {reader: strings.NewReader(`{"common":{"common.nav.home":""}}`)},
		"read failure":    {reader: errorReader{}},
	} {
		t.Run(name, func(t *testing.T) {
			catalog, err := Load(input.reader)
			if err == nil {
				t.Fatal("Load() error = nil, want catalog load error")
			}
			if got := catalog.T("common.nav.home"); got != "Home" {
				t.Fatalf("fallback catalog T() = %q, want %q", got, "Home")
			}
		})
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestMessagesDoNotDependOnReactOrWailsRuntime(t *testing.T) {
	catalog := Default()
	for key, message := range catalog.messages() {
		for _, forbidden := range []string{"React", "Wails", "window.", "document."} {
			if strings.Contains(message, forbidden) {
				t.Errorf("message %q contains runtime-specific text %q", key, forbidden)
			}
		}
	}
}

func TestTaskOutcomeMessagesAreSafeAndActionable(t *testing.T) {
	catalog := Default()
	for key, want := range map[string]string{
		"library.task.history.status.unknown": "Outcome unknown",
		"library.status.taskOutcomeUnknown":   "The operation may still be running. Refresh the workspace before trying again.",
	} {
		if got := catalog.T(key); got != want {
			t.Errorf("T(%q) = %q, want %q", key, got, want)
		}
	}
}
