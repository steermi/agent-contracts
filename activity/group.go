package activity

import (
	"errors"
	"slices"
)

// Groups: a flow block that runs lanes of skill steps at the same time and
// joins them into one result. The flow package validates groups and pins
// these hops; the run side (progress, the joined result) builds on them.

// GroupRerun is which lanes a group reruns in a later round of its loop.
type GroupRerun string

// GroupRerunAll (the default when empty) reruns every lane on the new
// revision. It is the only value for now.
const GroupRerunAll GroupRerun = "all"

// Valid reports whether r is empty (= all) or a known value.
func (r GroupRerun) Valid() bool { return r == "" || r == GroupRerunAll }

// GroupPolicy is a group's own settings (flow.Node.Group).
type GroupPolicy struct {
	// MaxParallel is how many members run at once: 1 to the number of
	// members; 0 (the default) runs every ready member.
	MaxParallel int `json:"max_parallel,omitempty"`
	// Rerun decides the lanes of a later loop round (GroupRerun).
	Rerun GroupRerun `json:"rerun,omitempty"`
}

// Parallel is how many members of a group of the given size run at once.
func (p GroupPolicy) Parallel(members int) int {
	if p.MaxParallel <= 0 || p.MaxParallel > members {
		return members
	}
	return p.MaxParallel
}

// WhenKind is the condition a group member puts on the member it follows
// (MemberHop.After).
type WhenKind string

const (
	// WhenDone (the default): the member followed finished without failing.
	WhenDone WhenKind = "done"
	// WhenFound: a findings member followed found something at or above
	// When.Severity.
	WhenFound WhenKind = "found"
	// WhenClean: a findings member followed found nothing at or above the
	// blocking bar (its loop's stop below, else High: LoopPolicy.Blocking).
	WhenClean WhenKind = "clean"
	// WhenAlways: the member followed finished at all, failed included.
	WhenAlways WhenKind = "always"
)

// Valid reports whether k is a known kind ("" is not: use When.OrDefault).
func (k WhenKind) Valid() bool {
	switch k {
	case WhenDone, WhenFound, WhenClean, WhenAlways:
		return true
	}
	return false
}

// When is a group member's start condition on the member it follows. A
// member whose condition is not met is skipped.
type When struct {
	Kind WhenKind `json:"kind"`
	// Severity is the found threshold (found only).
	Severity Severity `json:"severity,omitempty"`
}

// OrDefault is the condition a member follows: done when w is nil or empty.
func (w *When) OrDefault() When {
	if w == nil || w.Kind == "" {
		return When{Kind: WhenDone}
	}
	return *w
}

// Validate checks the condition's shape: a known kind, and a severity on
// found (and only there). Whether the member followed can produce findings
// is the flow's check.
func (w When) Validate() error {
	switch {
	case !w.Kind.Valid():
		return errors.New("when is done, found, clean or always")
	case w.Kind == WhenFound && !ValidSeverity(w.Severity):
		return errors.New("found needs a severity: low, medium, high or critical")
	case w.Kind != WhenFound && w.Severity != "":
		return errors.New("only found has a severity")
	}
	return nil
}

// MemberHop is one member of a group, pinned with the hop into the group:
// the member's step (FlowHop: Node, Name, Runner, Rule, InLoop when the
// group sits in a loop; the host resolves Location as for any hop) and its
// lane position. Members start when the group's progress makes them ready,
// never through their own edge, so FlowHop.Auto is unused here. Lanes are
// derived from After: a member without After heads a lane.
type MemberHop struct {
	FlowHop
	// After is the member this one follows in its lane ("" = lane head).
	After string `json:"after,omitempty"`
	// When is the condition on After (nil = done).
	When *When `json:"when,omitempty"`
	// Optional members never fail or block the group.
	Optional bool `json:"optional,omitempty"`
}

// GroupHop is the group part of a hop into a group (FlowHop.Group): every
// member in the group's body order, the lead and the group's settings.
type GroupHop struct {
	Members []MemberHop `json:"members"`
	// Lead is the member the group stands for where one step is named: its
	// runner is the hop into the group's Runner, and its run gives the join
	// run its place (location, step mode, loop state). It is the code
	// member when that member heads a lane, else the first lane head in
	// body order (a lane head always runs).
	Lead   string      `json:"lead"`
	Policy GroupPolicy `json:"policy"`
}

// Member returns the member on node.
func (g GroupHop) Member(node string) (MemberHop, bool) {
	for _, m := range g.Members {
		if m.Node == node {
			return m, true
		}
	}
	return MemberHop{}, false
}

// JoinRunner is the runner of the group's join run: findings when a member
// reviews (the join hands on the union of their findings), else code when
// a member changes code (it hands on the revision), else answer.
func (g GroupHop) JoinRunner() Runner {
	switch {
	case slices.ContainsFunc(g.Members, func(m MemberHop) bool { return m.Runner == Findings }):
		return Findings
	case slices.ContainsFunc(g.Members, func(m MemberHop) bool { return m.Runner == Code }):
		return Code
	}
	return Answer
}

// Lane is the member on node and the members it follows, nearest first, up
// to its lane head. It is the one walk along a lane: flow.Validate refuses
// lanes that close a cycle or follow a member outside the group, and the
// walk still ends there on a pinned hop that does (each member once).
func (g GroupHop) Lane(node string) []MemberHop {
	var out []MemberHop
	for m, ok := g.Member(node); ok && len(out) < len(g.Members); m, ok = g.Member(m.After) {
		if slices.ContainsFunc(out, func(o MemberHop) bool { return o.Node == m.Node }) {
			break
		}
		out = append(out, m)
		if m.After == "" {
			break
		}
	}
	return out
}

// LaneHead is the lane head the member on node follows: node itself for a
// head; a broken chain ends at the last member it reached.
func (g GroupHop) LaneHead(node string) string {
	lane := g.Lane(node)
	if len(lane) == 0 {
		return node
	}
	return lane[len(lane)-1].Node
}

// GroupRef places a run in one execution of a group (FlowRef.Group): the
// group node and name, the execution id every run of that execution
// shares, the group's pinned members, lead and settings and, on a member,
// the group's outcome hops (Exits).
//
// ID is the id of the run that entered the group (the predecessor of its
// lane heads and of its join run); later members, retries and refinements
// of a member keep it. It is empty when the run that entered is unknown
// (no predecessor).
type GroupRef struct {
	Node string `json:"node"`
	Name string `json:"name,omitempty"`
	ID   string `json:"id,omitempty"`
	GroupHop
	// Exits are the group's outcome hops (done, changes_requested,
	// failed), pinned on every member so the join run (NewJoin) follows
	// them; the join run carries them as its own FlowRef.Hops and not
	// here.
	Exits map[Outcome]FlowHop `json:"exits,omitempty"`
}

// IsMember reports whether the run on f is a member of a group execution.
// Members never follow a hop of their own: their group's join run does.
func (f *FlowRef) IsMember() bool {
	return f != nil && f.Group != nil && f.Node != f.Group.Node
}

// IsJoin reports whether the run on f is a group's join run (NewJoin): on
// the group node itself, in its execution.
func (f *FlowRef) IsJoin() bool {
	return f != nil && f.Group != nil && f.Node == f.Group.Node
}

// mapMembers returns members with fn applied to each member's step hop.
func mapMembers(members []MemberHop, fn func(FlowHop) FlowHop) []MemberHop {
	if members == nil {
		return nil
	}
	out := make([]MemberHop, len(members))
	for i, m := range members {
		if m.When != nil {
			w := *m.When
			m.When = &w
		}
		m.FlowHop = fn(m.FlowHop)
		out[i] = m
	}
	return out
}

// mapHops returns hops with fn applied to each (nil stays nil).
func mapHops(hops map[Outcome]FlowHop, fn func(FlowHop) FlowHop) map[Outcome]FlowHop {
	if hops == nil {
		return nil
	}
	out := make(map[Outcome]FlowHop, len(hops))
	for o, h := range hops {
		out[o] = fn(h)
	}
	return out
}

// clone copies the ref (nil stays nil) so the copy shares nothing with g
// at its top level (members and exits are copied).
func (g *GroupRef) clone() *GroupRef {
	if g == nil {
		return nil
	}
	c := *g
	same := func(h FlowHop) FlowHop { return h }
	c.Members = mapMembers(g.Members, same)
	c.Exits = mapHops(g.Exits, same)
	return &c
}
