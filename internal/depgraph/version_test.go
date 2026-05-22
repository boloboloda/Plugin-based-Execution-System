package depgraph

import (
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in            string
		wantMajor     int
		wantMinor     int
		wantPatch     int
		wantErrSubstr string
	}{
		{"1.2.3", 1, 2, 3, ""},
		{"0.0.0", 0, 0, 0, ""},
		{"10.20.30", 10, 20, 30, ""},
		{"", 0, 0, 0, "empty"},
		{"1.2", 0, 0, 0, "expected MAJOR.MINOR.PATCH"},
		{"1.2.3.4", 0, 0, 0, "expected MAJOR.MINOR.PATCH"},
		{"v1.2.3", 0, 0, 0, "expected MAJOR.MINOR.PATCH"},
		{"1.2.x", 0, 0, 0, "non-numeric component"},
		{"1.-1.0", 0, 0, 0, "negative"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			v, err := ParseVersion(c.in)
			if c.wantErrSubstr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if v.Major != c.wantMajor || v.Minor != c.wantMinor || v.Patch != c.wantPatch {
					t.Errorf("got %v.%v.%v", v.Major, v.Minor, v.Patch)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", c.wantErrSubstr)
			}
			if !strings.Contains(err.Error(), c.wantErrSubstr) {
				t.Fatalf("expected error containing %q, got %v", c.wantErrSubstr, err)
			}
		})
	}
}

func TestVersionCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.1", -1},
		{"1.0.1", "1.0.0", 1},
		{"1.1.0", "1.0.999", 1},
		{"2.0.0", "1.999.999", 1},
	}
	for _, c := range cases {
		t.Run(c.a+" vs "+c.b, func(t *testing.T) {
			av, _ := ParseVersion(c.a)
			bv, _ := ParseVersion(c.b)
			if got := av.Compare(bv); got != c.want {
				t.Errorf("got %d", got)
			}
		})
	}
}
