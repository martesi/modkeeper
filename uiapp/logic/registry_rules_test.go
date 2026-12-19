package logic

import (
	"slices"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestAllPageNumberClampsSharedCursor(t *testing.T) {
	if AllPageNumber(0, 2, 3) != 1 || AllPageNumber(9, 2, 3) != 3 || AllPageNumber(2, 0, 0) != 1 {
		t.Fatal("shared cursor clamp failed")
	}
}

func TestRegistryNoResultsUsesTrimmedSPTVersion(t *testing.T) {
	got := ResolveRegistryNoResults("Camo", " 4.0.11 ")
	if got.Kind != "known-spt" || got.SPTVersion != "4.0.11" {
		t.Fatalf("copy model = %#v", got)
	}
}

func TestRegistryNoResultsKeepsUnknownVersionExplicit(t *testing.T) {
	for _, version := range []string{"", "  "} {
		got := ResolveRegistryNoResults("Camo", version)
		if got.Kind != "unknown-spt" || got.Query != "Camo" {
			t.Fatalf("unknown version model = %#v", got)
		}
	}
}

func TestRegistryKeyboardActivationIgnoresNestedTargets(t *testing.T) {
	if ShouldActivateRegistryItem("Enter", false) || !ShouldActivateRegistryItem(" ", true) || ShouldActivateRegistryItem("Escape", true) {
		t.Fatal("keyboard activation rules failed")
	}
}

func TestForgeVersionFilteringAndWarningPreference(t *testing.T) {
	versions := []ForgeVersion{{SPTVersionConstraint: "^4.0.0"}, {SPTVersionConstraint: "^3.9.0"}}
	got := FilterForgeVersions(versions, func(v ForgeVersion) string { return v.SPTVersionConstraint }, "3.9.1", true)
	if len(got) != 1 || got[0].SPTVersionConstraint != "^3.9.0" || !ShouldWarnForIncompatibleForgeVersion(true, true) || ShouldWarnForIncompatibleForgeVersion(true, false) {
		t.Fatalf("compatibility rules: %#v", got)
	}
}

func TestForgeCompatibilityRetainsUnknownConstraints(t *testing.T) {
	versions := []ForgeVersion{{SPTVersionConstraint: "not a range"}, {SPTVersionConstraint: "^4.0.0"}}
	if got := FilterForgeVersions(versions, func(v ForgeVersion) string { return v.SPTVersionConstraint }, "3.9.1", true); len(got) != 1 || got[0].SPTVersionConstraint != "not a range" {
		t.Fatalf("unknown constraint behavior = %#v", got)
	}
	if got := FilterForgeVersions(versions, func(v ForgeVersion) string { return v.SPTVersionConstraint }, "", true); len(got) != 2 {
		t.Fatalf("missing active version should not filter: %#v", got)
	}
}

func TestForgeSemverMatchesLockedNpmSemverCases(t *testing.T) {
	// Expected values are from semver@7.8.5 validRange/satisfies. npm's
	// coerce behavior is also part of the compatibility rule.
	cases := []struct {
		name, active, constraint string
		incompatible             bool
	}{
		{"wildcard patch matches", "3.9.4", "3.9.x", false},
		{"wildcard patch excludes other minor", "3.10.0", "3.9.x", true},
		{"partial range", "3.9.8", "3.9", false},
		{"partial next minor", "3.10.0", "3.9", true},
		{"hyphen inclusive lower", "3.9.0", "3.9.0 - 4.2.0", false},
		{"hyphen inclusive upper", "4.2.0", "3.9.0 - 4.2.0", false},
		{"hyphen excludes above", "4.2.1", "3.9.0 - 4.2.0", true},
		{"coercion strips active prerelease", "3.9.0-beta.1", ">=3.8.0", false},
		{"prerelease range accepts coerced release", "3.9.0", ">=3.9.0-beta.1", false},
		{"garbage suffix invalid range is retained", "3.9.0", "1.2.3garbage", false},
		{"coerce prefixed active version", "v3.9", "3.9.x", false},
		{"coerce embedded active version", "SPT 3.9.4 build", "3.9.x", false},
		{"coerce skips overlong leading number", "99999999999999999999999 3.9.4", "3.9.x", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsForgeVersionIncompatible(ForgeVersion{SPTVersionConstraint: tc.constraint}, tc.active)
			if got != tc.incompatible {
				t.Fatalf("incompatible = %v, want %v", got, tc.incompatible)
			}
		})
	}
}

func TestForgeSemverAdditionalLockedRangeCases(t *testing.T) {
	cases := []struct {
		active, constraint string
		incompatible       bool
	}{
		{"0.3.0", "^0.2.3", true},
		{"3.9.9", "~3.9", false},
		{"3.10.0", "~3.9", true},
		{"4.0.0", "3.x", true},
		{"4.4.0", "^3.9 || ^4.0", false},
		{"4.0.0", ">= 3.9.0 < 4", true},
		{"99.0.0", "<=*", false},
		{"3.0.0", ">*", true},
		{"4.0.0", ">=3.9.0, <4", false},
	}
	for _, tc := range cases {
		if got := IsConstraintIncompatible(tc.constraint, tc.active); got != tc.incompatible {
			t.Errorf("active %q range %q incompatible=%v, want %v", tc.active, tc.constraint, got, tc.incompatible)
		}
	}
	if _, ok := parseSemverRange(">=3.9.0, <4"); ok {
		t.Fatal("npm semver rejects comma-separated comparators")
	}
}

func TestForgeVersionConstraintDistinguishesUnknownEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, active, constraint string
		compatible, known        bool
	}{
		{"compatible", "4.0.11", "^4.0.0", true, true},
		{"incompatible", "4.0.11", "^3.0.0", false, true},
		{"missing constraint", "4.0.11", "", false, false},
		{"invalid constraint", "4.0.11", "not semver", false, false},
		{"missing active version", "", "^4.0.0", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compatible, known := MatchForgeVersionConstraint(tc.constraint, tc.active)
			if compatible != tc.compatible || known != tc.known {
				t.Fatalf("MatchForgeVersionConstraint() = (%v, %v), want (%v, %v)", compatible, known, tc.compatible, tc.known)
			}
		})
	}
}

func TestFilterForgeVersionsPreservesBackendRecords(t *testing.T) {
	versions := []models.ForgeVersion{
		{ID: 1, Version: "compatible", SPTVersionConstraint: stringPtr("3.9.x"), Dependencies: []models.ForgeDependency{{ModGUID: stringPtr("parent.guid"), VersionConstraint: stringPtr("^2.0")}}},
		{ID: 2, Version: "incompatible", SPTVersionConstraint: stringPtr("^4.0.0")},
	}
	got := FilterForgeVersions(versions, func(v models.ForgeVersion) string {
		if v.SPTVersionConstraint == nil {
			return ""
		}
		return *v.SPTVersionConstraint
	}, "3.9.2", true)
	if len(got) != 1 || got[0].ID != 1 || len(got[0].Dependencies) != 1 || *got[0].Dependencies[0].ModGUID != "parent.guid" {
		t.Fatalf("filtered backend records lost fields: %#v", got)
	}
}

func stringPtr(value string) *string { return &value }

func TestSupportedArchiveExtensionsAreSharedAndDotfilesStayRejected(t *testing.T) {
	if !slices.Equal(SupportedArchiveExtensions, []string{"zip", "7z"}) {
		t.Fatalf("supported extensions = %v", SupportedArchiveExtensions)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"mod.zip", true}, {"mod.7Z", true}, {".zip", false}, {".mod.zip", true}, {"folder/", false}, {"mod.rar", false},
	} {
		if got := IsSupportedArchivePath(tc.path); got != tc.want {
			t.Errorf("IsSupportedArchivePath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestAllPageItemsHandlesUnequalPages(t *testing.T) {
	cases := []struct {
		name         string
		page         int
		mods, addons RegistryPage[string]
		want         []string
	}{
		{"more mods", 2, RegistryPage[string]{[]string{"M2"}, 3}, RegistryPage[string]{[]string{"A2"}, 1}, []string{"M2"}},
		{"more addons", 2, RegistryPage[string]{[]string{"M2"}, 1}, RegistryPage[string]{[]string{"A2"}, 3}, []string{"A2"}},
		{"empty addons", 2, RegistryPage[string]{[]string{"M2"}, 3}, RegistryPage[string]{nil, 0}, []string{"M2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := AllPageItems(tc.page, tc.mods, tc.addons); !slices.Equal(got, tc.want) {
				t.Fatalf("page items = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRegistryKeyboardActivationReportsDefaultPrevention(t *testing.T) {
	if !ShouldPreventRegistryDefault("Enter", true) || !ShouldPreventRegistryDefault(" ", true) || ShouldPreventRegistryDefault("Escape", true) || ShouldPreventRegistryDefault("Enter", false) {
		t.Fatal("keyboard default prevention does not match item activation")
	}
}
