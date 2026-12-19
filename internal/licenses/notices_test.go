package licenses

import (
	"os"
	"strings"
	"testing"
)

func TestThirdPartyNoticeInventory(t *testing.T) {
	want := map[string]bool{
		"std":                                true,
		"github.com/BurntSushi/toml":         true,
		"github.com/andybalholm/brotli":      true,
		"github.com/bodgit/plumbing":         true,
		"github.com/bodgit/sevenzip":         true,
		"github.com/bodgit/windows":          true,
		"github.com/ebitengine/purego":       true,
		"github.com/egoist/mygo":             true,
		"github.com/go-text/typesetting":     true,
		"github.com/hashicorp/golang-lru/v2": true,
		"github.com/klauspost/compress":      true,
		"github.com/klauspost/cpuid/v2":      true,
		"github.com/pierrec/lz4/v4":          true,
		"github.com/spf13/afero":             true,
		"github.com/stangelandcl/ppmd":       true,
		"github.com/ulikunitz/xz":            true,
		"github.com/zeebo/blake3":            true,
		"go4.org":                            true,
		"golang.org/x/image":                 true,
		"golang.org/x/net":                   true,
		"golang.org/x/sys":                   true,
		"golang.org/x/text":                  true,
	}
	goMod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{}
	for line := range strings.SplitSeq(string(goMod), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && strings.HasPrefix(f[1], "v") {
			pins[f[0]] = f[1]
		}
	}
	names := map[string]bool{}
	for _, notice := range ThirdParty() {
		if notice.Name == "" || names[notice.Name] {
			t.Errorf("missing or duplicate notice title %q", notice.Name)
		}
		names[notice.Name] = true
		var module, version string
		for line := range strings.SplitSeq(notice.Text, "\n") {
			if strings.HasPrefix(line, "Module: ") {
				module = strings.TrimPrefix(line, "Module: ")
			}
			if strings.HasPrefix(line, "Version: ") {
				version = strings.TrimPrefix(line, "Version: ")
			}
		}
		if !want[module] {
			t.Errorf("duplicate or unexpected module %q in %q", module, notice.Name)
		}
		delete(want, module)
		if len(notice.Text) < 500 || !strings.Contains(notice.Text, "Source: https://") ||
			!strings.Contains(notice.Text, "\n--- ") || !strings.Contains(notice.Text, "License: ") {
			t.Errorf("incomplete notice for %q", module)
		}
		if module != "std" && (version == "" || pins[module] != version) {
			t.Errorf("%s notice version = %q; go.mod = %q", module, version, pins[module])
		}
		if module == "std" && version != "go1.27.4" {
			t.Errorf("Go distribution notice version = %q; release compiler = go1.27.4", version)
		}
		if module == "github.com/hashicorp/golang-lru/v2" &&
			!strings.Contains(notice.Text, "MPL-covered source for this executable: https://github.com/hashicorp/golang-lru/tree/"+version) {
			t.Error("missing matching MPL-covered source link")
		}
	}
	if len(want) != 0 {
		t.Errorf("missing notices: %v", want)
	}
}
