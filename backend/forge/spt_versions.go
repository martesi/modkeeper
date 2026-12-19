package forge

import (
	"context"
	"strconv"
	"strings"
)

// SPTVersions returns the Forge catalogue in descending version order.
func (s *Service) SPTVersions(ctx context.Context) ([]string, error) {
	type release struct {
		Version string `json:"version"`
	}
	endpoint := s.endpoint()
	versions := []string{}
	seen := map[string]bool{}
	for p := 1; p <= 20; p++ {
		raw, _, err := s.getAt(ctx, endpoint, "spt/versions", map[string]string{
			"fields": "version", "sort": "-version", "page": strconv.Itoa(p), "per_page": "50",
		}, false)
		if err != nil {
			return nil, err
		}
		records, pagination, err := page[release](raw)
		if err != nil {
			return nil, err
		}
		for _, entry := range records {
			if version := strings.TrimSpace(entry.Version); version != "" && !seen[version] {
				seen[version] = true
				versions = append(versions, version)
			}
		}
		last := pagination["lastPage"].(*uint64)
		if last == nil || uint64(p) >= *last || len(records) == 0 {
			break
		}
	}
	return versions, nil
}
