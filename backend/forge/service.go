package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
)

// Service requires a live-library resolver; an empty SPT version is valid if
// the resolver returns it. No library is represented by NoActiveLibrary.
type Service struct {
	Client        *Client
	BaseURL       string
	Endpoint      func() string
	ActiveVersion func() (string, error)
	Hooks         InstallHooks
	attemptMu     sync.Mutex
	attempts      map[string]*downloadAttempt
}

type downloadAttempt struct {
	fingerprint string
	input       ForgeDownloadVersionInput
	endpoint    string
	done        chan struct{}
	result      json.RawMessage
	err         error
}

func NewService(client *Client, activeVersion func() (string, error)) *Service {
	if client == nil {
		client = NewClient()
	}
	return &Service{Client: client, BaseURL: APIBase, ActiveVersion: activeVersion}
}

// EffectiveEndpoint identifies a provider from a saved setting or endpoint
// snapshot. Blank selects the public API; getAt treats trailing slashes alike.
func EffectiveEndpoint(value string) string {
	if endpoint := strings.TrimRight(strings.TrimSpace(value), "/"); endpoint != "" {
		return endpoint
	}
	return APIBase
}

func (s *Service) endpoint() string {
	baseURL := s.BaseURL
	if s.Endpoint != nil {
		if configured := strings.TrimSpace(s.Endpoint()); configured != "" {
			baseURL = configured
		}
	}
	if strings.TrimSpace(baseURL) == "" {
		return APIBase
	}
	return baseURL
}
func (s *Service) active() (string, error) {
	if s.ActiveVersion == nil {
		return "", &Error{Code: "NoActiveLibrary"}
	}
	return s.ActiveVersion()
}
func (s *Service) getAt(ctx context.Context, endpoint, path string, params map[string]string, refresh bool) (json.RawMessage, bool, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/") + "/" + path)
	if err != nil {
		return nil, false, fail("ParseError", "Invalid Forge API URL: "+err.Error())
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	if refresh {
		body, err := s.Client.refreshJSON(ctx, u.String())
		return body, false, err
	}
	return s.Client.cachedJSON(ctx, u.String())
}
func searchParams(kind, query string, page, perPage int, version string) map[string]string {
	p := map[string]string{"page": fmt.Sprint(max(1, page)), "per_page": fmt.Sprint(min(50, max(1, perPage)))}
	if kind == "mod" {
		p["include"] = "versions"
		if version != "" {
			p["filter[spt_version]"] = version
		}
	} else {
		p["include"] = "mod"
	}
	if query = strings.TrimSpace(query); query != "" {
		p["query"] = query
	}
	return p
}

// Search returns the ForgeSearchResponse wire object. Each page carries its own
// stale flag in the single response value.
func (s *Service) Search(query string, modPage, addonPage, perPage int) (json.RawMessage, error) {
	return s.SearchContext(context.Background(), query, modPage, addonPage, perPage)
}

// SearchContext runs the Registry read and quota wait under ctx.
func (s *Service) SearchContext(ctx context.Context, query string, modPage, addonPage, perPage int) (json.RawMessage, error) {
	return s.search(ctx, query, modPage, addonPage, perPage, nil, false)
}

// RefreshSearchFirstPage revalidates both category bounds without a cache fallback.
func (s *Service) RefreshSearchFirstPage(query string, perPage int) (json.RawMessage, error) {
	return s.RefreshSearchFirstPageContext(context.Background(), query, perPage)
}

// RefreshSearchFirstPageContext revalidates page one under ctx without cached fallback.
func (s *Service) RefreshSearchFirstPageContext(ctx context.Context, query string, perPage int) (json.RawMessage, error) {
	return s.search(ctx, query, 1, 1, perPage, nil, true)
}

// SearchAtVersionContext uses browseVersion for the mod filter, not for installation.
func (s *Service) SearchAtVersionContext(ctx context.Context, query string, modPage, addonPage, perPage int, browseVersion string, refresh bool) (json.RawMessage, error) {
	return s.search(ctx, query, modPage, addonPage, perPage, &browseVersion, refresh)
}

func (s *Service) search(ctx context.Context, query string, modPage, addonPage, perPage int, browseVersion *string, refresh bool) (json.RawMessage, error) {
	version, err := s.active()
	if err != nil {
		return nil, err
	}
	// Mod and add-on pages form one response. Resolve the dynamic endpoint once
	// so a settings change cannot combine results from different Forge origins.
	endpoint := s.endpoint()
	result := object{"sptVersion": version}
	if browseVersion != nil {
		version = *browseVersion
	}
	for _, item := range []struct {
		kind string
		page int
	}{{"mod", modPage}, {"addon", addonPage}} {
		body, old, err := s.getAt(ctx, endpoint, item.kind+"s", searchParams(item.kind, query, item.page, perPage, version), refresh)
		if err != nil {
			return nil, err
		}
		records, meta, err := page[apiRecord](body)
		if err != nil {
			return nil, err
		}
		items := []object{}
		for _, r := range records {
			o, err := r.convert(item.kind, false, old)
			if err != nil {
				return nil, err
			}
			if constraints := r.sptConstraints(); len(constraints) > 0 {
				o["sptConstraints"] = constraints
			}
			items = append(items, o)
		}
		result[item.kind+"s"] = object{"items": items, "pagination": meta, "stale": old}
	}
	return json.Marshal(result)
}
func (s *Service) detail(ctx context.Context, endpoint, kind string, id uint64, refresh bool) (object, bool, error) {
	params := map[string]string{}
	if kind == "addon" {
		params["include"] = "mod"
	}
	body, stale, err := s.getAt(ctx, endpoint, fmt.Sprintf("%s/%d", kind, id), params, refresh)
	if err != nil {
		return nil, false, err
	}
	r, err := record(body)
	if err != nil {
		return nil, false, err
	}
	o, err := r.convert(kind, true, stale)
	if err != nil {
		return nil, false, err
	}
	p := r.parent()
	if kind == "addon" && (r.Detached == nil || !*r.Detached) && p != nil && (p["guid"] == "" || p["name"] == "") {
		parent, old, err := s.detail(ctx, endpoint, "mod", p["id"].(uint64), refresh)
		if err != nil {
			return nil, false, err
		}
		o["parent"] = object{"id": p["id"], "guid": parent["guid"], "name": parent["name"], "detailUrl": parent["detailUrl"]}
		stale = stale || old
		o["stale"] = stale
	}
	return o, stale, nil
}

// Detail returns one ForgeDetail wire object with the stale flag embedded.
func (s *Service) Detail(kind string, id uint32) (json.RawMessage, error) {
	return s.DetailContext(context.Background(), kind, id)
}

// DetailContext reads item and parent metadata under ctx.
func (s *Service) DetailContext(ctx context.Context, kind string, id uint32) (json.RawMessage, error) {
	if err := validKind(kind); err != nil {
		return nil, err
	}
	if _, err := s.active(); err != nil {
		return nil, err
	}
	o, _, err := s.detail(ctx, s.endpoint(), kind, uint64(id), false)
	if err != nil {
		return nil, err
	}
	return json.Marshal(o)
}
func (s *Service) versions(ctx context.Context, endpoint, kind string, id uint64, p int, version string, refresh bool) (object, bool, error) {
	body, stale, err := s.getAt(ctx, endpoint, fmt.Sprintf("%s/%d/versions", kind, id), map[string]string{"page": fmt.Sprint(max(1, p)), "per_page": "50", "filter[spt_version]": version, "include": "dependencies"}, refresh)
	if err != nil {
		return nil, false, err
	}
	records, meta, err := page[apiVersion](body)
	if err != nil {
		return nil, false, err
	}
	items := []object{}
	for _, r := range records {
		o, err := r.convert(kind, id)
		if err != nil {
			return nil, false, err
		}
		items = append(items, o)
	}
	return object{"kind": kind, "itemId": id, "versions": items, "pagination": meta, "sptVersionFiltered": true, "stale": stale}, stale, nil
}

// Versions returns one ForgeVersionsPage wire object with the requested page
// and the stale flag embedded.
func (s *Service) Versions(kind string, id uint32, p int) (json.RawMessage, error) {
	return s.VersionsContext(context.Background(), kind, id, p)
}

// VersionsContext reads the requested mod or add-on version page under ctx.
func (s *Service) VersionsContext(ctx context.Context, kind string, id uint32, p int) (json.RawMessage, error) {
	if err := validKind(kind); err != nil {
		return nil, err
	}
	version, err := s.active()
	if err != nil {
		return nil, err
	}
	o, _, err := s.versions(ctx, s.endpoint(), kind, uint64(id), p, version, false)
	if err != nil {
		return nil, err
	}
	return json.Marshal(o)
}
func (s *Service) findVersion(ctx context.Context, endpoint, kind string, id, versionID uint64, spt string, refresh bool) (object, bool, error) {
	last := 1
	for p := 1; p <= last; p++ {
		o, stale, err := s.versions(ctx, endpoint, kind, id, p, spt, refresh)
		if err != nil {
			return nil, false, err
		}
		for _, v := range o["versions"].([]object) {
			if v["id"] == versionID {
				return v, stale, nil
			}
		}
		if p == 1 {
			if n := o["pagination"].(object)["lastPage"].(*uint64); n != nil {
				last = int(min(*n, 100))
			}
		}
	}
	return nil, false, fail("ParseError", fmt.Sprintf("Forge version %d was not found among versions compatible with SPT %s", versionID, spt))
}
