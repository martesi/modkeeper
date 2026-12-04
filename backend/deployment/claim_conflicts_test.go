package deployment

import (
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestClaimConflictsWindowsDirectoryPrefixes(t *testing.T) {
	tests := []struct {
		name       string
		claims     []sourceClaim
		wantMods   int
		wantOpPath string
	}{
		{
			name: "same mod case alias",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Case/a", Target: "Case/a"},
				{ModID: "one", Relative: "case/b", Target: "case/b"},
			},
			wantOpPath: "Case",
		},
		{
			name: "cross mod case alias",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Case/a", Target: "Case/a"},
				{ModID: "two", Relative: "case/b", Target: "case/b"},
			},
			wantMods: 2,
		},
		{
			name: "mixed same and cross mod bucket",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Case/a", Target: "Case/a"},
				{ModID: "one", Relative: "case/b", Target: "case/b"},
				{ModID: "two", Relative: "case/c", Target: "case/c"},
			},
			wantMods:   2,
			wantOpPath: "Case",
		},
		{
			name: "mixed complete file claim",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Shared/file", Target: "Shared/file"},
				{ModID: "one", Relative: "Shared/file", Target: "Shared/file"},
				{ModID: "two", Relative: "Shared/file", Target: "Shared/file"},
			},
			wantMods: 2, wantOpPath: "Shared/file",
		},
		{
			name: "mixed file and ancestor claim",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Shared", Target: "Shared"},
				{ModID: "one", Relative: "Shared", Target: "Shared"},
				{ModID: "two", Relative: "Shared/child", Target: "Shared/child"},
			},
			wantMods: 2, wantOpPath: "Shared",
		},
		{
			name: "exact shared parent",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Case/a", Target: "Case/a"},
				{ModID: "two", Relative: "Case/b", Target: "Case/b"},
			},
		},
		{
			name: "sigma simple fold",
			claims: []sourceClaim{
				{ModID: "one", Relative: "Σ/a", Target: "Σ/a"},
				{ModID: "two", Relative: "ς/b", Target: "ς/b"},
			},
			wantMods: 2,
		},
		{
			name: "kelvin simple fold",
			claims: []sourceClaim{
				{ModID: "one", Relative: "K/a", Target: "K/a"},
				{ModID: "two", Relative: "K/b", Target: "K/b"},
			},
			wantMods: 2,
		},
		{
			name: "no full fold expansion",
			claims: []sourceClaim{
				{ModID: "one", Relative: "ß/a", Target: "ß/a"},
				{ModID: "two", Relative: "ss/b", Target: "ss/b"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mods, operationPath := claimConflicts(tt.claims, models.TargetWindows)
			if len(mods) != tt.wantMods || operationPath != tt.wantOpPath {
				t.Fatalf("claimConflicts() = (%v, %q), want %d mods and operation path %q", mods, operationPath, tt.wantMods, tt.wantOpPath)
			}
		})
	}
	claims := []sourceClaim{
		{ModID: "z", Relative: "case/z", Target: "case/z"},
		{ModID: "a", Relative: "Case/a", Target: "Case/a"},
	}
	for _, shuffled := range [][]sourceClaim{claims, {claims[1], claims[0]}} {
		mods, _ := claimConflicts(shuffled, models.TargetWindows)
		if got := mods["a"]; got != "Case" {
			t.Fatalf("order-dependent diagnostic: got %q, want %q", got, "Case")
		}
	}
}

func TestSimpleFoldDeterministicAndComponentWise(t *testing.T) {
	if got, want := claimKey("Dir/Σ", true), claimKey("dir/ς", true); got != want {
		t.Fatalf("folded keys differ: %q != %q", got, want)
	}
	if got, want := claimKey("ß", true), claimKey("ss", true); got == want {
		t.Fatalf("simple folding expanded a rune: %q == %q", got, want)
	}
}
