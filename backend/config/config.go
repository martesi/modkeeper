// Package config defines the persisted, app-wide settings and library registry.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

type AppConfig struct {
	KnownLibraries []KnownLibrary `toml:"knownLibraries"`
	AppState       AppState       `toml:"appState"`
	Settings       AppSettings    `toml:"settings"`
}

type KnownLibrary struct {
	ID          string `toml:"id"`
	LibraryRoot string `toml:"libraryRoot"`
}

type AppState struct {
	ActiveLibraryID *string `toml:"activeLibraryId"`
}

type AppSettings struct {
	Theme                        ThemeMode      `toml:"theme" json:"theme"`
	AccentColor                  string         `toml:"accentColor" json:"accentColor"`
	WindowBackdrop               WindowBackdrop `toml:"windowBackdrop,omitempty" json:"windowBackdrop,omitempty"`
	Language                     string         `toml:"language" json:"language"`
	EnableModsOnInstall          bool           `toml:"enableModsOnInstall" json:"enableModsOnInstall"`
	WarnIncompatibleForgeInstall bool           `toml:"warnIncompatibleForgeInstall" json:"warnIncompatibleForgeInstall"`
	IgnoredFiles                 string         `toml:"ignoredFiles" json:"ignoredFiles"`
	ForgeEndpoint                string         `toml:"forgeEndpoint" json:"forgeEndpoint"`
}

type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// WindowBackdrop is a user preference, not a report of current OS support.
// Older settings without this field and unknown values display as solid.
type WindowBackdrop string

const (
	BackdropOff     WindowBackdrop = "off"
	BackdropMica    WindowBackdrop = "mica"
	BackdropMicaAlt WindowBackdrop = "mica-alt"
	BackdropAcrylic WindowBackdrop = "acrylic"
)

// AppearancePatch changes only nonempty fields.
type AppearancePatch struct {
	WindowBackdrop WindowBackdrop `json:"windowBackdrop,omitempty"`
	Theme          ThemeMode      `json:"theme,omitempty"`
	AccentColor    string         `json:"accentColor,omitempty"`
}

func (p AppearancePatch) Apply(settings *AppSettings) {
	if p.WindowBackdrop != "" {
		settings.WindowBackdrop = p.WindowBackdrop
	}
	if p.Theme != "" {
		settings.Theme = p.Theme
	}
	if p.AccentColor != "" {
		settings.AccentColor = p.AccentColor
	}
}

// IgnoredFiles accepts case-insensitive literal package-root filenames and
// re: patterns, one per line. Literal lines also accept comma-separated names.
const DefaultIgnoredFiles = "README\nREADME.md\nREADME.txt\nLICENSE\nLICENSE.md\nLICENSE.txt"

func ValidateIgnoredFiles(value string) error {
	_, err := CompileIgnoredFiles(value)
	return err
}

// CompileIgnoredFiles returns the valid entries and errors for any skipped entries.
func CompileIgnoredFiles(value string) (func(string) bool, error) {
	var names []string
	var patterns []*regexp.Regexp
	var invalid []error
	for i, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if pattern, ok := strings.CutPrefix(line, "re:"); ok {
			if pattern == "" {
				invalid = append(invalid, fmt.Errorf("Line %d: empty regular expression", i+1))
				continue
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				invalid = append(invalid, fmt.Errorf("Line %d: %w", i+1, err))
				continue
			}
			patterns = append(patterns, re)
			continue
		}
		for _, name := range strings.Split(line, ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if name == "." || name == ".." || strings.ContainsAny(name, "/\\:*?\x00\r\n") {
				invalid = append(invalid, fmt.Errorf("Line %d: expected a package-root filename: %q", i+1, name))
				continue
			}
			names = append(names, name)
		}
	}
	return func(name string) bool {
		if strings.Contains(name, "/") {
			return false
		}
		for _, literal := range names {
			if strings.EqualFold(literal, name) {
				return true
			}
		}
		for _, pattern := range patterns {
			if pattern.MatchString(name) {
				return true
			}
		}
		return false
	}, errors.Join(invalid...)
}

func DefaultSettings() AppSettings {
	return AppSettings{IgnoredFiles: DefaultIgnoredFiles, Theme: ThemeSystem, AccentColor: "default", Language: "en-US", EnableModsOnInstall: true, WarnIncompatibleForgeInstall: true}
}

func Default() AppConfig {
	return AppConfig{KnownLibraries: []KnownLibrary{}, Settings: DefaultSettings()}
}

func (c *AppConfig) Normalize() {
	if c.KnownLibraries == nil {
		c.KnownLibraries = []KnownLibrary{}
	}
	defaults := DefaultSettings()
	if c.Settings.Theme == "" {
		c.Settings.Theme = defaults.Theme
	}
	if c.Settings.AccentColor == "" {
		c.Settings.AccentColor = defaults.AccentColor
	}
	if c.Settings.Language == "" || c.Settings.Language == "en" {
		c.Settings.Language = defaults.Language
	}
}

func (c *AppConfig) FindLibrary(id string) *KnownLibrary {
	for i := range c.KnownLibraries {
		if c.KnownLibraries[i].ID == id {
			return &c.KnownLibraries[i]
		}
	}
	return nil
}

func (c *AppConfig) FindLibraryByHandle(handle string) *KnownLibrary {
	if v := c.FindLibrary(handle); v != nil {
		return v
	}
	for i := range c.KnownLibraries {
		if filepath.Clean(c.KnownLibraries[i].LibraryRoot) == filepath.Clean(handle) {
			return &c.KnownLibraries[i]
		}
	}
	return nil
}

func (c *AppConfig) UpsertLibrary(v KnownLibrary) {
	c.RemoveLibrary(v.ID)
	c.KnownLibraries = append(c.KnownLibraries, v)
}

func (c *AppConfig) RemoveLibrary(id string) {
	out := c.KnownLibraries[:0]
	for _, v := range c.KnownLibraries {
		if v.ID != id {
			out = append(out, v)
		}
	}
	c.KnownLibraries = out
	if c.AppState.ActiveLibraryID != nil && *c.AppState.ActiveLibraryID == id {
		c.AppState.ActiveLibraryID = nil
	}
}

func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	// UUID v4 layout.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b)
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
