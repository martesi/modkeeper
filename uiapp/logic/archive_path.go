package logic

import "strings"

// ArchiveBasename returns a final path component for either platform separator.
func ArchiveBasename(path string) string {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) == 0 {
		return path
	}
	return parts[len(parts)-1]
}
