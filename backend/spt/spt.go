// Package spt discovers SPT installation paths and versions.
package spt

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/martes/modkeeper/backend/models"
)

// Rules are paths relative to a game root.
type Rules struct {
	ServerMods, ServerExe, ServerRegistry, ClientPlugins, ClientConfig, ClientExe string
}

const (
	windowsServerExe = "SPT.Server.exe"
	LinuxServerExe   = "SPT.Server.Linux"
)

func defaults(server, exe string) Rules {
	return Rules{
		ServerMods:     filepath.Join(server, "user", "mods"),
		ServerExe:      filepath.Join(server, exe),
		ServerRegistry: filepath.Join(server, "user", "sptRegistry", "registry.json"),
		ClientPlugins:  filepath.Join("BepInEx", "plugins"),
		ClientConfig:   filepath.Join("BepInEx", "config"),
		ClientExe:      "EscapeFromTarkov.exe",
	}
}

// Discover recognizes exactly the standard and SPT_Runtime server layouts.
func Discover(gameRoot string) (Rules, error) {
	standard := serverExecutable(filepath.Join(gameRoot, "SPT"))
	runtime := serverExecutable(filepath.Join(gameRoot, "SPT_Runtime"))
	if standard != "" && runtime != "" {
		return Rules{}, fail("ParseError", "Both SPT and SPT_Runtime contain a server; select an installation with only one server")
	}
	if runtime != "" {
		return defaults("SPT_Runtime", runtime), nil
	}
	if standard == "" {
		standard = windowsServerExe
	}
	return defaults("SPT", standard), nil
}

func serverExecutable(root string) string {
	for _, name := range []string{windowsServerExe, LinuxServerExe} {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil && info.Mode().IsRegular() {
			return name
		}
	}
	return ""
}

// fail keeps local call sites terse while emitting the shared wire contract.
func fail(code string, data any) error { return models.Fail(code, data) }

var versionRE = regexp.MustCompile(`(\d+\.\d+\.\d+)`)

func extract(s string) (string, error) {
	m := versionRE.FindStringSubmatch(s)
	if len(m) == 0 {
		return "", fail("ParseError", "Could not extract version number from: "+s)
	}
	return m[1], nil
}

// ReadVersion prefers server dependency metadata, falling back to registry only if absent.
func ReadVersion(gameRoot string) (string, error) {
	rules, err := Discover(gameRoot)
	if err != nil {
		return "", err
	}
	assembly := strings.TrimSuffix(filepath.Base(rules.ServerExe), ".exe")
	deps := filepath.Join(gameRoot, filepath.Dir(rules.ServerExe), assembly+".deps.json")
	content, err := os.ReadFile(deps)
	if err == nil {
		var doc struct {
			RuntimeTarget struct {
				Name string `json:"name"`
			} `json:"runtimeTarget"`
			Targets map[string]map[string]json.RawMessage `json:"targets"`
		}
		if json.Unmarshal(content, &doc) != nil {
			return "", fail("ParseError", "Failed to parse server dependencies")
		}
		if doc.RuntimeTarget.Name == "" {
			return "", fail("ParseError", "Server dependencies missing runtime target")
		}
		target, ok := doc.Targets[doc.RuntimeTarget.Name]
		if !ok {
			return "", fail("ParseError", "Server dependencies missing target data")
		}
		found := ""
		for key := range target {
			if name, ok := strings.CutPrefix(key, assembly+"/"); ok {
				if found != "" {
					return "", fail("ParseError", "Multiple server versions in dependencies")
				}
				found = name
			}
		}
		if found == "" {
			return "", fail("ParseError", "Server version missing from dependencies")
		}
		return extract(found)
	}
	if !os.IsNotExist(err) {
		return "", fail("IOError", "Failed to read "+deps+": "+err.Error())
	}
	content, err = os.ReadFile(filepath.Join(gameRoot, rules.ServerRegistry))
	if err != nil {
		return "", fail("IOError", "Failed to read registry file: "+err.Error())
	}
	var registry map[string]any
	if json.Unmarshal(content, &registry) != nil {
		return "", fail("ParseError", "Failed to parse registry JSON")
	}
	text, ok := registry["SPT_Version"].(string)
	if !ok {
		return "", fail("ParseError", "SPT_Version field not found in registry.json")
	}
	return extract(text)
}

// ValidateVersion accepts SPT 4.x and 5.0.x only.
func ValidateVersion(_ Rules, version string) error {
	parts := strings.Split(version, ".")
	if len(parts) < 3 {
		return fail("ParseError", "invalid semantic version")
	}
	major, e1 := strconv.Atoi(parts[0])
	minor, e2 := strconv.Atoi(parts[1])
	patch, e3 := strconv.Atoi(strings.SplitN(parts[2], "-", 2)[0])
	if e1 != nil || e2 != nil || e3 != nil {
		return fail("ParseError", "invalid semantic version")
	}
	canonical := fmt.Sprintf("%d.%d.%d", major, minor, patch)
	if major == 4 || major == 5 && minor == 0 {
		return nil
	}
	return fail("UnsupportedSPTVersion", canonical)
}

// MetadataDirs returns server roots that contain metadata, rejecting ambiguous roots.
func MetadataDirs(gameRoot string) []string {
	var dirs []string
	for _, name := range []string{"SPT", "SPT_Runtime"} {
		if serverExecutable(filepath.Join(gameRoot, name)) != "" {
			dirs = append(dirs, filepath.Join(gameRoot, name))
		}
	}
	return dirs
}

const (
	LegacyServerMods  = "SPT/user/mods"
	RuntimeServerMods = "SPT_Runtime/user/mods"
)

// PackageServerMods selects the source directory only. It never rewrites packages.
func PackageServerMods(root fs.FS, serverMods string) (string, error) {
	switch filepath.ToSlash(serverMods) {
	case LegacyServerMods, RuntimeServerMods:
	default:
		return serverMods, nil
	}
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		return "", err
	}
	legacy, runtime := false, false
	for _, entry := range entries {
		switch {
		case strings.EqualFold(entry.Name(), "SPT"):
			legacy = true
		case strings.EqualFold(entry.Name(), "SPT_Runtime"):
			if entry.Name() != "SPT_Runtime" || !entry.IsDir() {
				return "", fail("ParseError", "Mod package requires a directory named SPT_Runtime")
			}
			runtime = true
		}
	}
	if legacy && runtime {
		return "", fail("ParseError", "Mod package contains both SPT and SPT_Runtime folders")
	}
	if runtime {
		return RuntimeServerMods, nil
	}
	return LegacyServerMods, nil
}
