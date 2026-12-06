package activity

import (
	"fmt"
	"slices"
	"time"
)

// Group runtime: which members of one execution of a group may start, which
// are skipped, and, once every member finished or was skipped, the group's
// join run (NewJoin): a run of its own on the group node that holds the
// combined result (the union of findings, the revision, the group's cost
// and outcome) and follows the group's outcome hops like any run. A person
// may stop an execution (StopGroup) or resume its stalled progress
// (ResumeGroup); GroupState.Check is the one rule for both and for retrying
// or refining a member of a stopped execution (CheckGroup finds the
// execution a run belongs to). GroupState.MemberSuccessor and PlaceMembers
// place the members a host starts.

// GroupMember is one member of a join run's record (Join.Members).
type GroupMember struct {
	Node   string `json:"node"`
	Runner Runner `json:"runner"`
	// RunID is the member's current run (the latest of its retries and
	// refinements); empty when the member was skipped.
	RunID string `json:"run_id,omitempty"`
	// Outcome is the member's outcome for the group (memberOutcome): its
	// run's outcome, with failed for a failed, cancelled or inconclusive
	// run and for a code run whose required checks failed. Empty when
	// skipped.
	Outcome  Outcome `json:"outcome,omitempty"`
	Skipped  bool    `json:"skipped,omitempty"`
	Optional bool    `json:"optional,omitempty"`
	// Cost is what the member's runs spent in this execution (every
	// attempt, each run's cost less the cost of the run it followed).
	Cost float64 `json:"cost,omitempty"`
}

// Join is what a join run holds besides what every run holds (Run.Join).
// The rest of the group's result is the run's own: Findings are the union
// of every lane's final findings (each with its Sources; Advisory when no
// required lane holds it), Outputs the revision (the code member's
// repository outputs, else the entering run's), Checks the checks recorded
// for it, Cost the chain's cost after the group.
type Join struct {
	// Outcome is the group's: done, changes_requested or failed
	// (GroupStateOf).
	Outcome Outcome `json:"outcome"`
	// Members lists every member in the group's body order.
	Members []GroupMember `json:"members"`
	// Dismissed are the upstream findings a later member of a lane
	// dismissed, with its reason (LaneFindings).
	Dismissed []DismissedFinding `json:"dismissed,omitempty"`
	// Answers holds one handoff per answer member that did not fail.
	Answers []Handoff `json:"answers,omitempty"`
	// Basis is the member runs the join stands for (GroupState.Basis at
	// NewJoin): a member run changing since makes the host join again
	// (GroupState.Rejoin).
	Basis string `json:"basis"`
	// StoppedBy is the person who stopped the execution (GroupState.
	// StoppedBy); a stopped group joins as failed.
	StoppedBy string `json:"stopped_by,omitempty"`
}

// changedCode reports whether a code member ran and did not fail (the join
// run's Outputs are then its revision).
func (j *Join) changedCode() bool {
	return j != nil && slices.ContainsFunc(j.Members, func(m GroupMember) bool {
		return m.Runner == Code && m.RunID != "" && m.Outcome != OutcomeFailed
	})
}

// FollowedBy reports whether an open (not terminal) run of runs follows r
// as its successor (PredecessorID). It is the host's "superseded" fact
// (DecisionFence.Superseded) for a run outside a group execution. A
// group's members are followed by their join run through the group, never
// by PredecessorID: MemberSuperseded is their fact.
func FollowedBy(runs []Run, r Run) bool {
	return slices.ContainsFunc(runs, func(n Run) bool { return !n.Terminal() && n.PredecessorID == r.ID })
}

// ActedOn reports whether a group's join run j was acted on: a run of runs
// follows it (any state: one that finished or was cancelled still means the
// group's outcome was followed), or a person decided on it. An acted-on
// join stands for good (GroupState.Rejoin) and fences its members
// (MemberSuperseded).
func ActedOn(runs []Run, j Run) bool {
	return len(j.Decisions) > 0 || len(j.StepDecisions) > 0 ||
		slices.ContainsFunc(runs, func(n Run) bool { return n.PredecessorID == j.ID })
}

// MemberSuperseded reports whether r is a member run of a group execution
// among runs whose join run was acted on (GroupState.JoinActed): the flow
// moved past the group, so a new attempt or a decision on a member could
// only spend or contradict the outcome that was followed.
func MemberSuperseded(runs []Run, r Run) bool {
	if !r.Flow.IsMember() {
		return false
	}
	s, ok := GroupExecution(runs, r.Flow.Group.ID)
	return ok && s.JoinActed
}

// memberOutcome is a member run's outcome for its group, ok false while it
// has none. A failed, cancelled or inconclusive run fails (a review that
// assessed nothing in a loop is exhausted; members leave through the
// group). A code member has no failed-check round of its own inside a
// group, looped or not: a failed required check fails the member, and the
// lane stops there (a person may retry the member); pending checks keep it
// working.
func memberOutcome(r Run) (Outcome, bool) {
	if r.State == Failed || r.State == Cancelled {
		return OutcomeFailed, true
	}
	if r.State == Waiting && r.Blocker == BlockerRepairLimit {
		// Created at the chain's round or budget limit: nobody may spend
		// more on it, so it fails for its group instead of holding it.
		return OutcomeFailed, true
	}
	switch o := r.Outcome(); o {
	case "":
		return "", false
	case OutcomeRepeat:
		if r.ChecksFailed() {
			return OutcomeFailed, true
		}
		return "", false
	case OutcomeExhausted:
		return OutcomeFailed, true
	default:
		return o, true
	}
}

// SkipReason is why GroupStateOf skipped a member.
type SkipReason string

const (
	// SkipCondition: the member it follows ran, and its When did not hold
	// (or its After names no member).
	SkipCondition SkipReason = "condition"
	// SkipLaneFailed: the lane failed before it (the member it follows
	// failed, or was skipped after a failure).
	SkipLaneFailed SkipReason = "lane_failed"
	// SkipAfterSkipped: the member it follows was skipped and its When is
	// not always.
	SkipAfterSkipped SkipReason = "after_skipped"
	// SkipStopped: the execution was stopped before the member started.
	SkipStopped SkipReason = "stopped"
)

// MemberState is one member of a GroupState.
type MemberState struct {
	MemberHop
	// LaneHead is the lane head the member follows (GroupHop.LaneHead).
	LaneHead string
	// Runs are every run of the member in the execution (in the order
	// given); Current is its latest attempt (the run no other run of the
	// member follows), nil without one.
	Runs    []Run
	Current *Run
	// Ready: it has no run, its condition holds and a parallel slot is
	// free (Policy.MaxParallel): the host starts it now. Waiting: the same
	// but every slot is taken. Neither once the execution stopped.
	Ready, Waiting bool
	Skipped        bool
	SkipReason     SkipReason
	// Finished: decided for the group: an outcome, or skipped.
	Finished bool
	// Outcome is the member's outcome for the group (memberOutcome), ""
	// while it has none.
	Outcome Outcome
	// Cost is what the member's runs spent in the execution (each run's
	// cost less the cost of the run it followed).
	Cost float64

	evaluated bool
}

// GroupState is where one execution of a group stands (GroupStateOf).
type GroupState struct {
	// Entered is the run that entered the group; Ref the execution's
	// pinned group (node, name, members, lead, settings), its ID Entered's.
	Entered Run
	Ref     GroupRef
	// Members are every member in the group's body order.
	Members []MemberState
	// Complete: every member finished or was skipped (a stopped execution:
	// every member that started finished); its join run (NewJoin) holds
	// the result.
	Complete bool
	// StoppedBy is the person who stopped the execution (StopGroup: a
	// current attempt carries Run.GroupStoppedBy), "" otherwise. A stopped
	// execution starts no member (those that never started are skipped,
	// SkipStopped) and joins as failed once the started ones finished.
	StoppedBy string
	// Joined is the execution's join run (its latest one nobody
	// withdrew), nil before the group joined.
	Joined *Run
	// JoinActed: Joined was acted on (ActedOn). Set by GroupExecution,
	// which sees every run of the subject; GroupStateOf alone leaves it
	// false.
	JoinActed bool
}

// Stopped reports an execution a person stopped.
func (s GroupState) Stopped() bool { return s.StoppedBy != "" }

// Stalled reports an execution whose progress the host left to a person
// (f.GroupStalled: its latest progress paused or failed) while members are
// still ready to start, neither joined nor stopped: the owner may resume it
// (ResumeGroup) and views show the stall.
func (s GroupState) Stalled(f HostFacts) bool {
	return f.GroupStalled && len(s.Ready()) > 0 && s.Joined == nil && !s.Stopped()
}

// Ceiling is what member run r may spend when it executes: the chain's
// budget (r.Policy.MaxCost) less what the execution spent (the entering
// run's cost and every member's spend), split evenly across the members
// still to run (every member not finished or skipped: working, ready,
// waiting for a slot or for the member it follows; r counted once). A
// member starting later never gets what a running one may still spend,
// so parallel members together stay within one budget. ≤ 0 when nothing
// is left (not split).
func (s GroupState) Ceiling(r Run) float64 {
	left := r.Policy.MaxCost - s.Entered.Cost
	toRun := 0
	counted := false
	for _, m := range s.Members {
		left -= m.Cost
		if !m.Finished {
			toRun++
			counted = counted || r.Flow != nil && m.Node == r.Flow.Node
		}
	}
	if !counted {
		toRun++
	}
	if left <= 0 {
		return left
	}
	return left / float64(toRun)
}

// Lanes are the members grouped by the lane head they follow (heads in
// body order, each lane in body order): a lane that branches lists both
// branches (MemberHop.After draws them).
func (s GroupState) Lanes() [][]MemberState {
	var lanes [][]MemberState
	index := map[string]int{} // lane head → index in lanes
	for _, m := range s.Members {
		i, seen := index[m.LaneHead]
		if !seen {
			i = len(lanes)
			index[m.LaneHead] = i
			lanes = append(lanes, nil)
		}
		lanes[i] = append(lanes[i], m)
	}
	return lanes
}

// MemberResult is a member's outcome and cost for the group: the join
// run's record when it lists the member, else the member's own so far.
func (s GroupState) MemberResult(m MemberState) (Outcome, float64) {
	if s.Joined != nil && s.Joined.Join != nil {
		members := s.Joined.Join.Members
		if i := slices.IndexFunc(members, func(g GroupMember) bool { return g.Node == m.Node }); i >= 0 {
			return members[i].Outcome, members[i].Cost
		}
	}
	return m.Outcome, m.Cost
}

// Basis identifies the execution's member runs as they stand: every
// member run (each attempt) at its version, in no particular order. A join
// run records it (Join.Basis); hosts may key their own progress on it.
func (s GroupState) Basis() string {
	var parts []string
	for _, m := range s.Members {
		for _, r := range m.Runs {
			parts = append(parts, fmt.Sprintf("%s:%d", r.ID, r.Version))
		}
	}
	slices.Sort(parts)
	return Digest(parts)
}

// Member returns the state of the member on node.
func (s GroupState) Member(node string) (MemberState, bool) {
	for _, m := range s.Members {
		if m.Node == node {
			return m, true
		}
	}
	return MemberState{}, false
}

// Ready are the members to start now, in body order.
func (s GroupState) Ready() []MemberHop {
	var out []MemberHop
	for _, m := range s.Members {
		if m.Ready {
			out = append(out, m.MemberHop)
		}
	}
	return out
}

// Currents are the current attempts of every member that has one, in body
// order.
func (s GroupState) Currents() []Run {
	var out []Run
	for _, m := range s.Members {
		if m.Current != nil {
			out = append(out, *m.Current)
		}
	}
	return out
}

// Open are the current member runs a stop cancels: not terminal and not a
// submission awaiting a decision (that one is finished).
func (s GroupState) Open() []Run {
	return slices.DeleteFunc(s.Currents(), func(r Run) bool { return r.Terminal() || r.State == Submitted && r.Blocker == "" })
}

// Predecessor is the run the member on node starts after: the current run
// of the nearest member before it in its lane that ran (the chain carries
// its context), else the run that entered the group.
func (s GroupState) Predecessor(node string) Run {
	lane := s.Ref.Lane(node)
	for i := 1; i < len(lane); i++ {
		if st, ok := s.Member(lane[i].Node); ok && st.Current != nil {
			return *st.Current
		}
	}
	return s.Entered
}

// MemberSuccessor is the follow-up that starts member m (one of Ready)
// after the run it follows (Predecessor): on m's node, at m's pinned
// location (hosts resolve its rule first) else the predecessor's, with the
// step mode the group was entered with and, for a lane head, the feedback
// the entering decision gave the other heads. Like every member it starts
// at once in the cloud and waits for its developer on the machine
// (SuccessorRun.Start). Hosts plan it like any successor of the
// predecessor (flow.Resolved.RefVia places it in this execution) and
// apply PlaceMembers under their lock.
func (s GroupState) MemberSuccessor(m MemberHop) SuccessorRun {
	pred := s.Predecessor(m.Node)
	out := SuccessorRun{Runner: m.Runner, Location: pred.Location, StepMode: pred.StepMode, Node: m.Node}
	if m.Location.Valid() {
		out.Location = m.Location
	}
	for _, st := range s.Members {
		if i := slices.IndexFunc(st.Runs, func(r Run) bool { return r.PredecessorID == s.Entered.ID }); i >= 0 {
			out.StepMode = st.Runs[i].StepMode
			if m.After == "" {
				out.Feedback = st.Runs[i].Feedback
			}
			break
		}
	}
	return out.member()
}

// PlaceMembers applies a group's placement rule to the follow-ups a host
// creates in one mutation (their requests, in order), under its subject
// lock: at most one member of an execution runs on the developer's
// machine (one local launch per person and work item). A member request
// placed locally moves to the cloud, and starts at once (Request.Start),
// when the current attempt of another member of its execution ran or runs
// locally (submitted and completed ones too; a failed or cancelled one
// frees the machine), or a request before it in qs for another member
// does; a retry of the local member stays local. runs are the subject's
// runs; a request outside a group execution (Flow.IsMember false) is
// returned as it is. A request whose Location it changed was placed by
// the group's rule (the flow's placement, not a person's choice).
func PlaceMembers(runs []Run, qs []Request) []Request {
	out := slices.Clone(qs)
	taken := map[string][]string{} // execution → member nodes on the machine
	read := map[string]bool{}
	for i := range out {
		q := &out[i]
		if !q.Flow.IsMember() {
			continue
		}
		id := q.Flow.Group.ID
		if !read[id] {
			read[id] = true
			if s, ok := GroupExecution(runs, id); ok {
				for _, r := range s.Currents() {
					if r.Location == Local && r.State != Failed && r.State != Cancelled {
						taken[id] = append(taken[id], r.Flow.Node)
					}
				}
			}
		}
		if q.Location != Local {
			continue
		}
		if slices.ContainsFunc(taken[id], func(node string) bool { return node != q.Flow.Node }) {
			q.Location, q.Start = Cloud, true
			continue
		}
		taken[id] = append(taken[id], q.Flow.Node)
	}
	return out
}

// entryHeads are the lane heads a hop into a group starts after r: the
// members ready in an execution r enters (no member ran yet, so
// Policy.MaxParallel bounds them), in body order.
func (r Run) entryHeads(hop FlowHop) []MemberHop {
	return GroupStateOf(r, nil, GroupRef{Node: hop.Node, Name: hop.Name, GroupHop: *hop.Group}).Ready()
}

// GroupExecution is execution id (GroupRef.ID) among a subject's runs, any
// order: GroupStateOf of its entering run (the run with that id) and its
// runs, oldest first, with the group its first member pinned. false when
// the entering run or every member is missing.
func GroupExecution(runs []Run, id string) (GroupState, bool) {
	if id == "" {
		return GroupState{}, false
	}
	var entered *Run
	var group []Run
	for i, r := range runs {
		if r.ID == id {
			entered = &runs[i]
		}
		if r.Flow != nil && r.Flow.Group != nil && r.Flow.Group.ID == id {
			group = append(group, r)
		}
	}
	slices.SortStableFunc(group, func(l, r Run) int { return l.CreatedAt.Compare(r.CreatedAt) })
	i := slices.IndexFunc(group, func(r Run) bool { return r.Flow.IsMember() })
	if entered == nil || i < 0 {
		return GroupState{}, false
	}
	s := GroupStateOf(*entered, group, *group[i].Flow.Group)
	s.JoinActed = s.Joined != nil && ActedOn(runs, *s.Joined)
	return s, true
}

// CheckGroup is the rule of r's group execution (GroupState.Check) for
// command t, r being one of the subject's runs; nil when r is not a run of
// an execution among them. Hosts call it under their subject lock for
// every command on a run, on top of the run's own guard (Apply,
// Successor).
func CheckGroup(runs []Run, a Actor, r Run, t CommandType, f HostFacts) error {
	if r.Flow == nil || r.Flow.Group == nil {
		return nil
	}
	s, ok := GroupExecution(runs, r.Flow.Group.ID)
	if !ok {
		return nil
	}
	return s.Check(a, r, t, f)
}

// GroupStateOf is where one execution of a group stands: every member's
// runs, condition and outcome, the members that may start now, whether
// the group is complete or stopped, and its join run. It is pure.
//
// entered is the run that entered the group (GroupRef.ID is its id; the
// lane heads and the join run follow it). runs are any runs of the
// subject; only those of the execution count (FlowRef.Group.ID is
// entered's id): member runs, any order, a member's current run being its
// latest attempt (the one no other run of that member follows), and its
// join runs (the latest one not cancelled is Joined). ref is the pinned
// group (FlowRef.Group of any member, or the hop into the group with its
// node); State.Ref is ref with entered's id.
//
// Lanes: a member without After heads a lane and may start at once. A
// member with After waits until the member it follows has finished (an
// outcome, or skipped: skipped counts as finished), then starts when its
// When holds: always in any case, skipped parent included; otherwise the
// parent must have run: done when it did not fail; found when the lane's
// final findings so far (LaneFindings up to that member) hold one at or
// above When.Severity; clean when they hold none at or above the blocking
// bar (that member's loop's, LoopPolicy.Blocking). A member whose condition
// does not hold is skipped; so a skip or a failure skips the rest of the
// lane up to the next always. Other lanes carry on. Policy.MaxParallel
// bounds how many members work at once (ready plus started and
// unfinished). A stopped execution has no ready member; its unstarted
// members are skipped (SkipStopped).
//
// A member created at the chain's round or budget limit (Waiting,
// BlockerRepairLimit) fails for the group. The outcome (NewJoin): failed
// when the execution was stopped, or a required member failed, or was
// skipped after a failure in its lane; else changes_requested when a
// required lane's final findings hold one at or above the bar, or a
// required member that is not a findings step (a code step whose
// acceptance was sent back) has changes_requested; else done. A lane is
// the path from a lane head to a member no other member follows; it is
// required when a required member on it ran, and its final findings are
// LaneFindings over its runs (every member's verdicts apply, an optional
// follower's dismissals included). Optional members never fail the group.
func GroupStateOf(entered Run, runs []Run, ref GroupRef) GroupState {
	ref = *ref.clone()
	ref.ID = entered.ID
	hop := ref.GroupHop
	out := GroupState{Entered: entered, Ref: ref, Members: make([]MemberState, len(hop.Members))}
	states := make(map[string]*MemberState, len(hop.Members))
	for i, m := range hop.Members {
		out.Members[i] = MemberState{MemberHop: m, LaneHead: hop.LaneHead(m.Node)}
		states[m.Node] = &out.Members[i]
	}
	for i, r := range runs {
		if r.Flow == nil || r.Flow.Group == nil || r.Flow.Group.ID != entered.ID {
			continue
		}
		if r.Flow.IsJoin() {
			if r.State != Cancelled && (out.Joined == nil || !r.CreatedAt.Before(out.Joined.CreatedAt)) {
				out.Joined = &runs[i]
			}
			continue
		}
		if s, ok := states[r.Flow.Node]; ok {
			s.Runs = append(s.Runs, r)
		}
	}
	// Cost: every attempt's spend, from the cost of the run it followed.
	costs := map[string]float64{entered.ID: entered.Cost}
	for _, s := range states {
		s.Current = currentRun(s.Runs)
		for _, r := range s.Runs {
			costs[r.ID] = r.Cost
		}
	}
	for _, s := range out.Members {
		if s.Current != nil && s.Current.GroupStoppedBy != "" {
			out.StoppedBy = s.Current.GroupStoppedBy
		}
	}
	for _, s := range states {
		for _, r := range s.Runs {
			from, ok := costs[r.PredecessorID]
			if !ok {
				from = entered.Cost
			}
			s.Cost += max(r.Cost-from, 0) // a run never spends less than nothing
		}
	}
	for i := range out.Members {
		out.Members[i].evaluate(states)
	}
	active := 0
	for _, s := range out.Members {
		if s.Current != nil && !s.Finished {
			active++
		}
	}
	slots := hop.Policy.Parallel(len(hop.Members)) - active
	open := false
	for i := range out.Members {
		s := &out.Members[i]
		switch {
		case s.Ready:
			open = true
			if slots > 0 && !out.Stopped() {
				slots--
			} else {
				s.Ready, s.Waiting = false, !out.Stopped()
			}
		case !s.Finished:
			open = true
		}
	}
	if out.Stopped() {
		// A stopped execution starts nothing more: members that never
		// started are skipped, and it joins (as failed) once the members
		// that did have finished.
		open = false
		for i := range out.Members {
			s := &out.Members[i]
			switch {
			case s.Current == nil && !s.Finished:
				s.Ready, s.Waiting = false, false
				s.Finished, s.Skipped, s.SkipReason = true, true, SkipStopped
			case !s.Finished:
				open = true
			}
		}
	}
	out.Complete = !open
	return out
}

// evaluate decides s's condition, readiness and outcome (GroupStateOf);
// the member it follows first. Each member once, so a pinned lane that
// closes a cycle ends.
func (s *MemberState) evaluate(states map[string]*MemberState) {
	if s.evaluated {
		return
	}
	s.evaluated = true
	skip := func(reason SkipReason) { s.Finished, s.Skipped, s.SkipReason = true, true, reason }
	if s.After != "" {
		parent, ok := states[s.After]
		if !ok {
			skip(SkipCondition)
			return
		}
		parent.evaluate(states)
		always := s.When.OrDefault().Kind == WhenAlways
		switch {
		case !parent.Finished:
			return
		case parent.Skipped && !always:
			if parent.SkipReason == SkipLaneFailed {
				skip(SkipLaneFailed)
			} else {
				skip(SkipAfterSkipped)
			}
			return
		}
		if met, failed := whenMet(s.When.OrDefault(), parent, states); !met {
			if failed {
				skip(SkipLaneFailed)
			} else {
				skip(SkipCondition)
			}
			return
		}
	}
	if s.Current == nil {
		s.Ready = true
		return
	}
	s.Outcome, s.Finished = memberOutcome(*s.Current)
}

// currentRun is a member's latest attempt: the run no other run of the
// member follows (the last such in runs), nil without runs.
func currentRun(runs []Run) *Run {
	for i := len(runs) - 1; i >= 0; i-- {
		if !slices.ContainsFunc(runs, func(o Run) bool { return o.PredecessorID == runs[i].ID }) {
			return &runs[i]
		}
	}
	return nil
}

// whenMet decides a member's condition on parent, which has an outcome.
// failed reports a condition that failed because the parent failed.
func whenMet(w When, parent *MemberState, states map[string]*MemberState) (met, failed bool) {
	if w.Kind == WhenAlways {
		return true, false
	}
	if parent.Outcome == OutcomeFailed {
		return false, true
	}
	switch w.Kind {
	case WhenFound:
		kept, _ := LaneFindings(parent.laneRuns(states))
		return AnyAtOrAbove(kept, w.Severity), false
	case WhenClean:
		kept, _ := LaneFindings(parent.laneRuns(states))
		return !slices.ContainsFunc(kept, parent.Current.loopPolicy().blocks), false
	}
	return true, false
}

// laneOf is s and the members it follows, nearest first: the states of
// GroupHop.Lane.
func (s *MemberState) laneOf(states map[string]*MemberState) []*MemberState {
	var out []*MemberState
	for _, m := range (GroupHop{Members: memberHops(states)}).Lane(s.Node) {
		out = append(out, states[m.Node])
	}
	return out
}

// memberHops are the hops of states (any order: GroupHop.Lane follows
// After, never the order).
func memberHops(states map[string]*MemberState) []MemberHop {
	out := make([]MemberHop, 0, len(states))
	for _, s := range states {
		out = append(out, s.MemberHop)
	}
	return out
}

// laneRuns is the lane up to s, oldest first: the current runs of the
// members from its head to s that ran.
func (s *MemberState) laneRuns(states map[string]*MemberState) []Run {
	var out []Run
	for _, m := range s.laneOf(states) {
		if m.Current != nil && !m.Skipped {
			out = append(out, *m.Current)
		}
	}
	slices.Reverse(out)
	return out
}

// Check is the rule for the commands a group execution decides on top of
// its runs' own guard, for the run r a person acts on (the host checks it
// under its subject lock and AllowedCommands renders from it):
//
//   - StopGroup: a person while the execution neither joined nor stopped
//     and something is open, every open member admitting StopGroup for a
//     (the host then applies it to each of them);
//   - ResumeGroup: the run's owner, while the execution is Stalled (the
//     host then starts the ready members);
//   - Retry, Refine, DismissFinding and ResolveFinding on a member:
//     ErrStale once its join run was acted on (JoinActed: the flow moved
//     past the group); Retry and Refine also ErrConflict once the
//     execution stopped (a new attempt could only spend).
//
// Any other command is the run's alone (nil).
func (s GroupState) Check(a Actor, r Run, t CommandType, f HostFacts) error {
	switch t {
	case StopGroup:
		if !a.Human() {
			return ErrForbidden
		}
		open := s.Open()
		if s.Stopped() || s.Joined != nil || len(open) == 0 {
			return ErrConflict
		}
		for _, m := range open {
			if err := m.guard(a, Command{Type: StopGroup}); err != nil {
				return err
			}
		}
	case ResumeGroup:
		if !a.Human() || a.UserID != r.OwnerID {
			return ErrForbidden
		}
		if !s.Stalled(f) {
			return ErrConflict
		}
	case Retry, Refine, DismissFinding, ResolveFinding:
		if r.Flow.IsMember() && s.JoinActed {
			// The flow moved past the group: the outcome that was followed
			// stays the group's.
			return ErrStale
		}
		if (t == Retry || t == Refine) && s.Stopped() {
			return ErrConflict
		}
	}
	return nil
}

// AllowedCommands lists the controls a person may use now on r, a run of
// the execution (a member or its join run): r's own (Run.AllowedCommands)
// that Check admits, then StopGroup and ResumeGroup when Check admits them.
func (s GroupState) AllowedCommands(a Actor, r Run, f HostFacts) []CommandType {
	out := slices.DeleteFunc(r.AllowedCommands(a, f), func(t CommandType) bool { return s.Check(a, r, t, f) != nil })
	if !a.Human() {
		return out
	}
	for _, t := range []CommandType{StopGroup, ResumeGroup} {
		if s.Check(a, r, t, f) == nil {
			out = append(out, t)
		}
	}
	return out
}

// lead is the current run of the group's lead, else of the first member
// that has one; nil when none ran.
func (s GroupState) lead() *Run {
	if m, ok := s.Member(s.Ref.Lead); ok && m.Current != nil {
		return m.Current
	}
	for _, m := range s.Members {
		if m.Current != nil {
			return m.Current
		}
	}
	return nil
}

// NewJoin creates the join run of a complete execution: a submitted run on
// the group node with id, following the run that entered the group
// (PredecessorID), whose outcome is the group's and whose hops are the
// group's exits (GroupRef.Exits). Its runner is GroupHop.JoinRunner; its
// owner, subject, inputs, location, step mode, policy and loop state are
// the lead's current run's (the loop state the group was entered with). It
// holds the result (Join): Findings the union, Outputs the revision,
// Checks its checks, Cost the chain's cost after the group (the entering
// run's plus every member's spend), Round and Generation the furthest a
// member reached. It never executes (no capabilities).
//
// previous is the join run it replaces (nil for the first, see Rejoin):
// people's notes on its findings (dismissals, answers) carry over to the
// same findings (by fingerprint). It is pure; ErrValidation when s is not
// complete or no member ran.
func NewJoin(id string, s GroupState, previous *Run) (Run, error) {
	lead := s.lead()
	if id == "" || !s.Complete || lead == nil || lead.Flow == nil || lead.Flow.Group == nil {
		return Run{}, ErrValidation
	}
	group := lead.Flow.Group.clone()
	exits := group.Exits
	group.Exits = nil
	ref := &FlowRef{VersionID: lead.Flow.VersionID, Node: group.Node, Hops: exits, Rule: lead.Flow.Rule, Arm: lead.Flow.Arm, Group: group}
	if l := lead.Flow.Loop; l != nil {
		loop := *l
		loop.Fingerprints = slices.Clone(l.Fingerprints)
		loop.Ledger = cloneLedger(l.Ledger)
		ref.Loop = &loop
	}
	runner := s.Ref.JoinRunner()
	now := time.Now().UTC()
	j := Run{
		ID: id, OrgID: lead.OrgID, ProjectID: lead.ProjectID, WorkItemID: lead.WorkItemID, Subject: lead.Subject,
		Runner: runner, State: Submitted, Version: 1, Generation: lead.Generation,
		InputDigest: lead.InputDigest, Inputs: slices.Clone(lead.Inputs), OwnerID: lead.OwnerID, CandidateAuthorID: lead.CandidateAuthorID,
		Location: lead.Location, Origin: "flow", RootID: lead.RootID, PredecessorID: s.Entered.ID,
		Prompt: Identity, OutputContract: string(runner) + "/1", Capabilities: CapabilitySet{},
		Policy: lead.Policy, StepMode: lead.StepMode, Flow: ref,
		ProjectTeamID: lead.ProjectTeamID, ProjectOwnershipVersion: lead.ProjectOwnershipVersion,
		CreatedAt: now, UpdatedAt: now,
	}
	s.result(&j)
	if previous != nil {
		for i, f := range j.Findings {
			if k := slices.IndexFunc(previous.Findings, func(o Finding) bool { return o.fingerprint() == f.fingerprint() }); k >= 0 {
				j.Findings[i].DismissalReason, j.Findings[i].Resolution = previous.Findings[k].DismissalReason, previous.Findings[k].Resolution
			}
		}
	}
	return j, nil
}

// Rejoin reports whether the join run j no longer stands for the
// execution and the host replaces it (cancels it as its inputs changed,
// then NewJoin with j as previous when s is complete): a member run
// changed since j joined (its Join.Basis: a retry reopened the group, a
// late check or cost, a decision on a member) while nobody decided on j.
// Once the group's outcome was acted on (ActedOn: a run follows j in any
// state, or a person decided on it), j stays.
func (s GroupState) Rejoin(j Run) bool {
	if s.JoinActed || len(j.Decisions) > 0 || len(j.StepDecisions) > 0 {
		return false
	}
	return !s.Complete || j.Join == nil || j.Join.Basis != s.Basis()
}

// result fills a join run's result from a complete execution (NewJoin).
func (s GroupState) result(j *Run) {
	states := make(map[string]*MemberState, len(s.Members))
	for i := range s.Members {
		states[s.Members[i].Node] = &s.Members[i]
	}
	policy := LoopPolicy{}
	if j.Flow.Loop != nil {
		policy = j.Flow.Loop.LoopPolicy
	}
	g := &Join{Basis: s.Basis(), StoppedBy: s.StoppedBy}
	j.Findings, g.Dismissed = unionFindings(s.Members, states)
	j.Cost = s.Entered.Cost
	failed, requested := false, false
	for _, st := range s.Members {
		m := GroupMember{Node: st.Node, Runner: st.Runner, Optional: st.Optional, Skipped: st.Skipped, Cost: st.Cost}
		j.Cost += m.Cost
		if !st.Skipped && st.Current != nil {
			m.RunID, m.Outcome = st.Current.ID, st.Outcome
			j.Generation = max(j.Generation, st.Current.Generation)
			j.Round = max(j.Round, st.Current.Round)
			switch {
			case st.Runner == Answer && st.Outcome != OutcomeFailed:
				g.Answers = append(g.Answers, HandoffOf(*st.Current, st.Name))
			case st.Runner == Code && st.Outcome != OutcomeFailed:
				j.Outputs = repositoryRefs(st.Current.Outputs)
				j.Checks = slices.Clone(st.Current.Checks)
			}
		}
		if !st.Optional {
			failed = failed || m.Outcome == OutcomeFailed || st.SkipReason == SkipLaneFailed
			requested = requested || st.Runner != Findings && m.Outcome == OutcomeChangesRequested
		}
		g.Members = append(g.Members, m)
	}
	if !g.changedCode() {
		// The group's input revision: the entering run's.
		j.Outputs = repositoryRefs(s.Entered.Outputs)
		j.Checks = slices.Clone(s.Entered.Checks)
	}
	switch {
	case failed || s.Stopped():
		g.Outcome = OutcomeFailed
	case slices.ContainsFunc(j.Findings, policy.blocks) || requested:
		g.Outcome = OutcomeChangesRequested
	default:
		g.Outcome = OutcomeDone
	}
	j.Join = g
}

func repositoryRefs(outputs []OutputRef) []OutputRef {
	var out []OutputRef
	for _, o := range outputs {
		if o.Kind == RefRepository {
			out = append(out, o)
		}
	}
	return out
}

// unionFindings merges every lane's final findings (one lane per member
// that no other member follows, from its head): deduplicated by
// fingerprint with the runs that reported each (Finding.Sources: the run
// that added it to its lane), in lane order, Advisory unless a lane
// holding it is required (a required member on it ran); an id already
// taken by another finding is renamed. Dismissed findings are listed once
// per dismissing run, and only when no other lane (a branch of the same
// lane) kept them.
func unionFindings(order []MemberState, states map[string]*MemberState) (findings []Finding, dismissed []DismissedFinding) {
	followed := map[string]bool{}
	for _, s := range order {
		followed[s.After] = true
	}
	for _, m := range order {
		if followed[m.Node] {
			continue
		}
		leaf := states[m.Node]
		required := slices.ContainsFunc(leaf.laneOf(states), func(s *MemberState) bool { return !s.Optional && !s.Skipped && s.Current != nil })
		runs := leaf.laneRuns(states)
		// The run that added each kept finding: the first prefix that
		// holds its id.
		source := map[string]string{}
		var kept []Finding
		var gone []DismissedFinding
		for i := range runs {
			kept, gone = LaneFindings(runs[:i+1])
			for _, f := range kept {
				if _, ok := source[f.ID]; !ok {
					source[f.ID] = runs[i].ID
				}
			}
		}
		for _, d := range gone {
			if !slices.ContainsFunc(dismissed, func(o DismissedFinding) bool { return o.ID == d.ID && o.RunID == d.RunID }) {
				dismissed = append(dismissed, d)
			}
		}
		for _, f := range kept {
			src := source[f.ID]
			if i := slices.IndexFunc(findings, func(o Finding) bool { return o.Fingerprint == f.Fingerprint }); i >= 0 {
				if !slices.Contains(findings[i].Sources, src) {
					findings[i].Sources = append(findings[i].Sources, src)
				}
				findings[i].Advisory = findings[i].Advisory && !required
				continue
			}
			if slices.ContainsFunc(findings, func(o Finding) bool { return o.ID == f.ID }) {
				f.ID = laneID(src, f.ID)
			}
			f.Sources, f.Advisory = []string{src}, !required
			findings = append(findings, f)
		}
	}
	// A finding one branch dismissed and another kept is kept.
	dismissed = slices.DeleteFunc(dismissed, func(d DismissedFinding) bool {
		return slices.ContainsFunc(findings, func(f Finding) bool { return f.Fingerprint == d.fingerprint() })
	})
	return findings, dismissed
}
