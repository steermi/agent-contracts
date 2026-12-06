package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// joinedFixture is the fixture execution complete and joined (j1), with
// the subject's runs: the entering run, every member and the join.
func joinedFixture(t *testing.T) (runs []Run, join Run) {
	t.Helper()
	runs = []Run{
		gEntered(),
		reviewed(gRun("s1", "sec", Findings, "e1", 1), highF),
		reviewed(gRun("d1", "deep", Findings, "s1", 1)),
		reviewed(gRun("c1", "cr", Findings, "e1", 1)),
		answered(gRun("n1", "notes", Answer, "e1", 1)),
	}
	s, ok := GroupExecution(runs, "e1")
	require.True(t, ok)
	require.True(t, s.Complete)
	join, err := NewJoin("j1", s, nil)
	require.NoError(t, err)
	return append(runs, join), join
}

// successor is the step after the group: a run following the join.
func successor(join Run, state State) Run {
	return Run{ID: "next", Runner: Code, State: state, OwnerID: "owner", PredecessorID: join.ID}
}

func TestActedOn(t *testing.T) {
	j := Run{ID: "j1"}
	for _, tc := range []struct {
		name string
		runs []Run
		join Run
		want bool
	}{
		{"nothing follows", nil, j, false},
		{"an open follower", []Run{{ID: "n", PredecessorID: "j1", State: Ready}}, j, true},
		{"a completed follower", []Run{{ID: "n", PredecessorID: "j1", State: Completed}}, j, true},
		{"a cancelled follower", []Run{{ID: "n", PredecessorID: "j1", State: Cancelled}}, j, true},
		{"another run's follower", []Run{{ID: "n", PredecessorID: "x", State: Ready}}, j, false},
		{"decided on", nil, Run{ID: "j1", Decisions: []Decision{{}}}, true},
		{"step decided on", nil, Run{ID: "j1", StepDecisions: []StepDecision{{Node: "owner", Outcome: OutcomeApproved}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ActedOn(tc.runs, tc.join))
		})
	}
}

// B1: once the step after the group finished, a member that changes no
// longer replaces the join (which would start that step again).
func TestRejoin_AfterSuccessorCompleted_Stays(t *testing.T) {
	runs, join := joinedFixture(t)
	runs = append(runs, successor(join, Completed))
	late := runs[3]
	late.Cost, late.Version = 4, late.Version+1
	runs[3] = late

	s, ok := GroupExecution(runs, "e1")
	require.True(t, ok)
	assert.True(t, s.JoinActed)
	assert.False(t, s.Rejoin(join), "the group's outcome was acted on: the join stays")
}

func TestRejoin_BeforeActedOn_StillReplaces(t *testing.T) {
	runs, join := joinedFixture(t)
	late := runs[3]
	late.Cost, late.Version = 4, late.Version+1
	runs[3] = late

	s, ok := GroupExecution(runs, "e1")
	require.True(t, ok)
	assert.False(t, s.JoinActed)
	assert.True(t, s.Rejoin(join))
}

// B2: members are fenced once the join was acted on.
func TestCheck_MemberAfterJoinActed_Stale(t *testing.T) {
	owner := Actor{OrgID: "o", UserID: "owner", Role: "member"}
	runs, join := joinedFixture(t)
	member := runs[3]
	for _, cmd := range []CommandType{Retry, Refine, DismissFinding, ResolveFinding} {
		require.NoError(t, CheckGroup(runs, owner, member, cmd, HostFacts{}), "%s before the join was acted on", cmd)
	}
	runs = append(runs, successor(join, Completed))
	for _, cmd := range []CommandType{Retry, Refine, DismissFinding, ResolveFinding} {
		require.ErrorIs(t, CheckGroup(runs, owner, member, cmd, HostFacts{}), ErrStale, "%s after the join was acted on", cmd)
	}
	require.NoError(t, CheckGroup(runs, owner, join, DismissFinding, HostFacts{}), "the join itself is not fenced by its group")
}

func TestMemberSuperseded(t *testing.T) {
	runs, join := joinedFixture(t)
	member := runs[3]
	assert.False(t, MemberSuperseded(runs, member), "nothing follows the join")
	runs = append(runs, successor(join, Running))
	assert.True(t, MemberSuperseded(runs, member))
	assert.False(t, MemberSuperseded(runs, join), "the join is not a member")
	assert.False(t, MemberSuperseded(runs, gEntered()), "outside the execution")
}

// B5: a member created at the round or budget limit waits for nobody: it
// fails for its group, so the group still joins.
func TestGroupStateOf_RepairLimitMember_Fails(t *testing.T) {
	hop := gHop(0)
	limited := func(id, node string, runner Runner) Run {
		r := gRun(id, node, runner, "e1", 20)
		r.State, r.Blocker = Waiting, BlockerRepairLimit
		return r
	}
	runs := []Run{limited("s1", "sec", Findings), limited("c1", "cr", Findings), limited("n1", "notes", Answer)}
	s := GroupStateOf(gEntered(), runs, gRef(hop))
	m, _ := s.Member("sec")
	assert.True(t, m.Finished)
	assert.Equal(t, OutcomeFailed, m.Outcome)
	require.True(t, s.Complete)
	j, err := NewJoin("j1", s, nil)
	require.NoError(t, err)
	assert.Equal(t, OutcomeFailed, j.Join.Outcome)
}

// D1: a stopped group joins as failed once no member is open; members
// that never started are skipped as stopped.
func TestStoppedGroup_JoinsFailed(t *testing.T) {
	stopped := gRun("s1", "sec", Findings, "e1", 1)
	stopped.State, stopped.GroupStoppedBy = Cancelled, "owner"
	runs := []Run{stopped, reviewed(gRun("c1", "cr", Findings, "e1", 1))}
	s := GroupStateOf(gEntered(), runs, gRef(gHop(0)))
	assert.True(t, s.Stopped())
	assert.Empty(t, s.Ready())
	require.True(t, s.Complete, "nothing is open")
	notes, _ := s.Member("notes")
	assert.True(t, notes.Skipped)
	assert.Equal(t, SkipStopped, notes.SkipReason)
	deep, _ := s.Member("deep")
	assert.True(t, deep.Skipped)

	j, err := NewJoin("j1", s, nil)
	require.NoError(t, err)
	assert.Equal(t, OutcomeFailed, j.Join.Outcome)
	assert.Equal(t, "owner", j.Join.StoppedBy)
	assert.Equal(t, OutcomeFailed, j.Outcome())
}

func TestStoppedGroup_OpenMember_NotComplete(t *testing.T) {
	stopped := gRun("s1", "sec", Findings, "e1", 1)
	stopped.State, stopped.GroupStoppedBy = Cancelled, "owner"
	runs := []Run{stopped, gRun("c1", "cr", Findings, "e1", 1)} // still running
	s := GroupStateOf(gEntered(), runs, gRef(gHop(0)))
	assert.True(t, s.Stopped())
	assert.False(t, s.Complete)
}

// B8: once a stopped group joined, the run that entered it is followed by
// the join, so a person cannot enter the group again from it (which would
// mix a new attempt into the stopped execution and clear the stop).
func TestStopGroup_NoReentryAfterJoin(t *testing.T) {
	stopped := gRun("s1", "sec", Findings, "e1", 1)
	stopped.State, stopped.GroupStoppedBy = Cancelled, "owner"
	runs := []Run{gEntered(), stopped, reviewed(gRun("c1", "cr", Findings, "e1", 1))}
	s, ok := GroupExecution(runs, "e1")
	require.True(t, ok)
	j, err := NewJoin("j1", s, nil)
	require.NoError(t, err)
	runs = append(runs, j)
	assert.True(t, FollowedBy(runs, gEntered()), "the join follows the entering run")
	s, _ = GroupExecution(runs, "e1")
	assert.True(t, s.Stopped(), "the stop holds")
	require.NotNil(t, s.Joined)
}

// B3, D2: one budget per execution, split across the members working now.
func TestGroupState_Ceiling(t *testing.T) {
	entered := gEntered()
	entered.Cost = 17
	member := func(id, node string, state State, cost float64) Run {
		r := gRun(id, node, Findings, "e1", cost)
		r.State, r.Policy = state, Policy{MaxCost: 20}
		return r
	}
	hop := gHop(0)
	hop.Members = hop.Members[2:3] // Code review
	hop.Members = append(hop.Members, MemberHop{FlowHop: FlowHop{Node: "x", Runner: Findings, Location: Cloud}})
	for _, tc := range []struct {
		name string
		runs []Run
		want float64
	}{
		{"two ready members share what is left", []Run{member("c1", "cr", Ready, 17), member("x1", "x", Ready, 17)}, 1.5},
		{"one finished, one running", []Run{reviewed(member("c1", "cr", Ready, 18)), member("x1", "x", Running, 17)}, 2},
		{"spent", []Run{member("c1", "cr", Running, 19), member("x1", "x", Running, 18.5)}, -0.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := GroupStateOf(entered, tc.runs, gRef(hop))
			assert.InDelta(t, tc.want, s.Ceiling(tc.runs[1]), 1e-9)
		})
	}
}

// I2: members that start at different times still share one budget: a
// member's share counts every member still to run, so a later lane
// member never gets what a running one may still spend.
func TestGroupState_Ceiling_StaggeredStarts(t *testing.T) {
	entered := gEntered()
	entered.Cost = 17
	hop := GroupHop{Members: []MemberHop{
		{FlowHop: FlowHop{Node: "a", Runner: Findings, Location: Cloud}},
		{FlowHop: FlowHop{Node: "b", Runner: Findings, Location: Cloud}},
		{FlowHop: FlowHop{Node: "f", Runner: Findings, Location: Cloud}, After: "a"},
	}}
	run := func(id, node, pred string, state State, cost float64) Run {
		r := gRun(id, node, Findings, pred, cost)
		r.State, r.Policy = state, Policy{MaxCost: 20}
		return r
	}
	a, b := run("a1", "a", "e1", Ready, 17), run("b1", "b", "e1", Ready, 17)
	s := GroupStateOf(entered, []Run{a, b}, gRef(hop))
	head := s.Ceiling(a)
	assert.InDelta(t, 1, head, 1e-9, "three members still to run share 3")

	// a spends its whole share and finishes; b still runs and may spend its
	// share; f gets only what that leaves.
	a = reviewed(run("a1", "a", "e1", Ready, 17+head))
	b = run("b1", "b", "e1", Running, 17)
	f := run("f1", "f", "a1", Ready, 17+head)
	s = GroupStateOf(entered, []Run{a, b, f}, gRef(hop))
	follower := s.Ceiling(f)
	assert.LessOrEqual(t, head+head+follower, 3+1e-9, "the group never spends more than it had")
}
