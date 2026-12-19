package uiapp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"

	"github.com/martes/modkeeper/backend/models"
)

const registrySearchScopeTokenVersion = 1

type registrySearchScopeTokenClaims struct {
	Version         int     `json:"v"`
	ServerEpoch     string  `json:"e"`
	ScopeGeneration uint64  `json:"g"`
	Query           string  `json:"q"`
	LibraryID       string  `json:"l"`
	SPTVersion      string  `json:"s"`
	BrowseVersion   string  `json:"b,omitempty"`
	Endpoint        string  `json:"u"`
	PerPage         uint32  `json:"n"`
	AdmissionOnly   bool    `json:"p,omitempty"`
	ModsLastPage    *uint32 `json:"m,omitempty"`
	AddonsLastPage  *uint32 `json:"a,omitempty"`
}

type registrySearchScopeTokenAuthority struct {
	mu         sync.Mutex
	key        [32]byte
	keyReady   bool
	keyErr     error
	generation uint64
}

func (a *registrySearchScopeTokenAuthority) snapshot() ([32]byte, uint64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.keyReady && a.keyErr == nil {
		_, a.keyErr = rand.Read(a.key[:])
		a.keyReady = a.keyErr == nil
	}
	if a.generation == 0 {
		a.generation = 1
	}
	return a.key, a.generation, a.keyErr
}

func (a *registrySearchScopeTokenAuthority) currentGeneration() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.generation == 0 {
		a.generation = 1
	}
	return a.generation
}

func (a *registrySearchScopeTokenAuthority) invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.generation == 0 {
		a.generation = 1
	}
	a.generation++
}

func encodeRegistrySearchScopeToken(key [32]byte, claims registrySearchScopeTokenClaims) (string, error) {
	claims.Version = registrySearchScopeTokenVersion
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "v1." + encoded + "." + signature, nil
}

func decodeRegistrySearchScopeToken(key [32]byte, token string) (registrySearchScopeTokenClaims, bool) {
	var claims registrySearchScopeTokenClaims
	if token == "" || len(token) > 8192 {
		return claims, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return claims, false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return claims, false
	}
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write([]byte(parts[1]))
	if !hmac.Equal(signature, mac.Sum(nil)) {
		return claims, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(payload, &claims) != nil || claims.Version != registrySearchScopeTokenVersion {
		return registrySearchScopeTokenClaims{}, false
	}
	return claims, true
}

func (claims registrySearchScopeTokenClaims) matches(scope forgeSearchScope, query string, perPage uint32, generation uint64) bool {
	return !claims.AdmissionOnly && claims.matchesScope(scope, generation) && claims.Query == query && claims.PerPage == perPage
}

func (claims registrySearchScopeTokenClaims) matchesScope(scope forgeSearchScope, generation uint64) bool {
	return claims.ServerEpoch == scope.serverEpoch && claims.ScopeGeneration == generation &&
		claims.LibraryID == scope.libraryID && claims.SPTVersion == scope.sptVersion && claims.Endpoint == scope.endpoint
}

func registrySearchScopeAdmissionClaimsFor(scope forgeSearchScope, generation uint64) registrySearchScopeTokenClaims {
	return registrySearchScopeTokenClaims{
		ServerEpoch: scope.serverEpoch, ScopeGeneration: generation,
		LibraryID: scope.libraryID, SPTVersion: scope.sptVersion, Endpoint: scope.endpoint,
		AdmissionOnly: true,
	}
}

// acceptsPages checks that a client skips a category only at the exact
// exhausted bound carried by this signed token. It also rejects a request
// beyond a bound the client previously received, so the server can refresh
// page 1 before it trusts stale pagination state.
func (claims registrySearchScopeTokenClaims) acceptsPages(modPage, addonPage uint32) bool {
	if claims.AdmissionOnly {
		return modPage == 1 && addonPage == 1
	}
	sharedPage := max(modPage, addonPage)
	return acceptsRegistrySearchCategoryPage(modPage, sharedPage, claims.ModsLastPage) &&
		acceptsRegistrySearchCategoryPage(addonPage, sharedPage, claims.AddonsLastPage)
}

func acceptsRegistrySearchCategoryPage(categoryPage, sharedPage uint32, lastPage *uint32) bool {
	last, known := knownRegistryTokenLastPage(lastPage)
	if known && categoryPage > last {
		return false
	}
	if categoryPage < sharedPage {
		return known && categoryPage == last
	}
	return true
}

func knownRegistryTokenLastPage(lastPage *uint32) (uint32, bool) {
	if lastPage == nil || *lastPage == 0 {
		return 0, false
	}
	return *lastPage, true
}

func registrySearchScopeTokenClaimsFor(scope forgeSearchScope, query string, perPage uint32, generation uint64, response *models.ForgeSearchResponse) registrySearchScopeTokenClaims {
	claims := registrySearchScopeTokenClaims{
		ServerEpoch: scope.serverEpoch, ScopeGeneration: generation, Query: query,
		LibraryID: scope.libraryID, SPTVersion: scope.sptVersion, Endpoint: scope.endpoint,
		PerPage: perPage,
	}
	if response == nil {
		return claims
	}
	claims.ModsLastPage = clonePage(response.Mods.Pagination.LastPage)
	claims.AddonsLastPage = clonePage(response.Addons.Pagination.LastPage)
	return claims
}

func clonePage(value *uint32) *uint32 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
