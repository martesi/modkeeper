// Package licenses provides the third-party notices shipped with ModKeeper.
package licenses

import (
	_ "embed"
	"strings"
)

// Notice is one readable license entry and its upstream provenance.
type Notice struct {
	Name string
	Text string
}

//go:embed notices.txt
var bundle string

const entrySeparator = "\n=== ModKeeper third-party notice ===\n"

// ThirdParty returns the complete bundled third-party notices for Windows and Linux.
func ThirdParty() []Notice {
	entries := strings.Split(bundle, entrySeparator)
	result := make([]Notice, 0, len(entries)-1)
	for _, entry := range entries[1:] {
		name, body, _ := strings.Cut(entry, "\n\n")
		result = append(result, Notice{Name: name, Text: strings.TrimRight(body, "\r\n")})
	}
	return result
}
