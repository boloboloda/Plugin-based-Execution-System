package depgraph

import "sort"

// Intent is what the operator wants for a plugin. It is never derived; it
// always comes from external input.
type Intent int

const (
	IntentEnabled Intent = iota
	IntentDisabled
)

// EffectiveState is what Build computes from Intent + LoadFailed + the
// dependency graph.
type EffectiveState int

const (
	EffectEnabled EffectiveState = iota
	EffectDisabled
	EffectError
	EffectUnsatisfied
)

// ResolveErrorKind classifies why a node ended up Unsatisfied.
type ResolveErrorKind int

const (
	ErrKindInvalidVersion ResolveErrorKind = iota
	ErrKindInvalidConstraint
	ErrKindMissing
	ErrKindDepDisabled
	ErrKindDepError
	ErrKindDepUnsatisfied
	ErrKindMismatch
	ErrKindCycle
)

func (k ResolveErrorKind) String() string {
	switch k {
	case ErrKindInvalidVersion:
		return "InvalidVersion"
	case ErrKindInvalidConstraint:
		return "InvalidConstraint"
	case ErrKindMissing:
		return "Missing"
	case ErrKindDepDisabled:
		return "DepDisabled"
	case ErrKindDepError:
		return "DepError"
	case ErrKindDepUnsatisfied:
		return "DepUnsatisfied"
	case ErrKindMismatch:
		return "Mismatch"
	case ErrKindCycle:
		return "Cycle"
	default:
		return "Unknown"
	}
}

// ResolveError is one resolution failure. A node may carry multiple.
type ResolveError struct {
	Plugin string
	Kind   ResolveErrorKind
	Detail string
}

// DepRef is one dependency declaration on a Node.
type DepRef struct {
	Name               string
	ConstraintRaw      string
	Constraint         Constraint
	ConstraintParseErr error
}

// Node is the input shape for Build.
type Node struct {
	Name            string
	VersionRaw      string
	Version         Version
	VersionParseErr error
	Dependencies    []DepRef
	Intent          Intent
	LoadFailed      bool
	LoadErrorDetail string
}

// Graph is the output of Build.
type Graph struct {
	Order  []string
	Effect map[string]EffectiveState
	Errors map[string][]ResolveError
}

// Build is the entry point. It is implemented in subsequent tasks.
func Build(nodes []Node) *Graph {
	g := &Graph{
		Order:  make([]string, 0, len(nodes)),
		Effect: make(map[string]EffectiveState, len(nodes)),
		Errors: make(map[string][]ResolveError, len(nodes)),
	}
	if len(nodes) == 0 {
		return g
	}

	sealed := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		switch {
		case n.LoadFailed:
			g.Effect[n.Name] = EffectError
			g.Errors[n.Name] = nil
			sealed[n.Name] = true
		case n.Intent == IntentDisabled:
			g.Effect[n.Name] = EffectDisabled
			g.Errors[n.Name] = nil
			sealed[n.Name] = true
		}
	}

	cycleBroken := detectCycles(nodes, sealed, g)
	for name := range cycleBroken {
		g.Effect[name] = EffectUnsatisfied
	}

	byName := make(map[string]*Node, len(nodes))
	for i := range nodes {
		byName[nodes[i].Name] = &nodes[i]
	}

	resolveOrder := computeReverseTopoForActive(nodes, sealed, cycleBroken)
	for _, name := range resolveOrder {
		n := byName[name]
		var errs []ResolveError

		if n.VersionParseErr != nil {
			errs = append(errs, ResolveError{
				Plugin: name,
				Kind:   ErrKindInvalidVersion,
				Detail: n.VersionParseErr.Error(),
			})
			g.Errors[name] = append(g.Errors[name], errs...)
			g.Effect[name] = EffectUnsatisfied
			continue
		}

		for _, d := range n.Dependencies {
			if d.ConstraintParseErr != nil {
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindInvalidConstraint,
					Detail: "dep " + d.Name + ": " + d.ConstraintParseErr.Error(),
				})
				continue
			}
			depNode, exists := byName[d.Name]
			if !exists {
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindMissing,
					Detail: "dep " + d.Name + " (" + d.Constraint.String() + ") not found",
				})
				continue
			}
			depEff := g.Effect[d.Name]
			switch depEff {
			case EffectError:
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindDepError,
					Detail: "dep " + d.Name + " is in ERROR: " + depNode.LoadErrorDetail,
				})
				continue
			case EffectDisabled:
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindDepDisabled,
					Detail: "dep " + d.Name + " is DISABLED",
				})
				continue
			case EffectUnsatisfied:
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindDepUnsatisfied,
					Detail: "dep " + d.Name + " is UNSATISFIED",
				})
				continue
			}
			if !d.Constraint.Allows(depNode.Version) {
				errs = append(errs, ResolveError{
					Plugin: name,
					Kind:   ErrKindMismatch,
					Detail: "dep " + d.Name + " is " + depNode.Version.String() +
						", does not satisfy " + d.Constraint.String(),
				})
			}
		}

		if len(errs) > 0 {
			g.Errors[name] = append(g.Errors[name], errs...)
			g.Effect[name] = EffectUnsatisfied
			continue
		}
		g.Effect[name] = EffectEnabled
		g.Errors[name] = nil
	}

	g.Order = computeEmissionOrder(nodes, g)
	return g
}

func detectCycles(nodes []Node, sealed map[string]bool, g *Graph) map[string]bool {
	type color int
	const (
		white color = iota
		grey
		black
	)
	colors := make(map[string]color, len(nodes))
	for _, n := range nodes {
		if !sealed[n.Name] {
			colors[n.Name] = white
		}
	}
	byName := make(map[string]*Node, len(nodes))
	for i := range nodes {
		byName[nodes[i].Name] = &nodes[i]
	}

	cycled := make(map[string]bool)
	type frame struct {
		name string
		next int
		path []string
	}

	for _, n := range nodes {
		if sealed[n.Name] || colors[n.Name] != white {
			continue
		}
		stack := []frame{{name: n.Name, path: []string{n.Name}}}
		colors[n.Name] = grey
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			cur := byName[top.name]
			if top.next >= len(cur.Dependencies) {
				colors[top.name] = black
				stack = stack[:len(stack)-1]
				continue
			}
			d := cur.Dependencies[top.next]
			top.next++
			if _, ok := byName[d.Name]; !ok {
				continue
			}
			if sealed[d.Name] {
				continue
			}
			switch colors[d.Name] {
			case grey:
				cycleStart := -1
				for i, p := range top.path {
					if p == d.Name {
						cycleStart = i
						break
					}
				}
				if cycleStart < 0 {
					for i, f := range stack {
						if f.name == d.Name {
							cycleStart = i
							break
						}
					}
				}
				if cycleStart < 0 {
					continue
				}
				pathNames := make([]string, 0, len(stack)-cycleStart+1)
				for _, f := range stack[cycleStart:] {
					pathNames = append(pathNames, f.name)
				}
				pathNames = append(pathNames, d.Name)
				detail := "cycle: " + joinArrow(pathNames)
				for _, pn := range pathNames[:len(pathNames)-1] {
					if cycled[pn] {
						continue
					}
					g.Errors[pn] = append(g.Errors[pn], ResolveError{
						Plugin: pn,
						Kind:   ErrKindCycle,
						Detail: detail,
					})
					cycled[pn] = true
				}
			case white:
				colors[d.Name] = grey
				newPath := append(append([]string(nil), top.path...), d.Name)
				stack = append(stack, frame{name: d.Name, path: newPath})
			case black:
			}
		}
	}
	return cycled
}

func joinArrow(s []string) string {
	if len(s) == 0 {
		return ""
	}
	out := s[0]
	for _, v := range s[1:] {
		out += " -> " + v
	}
	return out
}

func computeReverseTopoForActive(nodes []Node, sealed, cycleBroken map[string]bool) []string {
	active := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if !sealed[n.Name] && !cycleBroken[n.Name] {
			active = append(active, n.Name)
		}
	}
	sort.Strings(active)

	byName := make(map[string]*Node, len(nodes))
	for i := range nodes {
		byName[nodes[i].Name] = &nodes[i]
	}
	activeSet := make(map[string]bool, len(active))
	for _, a := range active {
		activeSet[a] = true
	}
	indeg := make(map[string]int, len(active))
	for _, a := range active {
		for _, d := range byName[a].Dependencies {
			if activeSet[d.Name] {
				indeg[a]++
			}
		}
	}

	ready := make([]string, 0, len(active))
	for _, a := range active {
		if indeg[a] == 0 {
			ready = append(ready, a)
		}
	}
	sort.Strings(ready)

	out := make([]string, 0, len(active))
	for len(ready) > 0 {
		n := ready[0]
		ready = ready[1:]
		out = append(out, n)
		for _, a := range active {
			if a == n {
				continue
			}
			for _, d := range byName[a].Dependencies {
				if d.Name != n {
					continue
				}
				indeg[a]--
				if indeg[a] == 0 {
					ready = append(ready, a)
				}
			}
		}
		sort.Strings(ready)
	}
	return out
}

func computeEmissionOrder(nodes []Node, g *Graph) []string {
	sealed := make(map[string]bool, len(nodes))
	rest := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if g.Effect[n.Name] == EffectEnabled {
			continue
		}
		sealed[n.Name] = true
		rest = append(rest, n.Name)
	}
	enabledTopo := computeReverseTopoForActive(nodes, sealed, map[string]bool{})
	sort.Strings(rest)
	return append(enabledTopo, rest...)
}
