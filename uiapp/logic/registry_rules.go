package logic

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// AllPageNumber clamps the shared All cursor to at least one and the longest result set.
func AllPageNumber(page, modPages, addonPages int) int {
	if page < 1 {
		return 1
	}
	max := modPages
	if addonPages > max {
		max = addonPages
	}
	if max < 1 {
		max = 1
	}
	if page > max {
		return max
	}
	return page
}

// RegistryPage contains one result group at the current page.
type RegistryPage[T any] struct {
	Items    []T
	LastPage int
}

// AllPageItems combines only groups that contain the requested shared page.
func AllPageItems[T any](page int, mods, addons RegistryPage[T]) []T {
	out := []T{}
	if page <= mods.LastPage {
		out = append(out, mods.Items...)
	}
	if page <= addons.LastPage {
		out = append(out, addons.Items...)
	}
	return out
}

// ShouldPreventRegistryDefault mirrors the row keyboard handler: only row-targeted
// Enter/Space activation consumes the browser default.
func ShouldPreventRegistryDefault(key string, targetIsItem bool) bool {
	return ShouldActivateRegistryItem(key, targetIsItem)
}

// RegistryNoResults describes which compatibility detail can be shown in empty-state copy.
type RegistryNoResults struct {
	Kind       string
	Query      string
	SPTVersion string
}

// ResolveRegistryNoResults uses an active version only when it is non-empty after trimming.
func ResolveRegistryNoResults(query string, sptVersion string) RegistryNoResults {
	if strings.TrimSpace(sptVersion) == "" {
		return RegistryNoResults{Kind: "unknown-spt", Query: query}
	}
	return RegistryNoResults{Kind: "known-spt", Query: query, SPTVersion: strings.TrimSpace(sptVersion)}
}

// ShouldActivateRegistryItem models Enter/Space activation when the row itself is the event target.
func ShouldActivateRegistryItem(key string, targetIsItem bool) bool {
	return targetIsItem && (key == "Enter" || key == " ")
}

// IsForgeVersionIncompatible checks supported semver constraints. Invalid/missing constraints or
// an unparseable active version are treated as unknown and therefore are not filtered.
func IsForgeVersionIncompatible(version ForgeVersion, activeSPTVersion string) bool {
	return IsConstraintIncompatible(version.SPTVersionConstraint, activeSPTVersion)
}

// ForgeVersion is the small test/use convenience shape. Production filtering uses the
// generic predicate API so it retains complete backend records and dependencies.
type ForgeVersion struct{ SPTVersionConstraint string }

// IsConstraintIncompatible follows the locked npm semver@7.8.5 validRange,
// satisfies, and coerce behavior needed by Forge compatibility filtering.
func IsConstraintIncompatible(constraint, activeSPTVersion string) bool {
	compatible, known := MatchForgeVersionConstraint(constraint, activeSPTVersion)
	return known && !compatible
}

// MatchForgeVersionConstraint distinguishes a known match from missing or invalid evidence.
func MatchForgeVersionConstraint(constraint, activeSPTVersion string) (compatible, known bool) {
	if strings.TrimSpace(activeSPTVersion) == "" || strings.TrimSpace(constraint) == "" {
		return false, false
	}
	active, ok := coerceSemver(activeSPTVersion)
	if !ok {
		return false, false
	}
	clauses, ok := parseSemverRange(constraint)
	if !ok {
		return false, false
	}
	for _, clause := range clauses {
		if clause(active) {
			return true, true
		}
	}
	return false, true
}

// FilterForgeVersions filters one page when enabled. The accessor preserves the
// complete input type instead of projecting backend records into lossy UI copies.
func FilterForgeVersions[T any](versions []T, constraint func(T) string, activeSPTVersion string, compatibleOnly bool) []T {
	if !compatibleOnly {
		return append([]T(nil), versions...)
	}
	out := make([]T, 0, len(versions))
	for _, v := range versions {
		if !IsConstraintIncompatible(constraint(v), activeSPTVersion) {
			out = append(out, v)
		}
	}
	return out
}

// ShouldWarnForIncompatibleForgeVersion respects the persisted warning preference.
func ShouldWarnForIncompatibleForgeVersion(incompatible, warningEnabled bool) bool {
	return incompatible && warningEnabled
}

type semver struct {
	major, minor, patch uint64
	pre                 string
}
type versionPredicate func(semver) bool
type rangeClause struct {
	predicates      []versionPredicate
	prereleaseCores map[[3]uint64]bool
}

var completeSemver = regexp.MustCompile(`^[v=]?([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$`)

func parseVersion(s string) (semver, bool) {
	m := completeSemver.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return semver{}, false
	}
	values := [3]uint64{}
	for i := range values {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil || n > 9007199254740991 || (len(m[i+1]) > 1 && m[i+1][0] == '0') {
			return semver{}, false
		}
		values[i] = n
	}
	pre := m[4]
	if !validIdentifiers(pre, true) || !validIdentifiers(m[5], false) {
		return semver{}, false
	}
	return semver{values[0], values[1], values[2], pre}, true
}

func coerceSemver(s string) (semver, bool) {
	for start := 0; start < len(s); start++ {
		if s[start] < '0' || s[start] > '9' || (start > 0 && s[start-1] >= '0' && s[start-1] <= '9') {
			continue
		}
		end := start
		for end < len(s) && ((s[end] >= '0' && s[end] <= '9') || s[end] == '.') {
			end++
		}
		candidate := strings.Trim(s[start:end], ".")
		parts := strings.Split(candidate, ".")
		if len(parts) > 3 {
			parts = parts[:3]
		}
		for len(parts) < 3 {
			parts = append(parts, "0")
		}
		valid := true
		for i, part := range parts {
			if part == "" || len(part) > 16 {
				valid = false
			}
			for _, r := range part {
				if !unicode.IsDigit(r) {
					valid = false
				}
			}
			parts[i] = strings.TrimLeft(part, "0")
			if parts[i] == "" {
				parts[i] = "0"
			}
		}
		if !valid {
			continue
		}
		v, ok := parseVersion(strings.Join(parts, "."))
		if ok {
			return v, true
		}
	}
	return semver{}, false
}

func (v semver) cmp(o semver) int {
	for _, pair := range [][2]uint64{{v.major, o.major}, {v.minor, o.minor}, {v.patch, o.patch}} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	return comparePrerelease(v.pre, o.pre)
}
func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(aa) && i < len(bb); i++ {
		an, bn := allNumeric(aa[i]), allNumeric(bb[i])
		switch {
		case an && bn:
			if len(aa[i]) < len(bb[i]) || (len(aa[i]) == len(bb[i]) && aa[i] < bb[i]) {
				return -1
			}
			if len(aa[i]) > len(bb[i]) || (len(aa[i]) == len(bb[i]) && aa[i] > bb[i]) {
				return 1
			}
		case an:
			return -1
		case bn:
			return 1
		case aa[i] < bb[i]:
			return -1
		case aa[i] > bb[i]:
			return 1
		}
	}
	if len(aa) < len(bb) {
		return -1
	}
	if len(aa) > len(bb) {
		return 1
	}
	return 0
}
func allNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validIdentifiers(value string, prerelease bool) bool {
	if value == "" {
		return true
	}
	for _, part := range strings.Split(value, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '-') {
				return false
			}
		}
		if prerelease && allNumeric(part) && len(part) > 1 && part[0] == '0' {
			return false
		}
	}
	return true
}

func parsePartial(text string) (semver, int, bool) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "v") {
		text = text[1:]
	}
	if text == "" {
		return semver{}, 0, false
	}
	core, pre, build := text, "", ""
	if i := strings.IndexAny(text, "-+"); i >= 0 {
		core = text[:i]
		rest := text[i:]
		if strings.HasPrefix(rest, "-") {
			rest = rest[1:]
			if j := strings.IndexByte(rest, '+'); j >= 0 {
				pre, build = rest[:j], rest[j+1:]
				if pre == "" || build == "" {
					return semver{}, 0, false
				}
			} else {
				pre = rest
				if pre == "" {
					return semver{}, 0, false
				}
			}
		} else {
			build = rest[1:]
			if build == "" {
				return semver{}, 0, false
			}
		}
	}
	if !validIdentifiers(pre, true) || !validIdentifiers(build, false) {
		return semver{}, 0, false
	}
	parts := strings.Split(core, ".")
	if len(parts) > 3 {
		return semver{}, 0, false
	}
	nums := [3]uint64{}
	precision := 0
	wildcard := false
	for i, p := range parts {
		if p == "" {
			return semver{}, 0, false
		}
		if strings.ContainsAny(p, "xX*") {
			if p != "x" && p != "X" && p != "*" {
				return semver{}, 0, false
			}
			wildcard = true
			if i != len(parts)-1 {
				return semver{}, 0, false
			}
			break
		}
		n, e := strconv.ParseUint(p, 10, 64)
		if e != nil || n > 9007199254740991 || (len(p) > 1 && p[0] == '0') {
			return semver{}, 0, false
		}
		nums[i] = n
		precision++
	}
	if wildcard && precision == 3 {
		return semver{}, 0, false
	}
	if pre != "" && precision != 3 {
		return semver{}, 0, false
	}
	return semver{nums[0], nums[1], nums[2], pre}, precision, true
}
