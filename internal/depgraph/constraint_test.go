package depgraph

import (
	"strings"
	"testing"
)

func TestParseConstraint_Empty(t *testing.T) {
	c, err := ParseConstraint("")
	if err != nil {
		t.Fatalf("empty constraint should be valid (matches any): %v", err)
	}
	v, _ := ParseVersion("1.2.3")
	if !c.Allows(v) {
		t.Errorf("empty constraint should accept any version")
	}
}

func TestParseConstraint_Operators(t *testing.T) {
	cases := []struct {
		expr    string
		accepts []string
		rejects []string
	}{
		{"=1.2.3", []string{"1.2.3"}, []string{"1.2.4", "1.2.2", "2.0.0"}},
		{"1.2.3", []string{"1.2.3"}, []string{"1.2.4"}},
		{">=1.2.0", []string{"1.2.0", "1.2.1", "2.0.0"}, []string{"1.1.999", "0.0.0"}},
		{"<=1.2.0", []string{"1.2.0", "1.1.999", "0.0.0"}, []string{"1.2.1", "2.0.0"}},
		{">1.0.0", []string{"1.0.1", "2.0.0"}, []string{"1.0.0", "0.9.9"}},
		{"<1.0.0", []string{"0.9.9"}, []string{"1.0.0", "1.0.1"}},
		{"^1.2.0", []string{"1.2.0", "1.2.5", "1.99.0"}, []string{"1.1.9", "2.0.0"}},
		{"^0.2.1", []string{"0.2.1", "0.2.999"}, []string{"0.3.0", "0.1.999"}},
		{"^0.0.3", []string{"0.0.3"}, []string{"0.0.4", "0.1.0", "1.0.0"}},
		{">=1.2.0 <2.0.0", []string{"1.2.0", "1.99.0"}, []string{"1.1.9", "2.0.0", "2.0.1"}},
		{">=1.0.0  <=1.5.0", []string{"1.0.0", "1.5.0", "1.2.3"}, []string{"0.9.0", "1.5.1"}},
	}
	for _, c := range cases {
		t.Run(c.expr, func(t *testing.T) {
			cs, err := ParseConstraint(c.expr)
			if err != nil {
				t.Fatalf("parse error: %v", err)
			}
			for _, ok := range c.accepts {
				v, _ := ParseVersion(ok)
				if !cs.Allows(v) {
					t.Errorf("%q should accept %s", c.expr, ok)
				}
			}
			for _, bad := range c.rejects {
				v, _ := ParseVersion(bad)
				if cs.Allows(v) {
					t.Errorf("%q should reject %s", c.expr, bad)
				}
			}
		})
	}
}

func TestParseConstraint_Errors(t *testing.T) {
	cases := []struct {
		expr    string
		errPart string
	}{
		{">=", "missing version after operator"},
		{">=foo", "version"},
		{"!1.0.0", "unknown operator"},
		{"^x.y.z", "non-numeric"},
	}
	for _, c := range cases {
		t.Run(c.expr, func(t *testing.T) {
			_, err := ParseConstraint(c.expr)
			if err == nil || !strings.Contains(err.Error(), c.errPart) {
				t.Errorf("expected error containing %q, got %v", c.errPart, err)
			}
		})
	}
}

func TestConstraintString(t *testing.T) {
	c, _ := ParseConstraint(">=1.2.0 <2.0.0")
	got := c.String()
	if got != ">=1.2.0 <2.0.0" {
		t.Errorf("canonical String mismatch: %q", got)
	}
	any, _ := ParseConstraint("")
	if any.String() != "*" {
		t.Errorf("empty constraint should canonicalize to *, got %q", any.String())
	}
}
