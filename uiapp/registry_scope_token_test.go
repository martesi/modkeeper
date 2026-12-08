package uiapp

import "testing"

func TestRegistrySearchScopeTokenBindsScopeAndCategoryBounds(t *testing.T) {
	key := [32]byte{1, 2, 3, 4}
	modsLast, addonsLast := uint32(3), uint32(1)
	scope := forgeSearchScope{
		serverEpoch: "epoch-a", libraryID: "library-a", sptVersion: "4.0.11", endpoint: "http://127.0.0.1:12345/api/v0",
	}
	claims := registrySearchScopeTokenClaims{
		ServerEpoch: scope.serverEpoch, ScopeGeneration: 7, Query: "search term",
		LibraryID: scope.libraryID, SPTVersion: scope.sptVersion, Endpoint: scope.endpoint,
		PerPage: 20, ModsLastPage: &modsLast, AddonsLastPage: &addonsLast,
	}
	token, err := encodeRegistrySearchScopeToken(key, claims)
	if err != nil {
		t.Fatal(err)
	}
	decoded, ok := decodeRegistrySearchScopeToken(key, token)
	if !ok || !decoded.matches(scope, "search term", 20, 7) {
		t.Fatalf("scope token did not round-trip its claims: decoded=%+v valid=%v", decoded, ok)
	}
	if !decoded.acceptsPages(2, 1) {
		t.Fatal("token rejected the exact exhausted add-on bound")
	}
	if decoded.acceptsPages(2, 2) {
		t.Fatal("token accepted a skipped add-on page that does not match its bound")
	}
	if decoded.acceptsPages(4, 1) {
		t.Fatal("token accepted a request beyond the known mod bound")
	}
	if decoded.matches(scope, "different query", 20, 7) || decoded.matches(scope, "search term", 10, 7) || decoded.matches(scope, "search term", 20, 8) {
		t.Fatal("token matched a different query, page size, or scope generation")
	}

	tamperedByte := byte('A')
	if token[3] == tamperedByte {
		tamperedByte = 'B'
	}
	tampered := token[:3] + string(tamperedByte) + token[4:]
	if _, ok := decodeRegistrySearchScopeToken(key, tampered); ok {
		t.Fatal("tampered token passed signature validation")
	}
}

func TestRegistrySearchScopeTokenDoesNotAuthorizeSkippingUnknownBounds(t *testing.T) {
	claims := registrySearchScopeTokenClaims{}
	if claims.acceptsPages(2, 1) {
		t.Fatal("missing pagination bounds authorized an exhausted-category skip")
	}
	if !claims.acceptsPages(2, 2) {
		t.Fatal("unknown bounds should allow a request for both categories")
	}
}
