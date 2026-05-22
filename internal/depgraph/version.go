// Package depgraph parses semver versions / range constraints and resolves
// plugin dependency graphs. It is a pure-function package: no I/O, no global
// state, no time. Same inputs always produce the same outputs.
package depgraph

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a strict MAJOR.MINOR.PATCH triple. We don't support pre-release
// tags or build metadata.
type Version struct {
	Major, Minor, Patch int
}

// ParseVersion parses "MAJOR.MINOR.PATCH" into a Version.
func ParseVersion(s string) (Version, error) {
	if s == "" {
		return Version{}, fmt.Errorf("empty version string")
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("expected MAJOR.MINOR.PATCH, got %q", s)
	}
	if s[0] < '0' || s[0] > '9' {
		return Version{}, fmt.Errorf("expected MAJOR.MINOR.PATCH, got %q", s)
	}
	out := Version{}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, fmt.Errorf("non-numeric component %q in %q", p, s)
		}
		if n < 0 {
			return Version{}, fmt.Errorf("negative component %d in %q", n, s)
		}
		switch i {
		case 0:
			out.Major = n
		case 1:
			out.Minor = n
		case 2:
			out.Patch = n
		}
	}
	return out, nil
}

// Compare returns -1 / 0 / +1 just like bytes.Compare.
func (v Version) Compare(o Version) int {
	switch {
	case v.Major != o.Major:
		return sign(v.Major - o.Major)
	case v.Minor != o.Minor:
		return sign(v.Minor - o.Minor)
	case v.Patch != o.Patch:
		return sign(v.Patch - o.Patch)
	default:
		return 0
	}
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	default:
		return 0
	}
}
