package depgraph

import (
	"strings"
	"testing"
)

func node(name, version string, intent Intent, loadFailed bool, deps ...DepRef) Node {
	v, verr := ParseVersion(version)
	return Node{
		Name:            name,
		VersionRaw:      version,
		Version:         v,
		VersionParseErr: verr,
		Dependencies:    deps,
		Intent:          intent,
		LoadFailed:      loadFailed,
	}
}

func dep(name, constraint string) DepRef {
	c, cerr := ParseConstraint(constraint)
	return DepRef{
		Name:               name,
		ConstraintRaw:      constraint,
		Constraint:         c,
		ConstraintParseErr: cerr,
	}
}

func TestBuild_SealsErrorAndDisabled(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentDisabled, false),
		node("b", "1.0.0", IntentEnabled, true),
		node("c", "1.0.0", IntentEnabled, false),
	})
	if g.Effect["a"] != EffectDisabled {
		t.Errorf("a should be Disabled, got %v", g.Effect["a"])
	}
	if g.Effect["b"] != EffectError {
		t.Errorf("b should be Error, got %v", g.Effect["b"])
	}
	if g.Effect["c"] != EffectEnabled {
		t.Errorf("c should be Enabled, got %v", g.Effect["c"])
	}
}

func TestBuild_CycleAmongActive(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentEnabled, false, dep("c", "")),
		node("c", "1.0.0", IntentEnabled, false, dep("a", "")),
	})
	for _, name := range []string{"a", "b", "c"} {
		if g.Effect[name] != EffectUnsatisfied {
			t.Errorf("%s should be Unsatisfied, got %v", name, g.Effect[name])
		}
		found := false
		for _, e := range g.Errors[name] {
			if e.Kind == ErrKindCycle && strings.Contains(e.Detail, "cycle:") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s should carry a Cycle error, got %v", name, g.Errors[name])
		}
	}
}

func TestBuild_CycleSealedPeerBreaksLoop(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentDisabled, false, dep("c", "")),
		node("c", "1.0.0", IntentEnabled, false, dep("a", "")),
	})
	if g.Effect["b"] != EffectDisabled {
		t.Errorf("b should remain Disabled, got %v", g.Effect["b"])
	}
	for _, name := range []string{"a", "c"} {
		for _, e := range g.Errors[name] {
			if e.Kind == ErrKindCycle {
				t.Errorf("%s should NOT carry Cycle (peer was sealed), got %v", name, g.Errors[name])
			}
		}
	}
}

func TestBuild_InvalidVersion(t *testing.T) {
	v, verr := ParseVersion("not-semver")
	g := Build([]Node{
		{Name: "a", VersionRaw: "not-semver", Version: v, VersionParseErr: verr, Intent: IntentEnabled},
	})
	if g.Effect["a"] != EffectUnsatisfied {
		t.Fatalf("expected Unsatisfied, got %v", g.Effect["a"])
	}
	if got := g.Errors["a"]; len(got) == 0 || got[0].Kind != ErrKindInvalidVersion {
		t.Errorf("expected InvalidVersion, got %v", got)
	}
}

func TestBuild_InvalidVersionSkipsDependencyChecks(t *testing.T) {
	v, verr := ParseVersion("not-semver")
	g := Build([]Node{
		{
			Name:            "a",
			VersionRaw:      "not-semver",
			Version:         v,
			VersionParseErr: verr,
			Intent:          IntentEnabled,
			Dependencies:    []DepRef{dep("missing", "")},
		},
	})
	got := g.Errors["a"]
	if len(got) != 1 || got[0].Kind != ErrKindInvalidVersion {
		t.Fatalf("expected only InvalidVersion, got %v", got)
	}
}

func TestBuild_InvalidConstraint(t *testing.T) {
	c, cerr := ParseConstraint("!1.0.0")
	g := Build([]Node{
		{
			Name:    "a",
			Version: Version{1, 0, 0},
			Intent:  IntentEnabled,
			Dependencies: []DepRef{
				{Name: "b", ConstraintRaw: "!1.0.0", Constraint: c, ConstraintParseErr: cerr},
			},
		},
		node("b", "1.0.0", IntentEnabled, false),
	})
	if g.Effect["a"] != EffectUnsatisfied {
		t.Fatalf("expected Unsatisfied, got %v", g.Effect["a"])
	}
	found := false
	for _, e := range g.Errors["a"] {
		if e.Kind == ErrKindInvalidConstraint {
			found = true
		}
	}
	if !found {
		t.Errorf("expected InvalidConstraint, got %v", g.Errors["a"])
	}
}

func TestBuild_Missing(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("nope", ">=1.0.0")),
	})
	if g.Errors["a"][0].Kind != ErrKindMissing {
		t.Errorf("expected Missing, got %v", g.Errors["a"])
	}
}

func TestBuild_DepDisabled(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentDisabled, false),
	})
	if g.Errors["a"][0].Kind != ErrKindDepDisabled {
		t.Errorf("expected DepDisabled, got %v", g.Errors["a"])
	}
}

func TestBuild_DepError(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentEnabled, true),
	})
	if g.Errors["a"][0].Kind != ErrKindDepError {
		t.Errorf("expected DepError, got %v", g.Errors["a"])
	}
}

func TestBuild_DepUnsatisfied(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentEnabled, false, dep("nope", "")),
	})
	if g.Errors["a"][0].Kind != ErrKindDepUnsatisfied {
		t.Errorf("expected DepUnsatisfied for a, got %v", g.Errors["a"])
	}
}

func TestBuild_Mismatch(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", ">=2.0.0")),
		node("b", "1.5.0", IntentEnabled, false),
	})
	if g.Errors["a"][0].Kind != ErrKindMismatch {
		t.Errorf("expected Mismatch, got %v", g.Errors["a"])
	}
}

func TestBuild_TopoOrder(t *testing.T) {
	g := Build([]Node{
		node("a", "1.0.0", IntentEnabled, false, dep("b", "")),
		node("b", "1.0.0", IntentEnabled, false, dep("c", "")),
		node("c", "1.0.0", IntentEnabled, false),
	})
	wantPrefix := []string{"c", "b", "a"}
	for i, want := range wantPrefix {
		if g.Order[i] != want {
			t.Errorf("Order[%d] = %q, want %q (full order: %v)", i, g.Order[i], want, g.Order)
		}
	}
}

func TestBuild_Determinism(t *testing.T) {
	nodes := []Node{
		node("zebra", "1.0.0", IntentEnabled, false, dep("apple", "")),
		node("apple", "1.0.0", IntentEnabled, false),
		node("mango", "1.0.0", IntentEnabled, false, dep("apple", "")),
	}
	g1 := Build(nodes)
	g2 := Build(nodes)
	if len(g1.Order) != len(g2.Order) {
		t.Fatalf("Order length differs: %v vs %v", g1.Order, g2.Order)
	}
	for i := range g1.Order {
		if g1.Order[i] != g2.Order[i] {
			t.Errorf("nondeterministic Order at %d: %v vs %v", i, g1.Order, g2.Order)
		}
	}
}
