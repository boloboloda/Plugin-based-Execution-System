package depgraph

import (
	"fmt"
	"strings"
)

// Constraint is a conjunction (AND) of comparators. Empty conjunction
// matches any version.
type Constraint struct {
	comparators []comparator
}

type op int

const (
	opEq op = iota
	opGe
	opLe
	opGt
	opLt
)

type comparator struct {
	op  op
	ref Version
	raw string
}

// ParseConstraint accepts exact versions, comparison operators, caret ranges,
// and whitespace-separated AND constraints.
func ParseConstraint(s string) (Constraint, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Constraint{}, nil
	}
	tokens := strings.Fields(s)
	out := Constraint{}
	for _, tok := range tokens {
		cs, err := parseToken(tok)
		if err != nil {
			return Constraint{}, err
		}
		out.comparators = append(out.comparators, cs...)
	}
	return out, nil
}

func parseToken(tok string) ([]comparator, error) {
	if tok == "" {
		return nil, fmt.Errorf("empty comparator token")
	}
	if strings.HasPrefix(tok, "^") {
		if len(tok) == 1 {
			return nil, fmt.Errorf("missing version after operator %q", "^")
		}
		if tok[1] < '0' || tok[1] > '9' {
			return nil, fmt.Errorf("non-numeric component in caret %q", tok)
		}
		v, err := ParseVersion(tok[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid version in caret %q: %w", tok, err)
		}
		upper := Version{Major: v.Major + 1}
		switch {
		case v.Major > 0:
		case v.Minor > 0:
			upper = Version{Major: 0, Minor: v.Minor + 1}
		default:
			upper = Version{Major: 0, Minor: 0, Patch: v.Patch + 1}
		}
		return []comparator{
			{op: opGe, ref: v, raw: ">=" + v.String()},
			{op: opLt, ref: upper, raw: "<" + upper.String()},
		}, nil
	}
	for _, pfx := range []struct {
		s  string
		op op
	}{
		{">=", opGe},
		{"<=", opLe},
	} {
		if strings.HasPrefix(tok, pfx.s) {
			rest := tok[len(pfx.s):]
			if rest == "" {
				return nil, fmt.Errorf("missing version after operator %q", pfx.s)
			}
			v, err := ParseVersion(rest)
			if err != nil {
				return nil, fmt.Errorf("invalid version in %q: %w", tok, err)
			}
			return []comparator{{op: pfx.op, ref: v, raw: pfx.s + v.String()}}, nil
		}
	}
	switch tok[0] {
	case '>':
		v, err := ParseVersion(tok[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid version in %q: %w", tok, err)
		}
		return []comparator{{op: opGt, ref: v, raw: ">" + v.String()}}, nil
	case '<':
		v, err := ParseVersion(tok[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid version in %q: %w", tok, err)
		}
		return []comparator{{op: opLt, ref: v, raw: "<" + v.String()}}, nil
	case '=':
		v, err := ParseVersion(tok[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid version in %q: %w", tok, err)
		}
		return []comparator{{op: opEq, ref: v, raw: "=" + v.String()}}, nil
	}
	if tok[0] >= '0' && tok[0] <= '9' {
		v, err := ParseVersion(tok)
		if err != nil {
			return nil, err
		}
		return []comparator{{op: opEq, ref: v, raw: "=" + v.String()}}, nil
	}
	return nil, fmt.Errorf("unknown operator at start of %q", tok)
}

// Allows reports whether v satisfies every comparator in the constraint.
func (c Constraint) Allows(v Version) bool {
	for _, cmp := range c.comparators {
		switch cmp.op {
		case opEq:
			if v.Compare(cmp.ref) != 0 {
				return false
			}
		case opGe:
			if v.Compare(cmp.ref) < 0 {
				return false
			}
		case opLe:
			if v.Compare(cmp.ref) > 0 {
				return false
			}
		case opGt:
			if v.Compare(cmp.ref) <= 0 {
				return false
			}
		case opLt:
			if v.Compare(cmp.ref) >= 0 {
				return false
			}
		}
	}
	return true
}

// String returns the canonical text form. "*" represents any version.
func (c Constraint) String() string {
	if len(c.comparators) == 0 {
		return "*"
	}
	parts := make([]string, len(c.comparators))
	for i, cmp := range c.comparators {
		parts[i] = cmp.raw
	}
	return strings.Join(parts, " ")
}
