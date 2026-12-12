package logic

import "strings"

func parseSemverRange(input string) ([]versionPredicate, bool) {
	if strings.TrimSpace(input) == "" {
		return nil, false
	}
	parts := strings.Split(input, "||")
	clauses := make([]rangeClause, 0, len(parts))
	for _, part := range parts {
		clause, ok := parseRangeClause(strings.TrimSpace(part))
		if !ok {
			return nil, false
		}
		clauses = append(clauses, clause)
	}
	return []versionPredicate{func(v semver) bool {
		for _, c := range clauses {
			match := true
			for _, p := range c.predicates {
				if !p(v) {
					match = false
					break
				}
			}
			if match && (v.pre == "" || c.prereleaseCores[[3]uint64{v.major, v.minor, v.patch}]) {
				return true
			}
		}
		return false
	}}, true
}

func parseRangeClause(part string) (rangeClause, bool) {
	c := rangeClause{prereleaseCores: map[[3]uint64]bool{}}
	if part == "" {
		return c, false
	}
	fields := strings.Fields(part)
	if len(fields) == 3 && fields[1] == "-" {
		low, lp, ok := parsePartial(fields[0])
		if !ok {
			return c, false
		}
		high, hp, ok := parsePartial(fields[2])
		if !ok {
			return c, false
		}
		if lp > 0 {
			v := low
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(v) >= 0 })
			registerPre(c, low)
		}
		if hp == 3 {
			v := high
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(v) <= 0 })
			registerPre(c, high)
		} else if hp > 0 {
			upper := partialUpper(high, hp)
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(upper) < 0 })
		}
		return c, true
	}
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if isRangeOperator(field) {
			i++
			if i >= len(fields) {
				return c, false
			}
			field += fields[i]
		}
		op := ""
		for _, candidate := range []string{">=", "<=", ">", "<", "=", "~", "^"} {
			if strings.HasPrefix(field, candidate) {
				op = candidate
				field = strings.TrimPrefix(field, candidate)
				break
			}
		}
		v, precision, ok := parsePartial(field)
		if !ok {
			return c, false
		}
		if precision == 0 {
			switch op {
			case "", "=", "^", "~", ">=", "<=":
				continue
			case ">", "<":
				c.predicates = append(c.predicates, func(semver) bool { return false })
				continue
			default:
				return c, false
			}
		}
		if precision < 3 || strings.ContainsAny(field, "xX*") {
			if op == "" || op == "=" || op == "^" || op == "~" {
				upper := partialUpper(v, precision)
				if op == "^" {
					upper = caretUpper(v, precision)
				}
				if op == "~" {
					upper = partialUpper(v, max(precision, 1))
				}
				lower := v
				c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) >= 0 && n.cmp(upper) < 0 })
				continue
			}
			upper := partialUpper(v, precision)
			switch op {
			case ">=":
				lower := v
				c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) >= 0 })
			case ">":
				c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(upper) >= 0 })
			case "<":
				lower := v
				c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) < 0 })
			case "<=":
				c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(upper) < 0 })
			default:
				return c, false
			}
			continue
		}
		switch op {
		case "^":
			upper := caretUpper(v, 3)
			lower := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) >= 0 && n.cmp(upper) < 0 })
		case "~":
			upper := semver{v.major, v.minor + 1, 0, ""}
			lower := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) >= 0 && n.cmp(upper) < 0 })
		case ">=":
			lower := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) >= 0 })
		case ">":
			lower := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(lower) > 0 })
		case "<=":
			upper := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(upper) <= 0 })
		case "<":
			upper := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(upper) < 0 })
		default:
			exact := v
			c.predicates = append(c.predicates, func(n semver) bool { return n.cmp(exact) == 0 })
		}
		registerPre(c, v)
	}
	return c, true
}

func isRangeOperator(value string) bool {
	switch value {
	case ">=", "<=", ">", "<", "=", "~", "^":
		return true
	default:
		return false
	}
}

func registerPre(c rangeClause, v semver) {
	if v.pre != "" {
		c.prereleaseCores[[3]uint64{v.major, v.minor, v.patch}] = true
	}
}

func partialUpper(v semver, precision int) semver {
	if precision == 1 {
		return semver{v.major + 1, 0, 0, ""}
	}
	return semver{v.major, v.minor + 1, 0, ""}
}

func caretUpper(v semver, precision int) semver {
	if v.major > 0 {
		return semver{v.major + 1, 0, 0, ""}
	}
	if precision == 1 {
		return semver{1, 0, 0, ""}
	}
	if v.minor > 0 {
		return semver{0, v.minor + 1, 0, ""}
	}
	if precision == 2 {
		return semver{0, 1, 0, ""}
	}
	return semver{0, 0, v.patch + 1, ""}
}
