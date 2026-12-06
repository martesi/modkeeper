// Package i18n provides the English source-language message catalog.
package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// Catalog groups messages by the same feature namespaces as the former
// TypeScript catalog. Keys retain their full, domain-qualified message IDs.
type Catalog struct {
	Common       map[string]string `json:"common"`
	Error        map[string]string `json:"error"`
	Library      map[string]string `json:"library"`
	Registry     map[string]string `json:"registry"`
	Settings     map[string]string `json:"settings"`
	TaskHistory  map[string]string `json:"taskHistory"`
	TaskProgress map[string]string `json:"taskProgress"`
}

var placeholderPattern = regexp.MustCompile(`\{([A-Za-z][A-Za-z0-9_]*)\}`)
var sourceCatalog = newSourceCatalog()

// Default returns a usable copy of the shipped English (US) catalog.
func Default() *Catalog {
	return sourceCatalog.clone()
}

func newSourceCatalog() *Catalog {
	catalog := &Catalog{}
	for key, message := range englishMessages {
		catalog.group(key)[key] = message
	}
	return catalog
}

func (catalog *Catalog) clone() *Catalog {
	copy := &Catalog{}
	for key, message := range catalog.messages() {
		copy.group(key)[key] = message
	}
	return copy
}

// T returns the English message for key, replacing named placeholders with vars.
// A map binds values by placeholder name. Positional values remain supported
// and bind to the source message's unique placeholder order. Unknown keys
// remain readable as [key].
func T(key string, vars ...any) string {
	return sourceCatalog.T(key, vars...)
}

// T returns the message from this catalog or a readable [key] fallback.
func (catalog *Catalog) T(key string, vars ...any) string {
	message, ok := catalog.message(key)
	if !ok {
		return "[" + key + "]"
	}
	values := placeholderValues(key, vars)
	return placeholderPattern.ReplaceAllStringFunc(message, func(placeholder string) string {
		name := placeholderPattern.FindStringSubmatch(placeholder)[1]
		value, ok := values[name]
		if !ok {
			return placeholder
		}
		return formatValue(value)
	})
}

func placeholderValues(key string, args []any) map[string]any {
	values := make(map[string]any)
	var positional []any
	for _, arg := range args {
		switch named := arg.(type) {
		case map[string]any:
			for name, value := range named {
				values[name] = value
			}
		case map[string]string:
			for name, value := range named {
				values[name] = value
			}
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) == 0 {
		return values
	}
	message, ok := sourceCatalog.message(key)
	if !ok {
		return values
	}
	index := 0
	for _, match := range placeholderPattern.FindAllStringSubmatch(message, -1) {
		name := match[1]
		if _, alreadyBound := values[name]; alreadyBound {
			continue
		}
		if index == len(positional) {
			break
		}
		values[name] = positional[index]
		index++
	}
	return values
}

func formatValue(value any) string {
	if values, ok := value.([]string); ok {
		return strings.Join(values, ", ")
	}
	return fmt.Sprint(value)
}

// Load decodes a complete catalog. On any read, decode, or validation error,
// it returns the built-in English catalog together with the error.
func Load(reader io.Reader) (*Catalog, error) {
	if reader == nil {
		return Default(), errors.New("decode message catalog: no catalog reader")
	}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	var catalog Catalog
	if err := decoder.Decode(&catalog); err != nil {
		return Default(), fmt.Errorf("decode message catalog: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return Default(), fmt.Errorf("decode message catalog: %w", err)
	}
	if err := catalog.Validate(); err != nil {
		return Default(), err
	}
	return &catalog, nil
}

// Validate checks that a catalog has all required English keys and no
// malformed or blank message values.
func (catalog *Catalog) Validate() error {
	var problems []string
	for key := range englishMessages {
		message, ok := catalog.message(key)
		if !ok {
			problems = append(problems, "missing message "+key)
			continue
		}
		if strings.TrimSpace(message) == "" {
			problems = append(problems, "blank message "+key)
			continue
		}
		unmatched := placeholderPattern.ReplaceAllString(message, "")
		if strings.ContainsAny(unmatched, "{}") {
			problems = append(problems, "malformed placeholder in "+key)
		}
		if !samePlaceholderSet(message, englishMessages[key]) {
			problems = append(problems, "placeholder set differs from source in "+key)
		}
	}
	for _, group := range []map[string]string{catalog.Common, catalog.Error, catalog.Library, catalog.Registry, catalog.Settings, catalog.TaskHistory, catalog.TaskProgress} {
		for key := range group {
			if _, ok := englishMessages[key]; !ok {
				problems = append(problems, "unknown message "+key)
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	sort.Strings(problems)
	return fmt.Errorf("invalid message catalog: %s", strings.Join(problems, "; "))
}

func samePlaceholderSet(message, source string) bool {
	messageNames := placeholderNames(message)
	sourceNames := placeholderNames(source)
	if len(messageNames) != len(sourceNames) {
		return false
	}
	for name := range sourceNames {
		if _, ok := messageNames[name]; !ok {
			return false
		}
	}
	return true
}

func placeholderNames(message string) map[string]struct{} {
	names := make(map[string]struct{})
	for _, match := range placeholderPattern.FindAllStringSubmatch(message, -1) {
		names[match[1]] = struct{}{}
	}
	return names
}

func (catalog *Catalog) group(key string) map[string]string {
	var group *map[string]string
	switch {
	case strings.HasPrefix(key, "common."):
		group = &catalog.Common
	case strings.HasPrefix(key, "error."):
		group = &catalog.Error
	case strings.HasPrefix(key, "registry."):
		group = &catalog.Registry
	case strings.HasPrefix(key, "settings."):
		group = &catalog.Settings
	case strings.HasPrefix(key, "library.task.history.") || strings.HasPrefix(key, "library.sync."):
		group = &catalog.TaskHistory
	case strings.HasPrefix(key, "library.task.operation.") || strings.HasPrefix(key, "library.task.stage."):
		group = &catalog.TaskProgress
	default:
		group = &catalog.Library
	}
	if *group == nil {
		*group = make(map[string]string)
	}
	return *group
}

func (catalog *Catalog) message(key string) (string, bool) {
	for _, group := range []map[string]string{catalog.Common, catalog.Error, catalog.Library, catalog.Registry, catalog.Settings, catalog.TaskHistory, catalog.TaskProgress} {
		if message, ok := group[key]; ok {
			return message, true
		}
	}
	return "", false
}

func (catalog *Catalog) messages() map[string]string {
	messages := make(map[string]string, len(englishMessages))
	for _, group := range []map[string]string{catalog.Common, catalog.Error, catalog.Library, catalog.Registry, catalog.Settings, catalog.TaskHistory, catalog.TaskProgress} {
		for key, message := range group {
			messages[key] = message
		}
	}
	return messages
}
