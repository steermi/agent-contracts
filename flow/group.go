package flow

import (
	"cmp"
	"slices"

	"github.com/steermi/agent-contracts/activity"
)

// Groups: a block whose skill steps (members) run at the same time, in
// lanes, and join into one result. Members are agent steps listed in the
// group's Body; they have no edges and no triggers: the group is entered and
// left through its own edges (outcomes done, changes_requested, failed). A
// member may follow another member of the same group (After, When), which
// makes lanes: chains with one parent per member. A group may be a loop body
// entry (it counts as one); groups never nest and hold no loops.

// GroupOf returns the group whose body holds key.
func (g Graph) GroupOf(key string) (Node, bool) {
	for _, n := range g.Nodes {
		if n.Type == NodeGroup && slices.Contains(n.Body, key) {
			return n, true
		}
	}
	return Node{}, false
}

// Lead is the member a group stands for where one step is named
// (activity.GroupHop.Lead): its code member when that member heads a lane,
// else its first lane head in body order ("" for a node that is not a
// group with members). A lane head always runs (no when can skip it), so
// the group's join run always has a run to take its place from; the
// group's revision still comes from the code member wherever it sits
// (activity.NewJoin).
func (r Resolved) Lead(group string) string {
	n, ok := r.Node(group)
	if !ok || n.Type != NodeGroup {
		return ""
	}
	return r.leadOf(n.Body, r.Runner)
}

func (g Graph) leadOf(body []string, runner func(string) activity.Runner) string {
	head := func(k string) bool {
		m, ok := g.Node(k)
		return ok && m.After == ""
	}
	if i := slices.IndexFunc(body, func(k string) bool { return head(k) && runner(k).ChangesCode() }); i >= 0 {
		return body[i]
	}
	if i := slices.IndexFunc(body, head); i >= 0 {
		return body[i]
	}
	return ""
}

// groupCanRequestChanges reports whether a member can send the group back
// (its changes_requested outcome): a findings member, or a code member
// that requires human acceptance.
func (r Resolved) groupCanRequestChanges(n Node) bool {
	return slices.ContainsFunc(n.Body, func(k string) bool {
		m, ok := r.Node(k)
		switch {
		case !ok:
			return false
		case r.Runner(k) == activity.Findings:
			return true
		case r.Runner(k) == activity.Code:
			return m.Requires.Acceptance
		}
		return false
	})
}

// groupHop pins a group's members, lead and settings for a hop into it (or
// a member's ref). Members inside a loop's group are InLoop.
func (r Resolved) groupHop(n Node) *activity.GroupHop {
	_, inLoop := r.LoopOf(n.Key)
	out := &activity.GroupHop{Lead: r.Lead(n.Key), Members: make([]activity.MemberHop, 0, len(n.Body))}
	if n.Group != nil {
		out.Policy = *n.Group
	}
	for _, k := range n.Body {
		m, ok := r.Node(k)
		if !ok {
			continue
		}
		mh := activity.MemberHop{
			FlowHop:  activity.FlowHop{Node: k, Name: cmp.Or(m.Name, m.Key), Runner: r.Runner(k), Rule: m.Location, InLoop: inLoop},
			After:    m.After,
			Optional: m.Optional,
		}
		if m.When != nil {
			w := *m.When
			mh.When = &w
		}
		out.Members = append(out.Members, mh)
	}
	return out
}

// validateGroup checks a group node and its members against these rules:
// 1..MaxGroupMembers agent members, each in one group; settings; at least
// one required member; at most one member that changes code and one that
// always runs locally; a findings member next to a code member only after
// it in its lane; lanes (After) inside the group and acyclic; When only on
// a member that follows another, found and clean only after findings.
func (r Resolved) validateGroup(n Node, keys map[string]Node, groupOf map[string]string, lim Limits, add adder) {
	if len(n.Body) == 0 || len(n.Body) > lim.MaxGroupMembers {
		add(IssueGroupSize, n.Key, "body", "a group holds 1 to %d skills", lim.MaxGroupMembers)
	}
	if p := n.Group; p != nil && len(n.Body) > 0 {
		if p.MaxParallel < 0 || p.MaxParallel > len(n.Body) {
			add(IssueGroupPolicy, n.Key, "group", "at most at once is 1 to %d (0 = every member)", len(n.Body))
		}
		if !p.Rerun.Valid() {
			add(IssueGroupPolicy, n.Key, "group", "rerun is all")
		}
	}
	members := map[string]Node{}
	for _, b := range n.Body {
		m, ok := keys[b]
		switch {
		case !ok:
			add(IssueGroupMemberKind, n.Key, "body", "unknown step %q", b)
			continue
		case m.Type != NodeAgent:
			add(IssueGroupMemberKind, n.Key, "body", "only skill steps go inside a group")
			continue
		case groupOf[b] != "":
			add(IssueGroupMemberTwice, n.Key, "body", "%q is already inside group %q", b, groupOf[b])
			continue
		}
		groupOf[b] = n.Key
		members[b] = m
	}
	if len(members) == 0 {
		return
	}
	required, code, local := 0, 0, 0
	for _, b := range n.Body {
		m, ok := members[b]
		if !ok {
			continue
		}
		if !m.Optional {
			required++
		}
		if r.Runner(b).ChangesCode() {
			code++
		}
		if m.Location == activity.RuleLocal {
			local++
		}
		r.validateMemberLane(n, m, members, add)
	}
	if required == 0 {
		add(IssueGroupRequired, n.Key, "body", "a group needs at least one required skill")
	}
	if code > 1 {
		add(IssueGroupCode, n.Key, "body", "a group holds at most one skill that changes code")
	}
	if local > 1 {
		add(IssueGroupLocal, n.Key, "body", "at most one skill in a group runs locally")
	}
	// Lanes are chains: a member reached twice closes a cycle.
	for _, b := range n.Body {
		if m, ok := members[b]; !ok || m.After == b {
			continue // reported as following itself
		}
		if _, cycle := lane(members, b); cycle {
			add(IssueGroupLaneCycle, b, "after", "a lane cannot follow itself")
		}
	}
	if code == 1 {
		// A review next to a build must review the build's revision: it
		// runs after the code member in its lane.
		for _, b := range n.Body {
			if _, ok := members[b]; !ok || r.Runner(b) != activity.Findings {
				continue
			}
			if !r.afterCode(b, members) {
				add(IssueGroupReviewOrder, b, "after", "a review in a group with a build runs after the build in its lane")
			}
		}
	}
}

// validateMemberLane checks one member's After and When.
func (r Resolved) validateMemberLane(group, m Node, members map[string]Node, add adder) {
	switch {
	case m.After == "":
	case m.After == m.Key:
		add(IssueGroupAfterSelf, m.Key, "after", "a skill cannot follow itself")
	default:
		if _, ok := members[m.After]; !ok {
			add(IssueGroupAfterUnknown, m.Key, "after", "%q is not a skill of group %q", m.After, group.Key)
		}
	}
	// Optional members never fail the group: a required member after an
	// optional one would be skipped as lane_failed when it fails, so it
	// runs always or is optional too.
	if p, ok := members[m.After]; ok && p.Optional && !m.Optional && m.When.OrDefault().Kind != activity.WhenAlways {
		add(IssueGroupOptionalOrder, m.Key, "after", "a required skill cannot follow an optional one unless it runs always")
	}
	if m.When == nil {
		return
	}
	if m.After == "" {
		add(IssueGroupWhenWithoutAfter, m.Key, "when", "only a skill that follows another has a condition")
		return
	}
	if err := m.When.Validate(); err != nil {
		add(IssueGroupWhenSeverity, m.Key, "when", "%s", err.Error())
		return
	}
	if k := m.When.Kind; (k == activity.WhenFound || k == activity.WhenClean) && r.Runner(m.After) != "" && r.Runner(m.After) != activity.Findings {
		add(IssueGroupWhenNotReview, m.Key, "when", "%s follows a review only; %q is not one", k, m.After)
	}
}

// afterCode reports whether the code member precedes key in key's lane.
func (r Resolved) afterCode(key string, members map[string]Node) bool {
	before, _ := lane(members, key)
	return len(before) > 1 && slices.ContainsFunc(before[1:], func(k string) bool { return r.Runner(k).ChangesCode() })
}

// lane is key and the members it follows, nearest first (the one walk
// along a lane while validating; activity.GroupHop.Lane walks pinned
// ones): it ends at a lane head, at an After naming no member, or where a
// member comes round again (cycle).
func lane(members map[string]Node, key string) (out []string, cycle bool) {
	for k := key; k != ""; k = members[k].After {
		if slices.Contains(out, k) {
			return out, true
		}
		if _, ok := members[k]; !ok {
			break
		}
		out = append(out, k)
	}
	return out, false
}

// validateGroupMembership checks what only group members have (Optional,
// After, When) and what they may not have (triggers, a loop besides their
// group, being the start).
func validateGroupMembership(nodes []Node, groupOf, loopOf map[string]string, add adder) {
	for _, n := range nodes {
		group := groupOf[n.Key]
		if group == "" {
			if n.Optional {
				add(IssueGroupOutside, n.Key, "optional", "only skills inside a group are optional")
			}
			if n.After != "" {
				add(IssueGroupOutside, n.Key, "after", "only skills inside a group follow another skill")
			}
			if n.When != nil {
				add(IssueGroupOutside, n.Key, "when", "only skills inside a group have a condition")
			}
			continue
		}
		if len(n.Triggers) > 0 || len(n.PageTriggers) > 0 {
			add(IssueGroupTriggers, n.Key, "triggers", "a skill inside group %q starts with its group, not from a trigger", group)
		}
		if l := loopOf[n.Key]; l != "" {
			add(IssueGroupAndLoop, n.Key, "body", "%q is inside both group %q and loop %q", n.Key, group, l)
		}
	}
}

// requireGroup locks a required group p (from the inherited flow) as
// Validate's required check locks a step: n keeps p's settings and each
// member keeps its type, skill, lane (after, when) and optional setting.
func requireGroup(parent Graph, p, n Node, keys map[string]Node, add adder) {
	if deref(n.Group) != deref(p.Group) {
		add("", p.Key, "required", "a required group keeps its settings")
		return
	}
	for _, b := range p.Body {
		pm, okP := parent.Node(b)
		m, ok := keys[b]
		if !okP || !ok {
			continue // the body check and validateGroup report missing members
		}
		if m.Type != pm.Type || m.Skill != pm.Skill || m.Optional != pm.Optional || m.After != pm.After || deref(m.When) != deref(pm.When) {
			add("", b, "required", "a skill of required group %q keeps its skill, lane and optional setting", p.Key)
		}
	}
}
