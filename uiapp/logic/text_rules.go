package logic

import "strings"

// PathInputMode controls separators and archive validation for typed paths.
type PathInputMode string

const (
	PathInputSingle   PathInputMode = "single"
	PathInputArchives PathInputMode = "archives"
)

// ParsedPathInput separates accepted values from rejected archive paths.
type ParsedPathInput struct {
	Values   []string
	Rejected []string
}

// ParsePathInput trims and de-duplicates paths, then validates archive extensions when requested.
func ParsePathInput(value string, mode PathInputMode) ParsedPathInput {
	separator := func(r rune) bool { return r == '\n' || (mode == PathInputArchives && r == ',') }
	raw := strings.FieldsFunc(value, separator)
	unique := []string{}
	seen := map[string]bool{}
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			unique = append(unique, p)
			seen[p] = true
		}
	}
	if mode == PathInputSingle {
		if len(unique) > 1 {
			unique = unique[:1]
		}
		return ParsedPathInput{Values: unique, Rejected: []string{}}
	}
	return SplitArchivePaths(unique)
}

// SupportedArchiveExtensions are the archive suffixes accepted by the import surface.
var SupportedArchiveExtensions = []string{"zip", "7z"}

// SupportedArchiveExtension returns the lowercase supported final suffix.
func SupportedArchiveExtension(path string) (string, bool) {
	filename := path
	if i := strings.LastIndexAny(path, "/\\"); i >= 0 {
		filename = path[i+1:]
	}
	if filename == "" || (strings.HasPrefix(filename, ".") && !strings.Contains(filename[1:], ".")) {
		return "", false
	}
	i := strings.LastIndex(filename, ".")
	if i < 0 {
		return "", false
	}
	ext := strings.ToLower(filename[i+1:])
	for _, candidate := range SupportedArchiveExtensions {
		if ext == candidate {
			return ext, true
		}
	}
	return "", false
}

// IsSupportedArchivePath reports whether a path ends with a supported extension.
func IsSupportedArchivePath(path string) bool { _, ok := SupportedArchiveExtension(path); return ok }

// StripSupportedArchiveExtension removes only a supported final extension.
func StripSupportedArchiveExtension(path string) string {
	ext, ok := SupportedArchiveExtension(path)
	if !ok {
		return path
	}
	return path[:len(path)-len(ext)-1]
}

// SplitArchivePaths preserves order while separating supported paths from rejected paths.
func SplitArchivePaths(paths []string) ParsedPathInput {
	out := ParsedPathInput{Values: []string{}, Rejected: []string{}}
	for _, p := range paths {
		if IsSupportedArchivePath(p) {
			out.Values = append(out.Values, p)
		} else {
			out.Rejected = append(out.Rejected, p)
		}
	}
	return out
}

// PickerRejectionMessage returns the caller's display copy only for a rejected picker action.
// Toast rendering and developer logging are runtime UI concerns and are intentionally omitted.
func PickerRejectionMessage(message string, rejected bool) string {
	if rejected {
		return message
	}
	return ""
}
