package flow_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/steermi/agent-contracts/activity"
	"github.com/steermi/agent-contracts/flow"
	"github.com/steermi/agent-contracts/skill"
)

// groupSkills resolves the stored skills of the group fixtures by id.
func groupSkills(id string) (skill.Result, bool) {
	switch id {
	case "sec", "deep", "migr", "cr", "rev":
		return skill.ResultFindings, true
	case "notes", "label":
		return skill.ResultAnswer, true
	case "fix":
		return skill.ResultCode, true
	}
	return "", false
}

func resolveGroup(t *testing.T, g flow.Graph) flow.Resolved {
	t.Helper()
	r, issues := g.Resolve(groupSkills)
	require.Empty(t, issues)
	return r
}

// groupGraph: Plan → [loop: Build → {Security review → Deep review (found
// high) ‖ Migration review (optional) ‖ Code review ‖ Release notes
// (optional)}] → In review → End; changes requested goes back to Build.
func groupGraph() flow.Graph {
	return flow.Graph{
		Start: "plan",
		Nodes: []flow.Node{
			{Key: "plan", Type: flow.NodeAgent, Name: "Plan", Skill: "steermi:plan"},
			{Key: "quality", Type: flow.NodeLoop, Name: "Build and check", Body: []string{"build", "checks"},
				Loop: &activity.LoopPolicy{MaxIterations: 3, StopBelow: activity.High, Advance: activity.LoopAdvanceAuto}},
			{Key: "build", Type: flow.NodeAgent, Name: "Build", Skill: "steermi:build"},
			{Key: "checks", Type: flow.NodeGroup, Name: "Checks", Body: []string{"sec", "deep", "migr", "cr", "notes"},
				Group: &activity.GroupPolicy{MaxParallel: 3}},
			{Key: "sec", Type: flow.NodeAgent, Name: "Security review", Skill: "sec", Location: activity.RuleCloud},
			{Key: "deep", Type: flow.NodeAgent, Name: "Deep security review", Skill: "deep", After: "sec",
				When: &activity.When{Kind: activity.WhenFound, Severity: activity.High}},
			{Key: "migr", Type: flow.NodeAgent, Name: "Migration review", Skill: "migr", Optional: true},
			{Key: "cr", Type: flow.NodeAgent, Name: "Code review", Skill: "cr"},
			{Key: "notes", Type: flow.NodeAgent, Name: "Release notes", Skill: "notes", Optional: true,
				Context: &activity.ContextSettings{Inputs: activity.ContextSummary}},
			{Key: "in_review", Type: flow.NodeStatus, Name: "In review", Status: &activity.StatusTarget{Category: "in_review"}},
			{Key: "owner", Type: flow.NodeApproval, Name: "Needs a decision"},
			{Key: "end", Type: flow.NodeEnd, Name: "End"},
		},
		Edges: []flow.Edge{
			{From: "plan", To: "quality", On: activity.OutcomeDone, Start: flow.ModeAsk},
			{From: "build", To: "checks", On: activity.OutcomeDone},
			{From: "checks", To: "build", On: activity.OutcomeChangesRequested},
			{From: "checks", To: "in_review", On: activity.OutcomeDone},
			{From: "checks", To: "owner", On: activity.OutcomeFailed},
			{From: "quality", To: "owner", On: activity.OutcomeExhausted},
			{From: "in_review", To: "end", On: activity.OutcomeDone},
		},
	}
}

// entryGroupGraph: Build → [loop: {Fix ‖ Review after Fix ‖ Notes}]; the
// group is the loop's only entry and its changes requested starts the next
// round.
func entryGroupGraph() flow.Graph {
	return flow.Graph{
		Start: "plan",
		Nodes: []flow.Node{
			{Key: "plan", Type: flow.NodeAgent, Name: "Plan", Skill: "steermi:plan"},
			{Key: "rounds", Type: flow.NodeLoop, Body: []string{"team"}, Loop: &activity.LoopPolicy{MaxIterations: 3}},
			{Key: "team", Type: flow.NodeGroup, Name: "Team", Body: []string{"notes", "fix", "rev"}},
			{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
			{Key: "fix", Type: flow.NodeAgent, Skill: "fix"},
			{Key: "rev", Type: flow.NodeAgent, Skill: "rev", After: "fix"},
			{Key: "end", Type: flow.NodeEnd},
		},
		Edges: []flow.Edge{
			{From: "plan", To: "rounds", On: activity.OutcomeDone, Start: flow.ModeAuto},
			{From: "team", To: "team", On: activity.OutcomeChangesRequested},
			{From: "team", To: "end", On: activity.OutcomeDone},
			{From: "rounds", To: "end", On: activity.OutcomeExhausted},
		},
	}
}

func TestGroupFlowsAreValid(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	require.NoError(t, g.Validate(flow.Options{}))
	checks, _ := g.Node("checks")
	assert.Equal(t, []activity.Outcome{activity.OutcomeDone, activity.OutcomeChangesRequested, activity.OutcomeFailed}, g.Outcomes(checks))
	assert.Equal(t, "sec", g.Lead("checks"), "no code member: the first lane head leads")
	assert.Equal(t, activity.Findings, g.Runner("checks"), "a group runs as its lead")
	assert.Equal(t, activity.Findings, g.Runner("deep"), "members resolve like any step")
	assert.Empty(t, g.Lead("build"))

	loop, ok := g.LoopOf("deep")
	require.True(t, ok, "a member is in its group's loop")
	assert.Equal(t, "quality", loop.Key)
	group, ok := g.GroupOf("deep")
	require.True(t, ok)
	assert.Equal(t, "checks", group.Key)
	_, ok = g.GroupOf("build")
	assert.False(t, ok)

	e := resolveGroup(t, entryGroupGraph())
	require.NoError(t, e.Validate(flow.Options{}))
	assert.Equal(t, "fix", e.Lead("team"), "the code member leads")
	assert.Equal(t, activity.Code, e.Runner("team"))
}

func TestGroupLeadIsALaneHead(t *testing.T) {
	graph := func(body []string, nodes ...flow.Node) flow.Graph {
		return flow.Graph{
			Start: "plan",
			Nodes: append([]flow.Node{
				{Key: "plan", Type: flow.NodeAgent, Skill: "steermi:plan"},
				{Key: "team", Type: flow.NodeGroup, Body: body},
				{Key: "end", Type: flow.NodeEnd},
			}, nodes...),
			Edges: []flow.Edge{
				{From: "plan", To: "team", On: activity.OutcomeDone},
				{From: "team", To: "end", On: activity.OutcomeDone},
			},
		}
	}
	// The code member follows the notes: it may be skipped, so the first
	// lane head leads, even when a follower comes first in body order.
	g := resolveGroup(t, graph([]string{"fix", "notes", "label"},
		flow.Node{Key: "fix", Type: flow.NodeAgent, Skill: "fix", After: "notes"},
		flow.Node{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
		flow.Node{Key: "label", Type: flow.NodeAgent, Skill: "label"}))
	require.NoError(t, g.Validate(flow.Options{}))
	assert.Equal(t, "notes", g.Lead("team"), "a code member that follows another never leads")
	assert.Equal(t, activity.Answer, g.Runner("team"), "the group runs as its lead")
	hop, ok := g.Next("plan", activity.OutcomeDone)
	require.True(t, ok)
	assert.Equal(t, "notes", g.Hop(hop).Group.Lead)
	fixRef, ok := g.RefVia("v1", "fix", &activity.Run{ID: "n1", Runner: activity.Answer}, activity.Next)
	require.True(t, ok)
	assert.True(t, fixRef.IsMember())
	assert.Empty(t, fixRef.Hops, "members pin no hops")
	assert.Contains(t, fixRef.Group.Exits, activity.OutcomeDone, "the group's exits ride on every member")

	// A code member heading a lane still leads, wherever it sits.
	h := resolveGroup(t, graph([]string{"notes", "fix", "rev"},
		flow.Node{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
		flow.Node{Key: "fix", Type: flow.NodeAgent, Skill: "fix"},
		flow.Node{Key: "rev", Type: flow.NodeAgent, Skill: "rev", After: "fix"}))
	assert.Equal(t, "fix", h.Lead("team"))
}

func TestGroupOutcomes(t *testing.T) {
	answers := flow.Graph{
		Start: "plan",
		Nodes: []flow.Node{
			{Key: "plan", Type: flow.NodeAgent, Skill: "steermi:plan"},
			{Key: "both", Type: flow.NodeGroup, Body: []string{"notes", "label"}},
			{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
			{Key: "label", Type: flow.NodeAgent, Skill: "label"},
			{Key: "end", Type: flow.NodeEnd},
		},
		Edges: []flow.Edge{
			{From: "plan", To: "both", On: activity.OutcomeDone, Start: flow.ModeAuto},
			{From: "both", To: "end", On: activity.OutcomeDone},
		},
	}
	r := resolveGroup(t, answers)
	require.NoError(t, r.Validate(flow.Options{}), "an auto edge into a group is valid")
	both, _ := r.Node("both")
	assert.Equal(t, []activity.Outcome{activity.OutcomeDone, activity.OutcomeFailed}, r.Outcomes(both), "answers cannot send a group back")

	answers.Edges = append(answers.Edges, flow.Edge{From: "both", To: "plan", On: activity.OutcomeChangesRequested})
	assertIssue(t, resolveGroup(t, answers).Validate(flow.Options{}), `both.edges: group both has no "changes_requested" outcome`)

	// A code member that requires acceptance can send the group back.
	answers.Nodes = append(answers.Nodes, flow.Node{Key: "fix", Type: flow.NodeAgent, Skill: "fix", Requires: flow.Requirements{Acceptance: true}})
	answers.Nodes[1].Body = append(answers.Nodes[1].Body, "fix")
	r = resolveGroup(t, answers)
	both, _ = r.Node("both")
	assert.Contains(t, r.Outcomes(both), activity.OutcomeChangesRequested)
}

// assertIssue requires an issue "node.field: message" (graph issues
// "field: message") that starts with want: the exact node and field and the
// rule's message.
func assertIssue(t *testing.T, err error, want string) {
	t.Helper()
	require.ErrorIs(t, err, flow.ErrInvalid)
	var issues flow.Issues
	require.True(t, errors.As(err, &issues))
	for _, i := range issues {
		if strings.HasPrefix(flow.Issues{i}.Error(), flow.ErrInvalid.Error()+": "+want) {
			return
		}
	}
	t.Errorf("no issue %q in %s", want, issues.Error())
}

func TestGroupValidation(t *testing.T) {
	member := func(g *flow.Graph, key, skillID string) {
		g.Nodes = append(g.Nodes, flow.Node{Key: key, Type: flow.NodeAgent, Skill: skillID})
		node(g, "checks").Body = append(node(g, "checks").Body, key)
	}
	tests := []struct {
		name string
		edit func(*flow.Graph)
		opt  flow.Options
		want string // "node.field: message prefix"; "" = valid
	}{
		{"members within the configured limit", func(g *flow.Graph) {}, flow.Options{Limits: flow.Limits{MaxGroupMembers: 5}}, ""},
		{"more members than the configured limit", func(g *flow.Graph) {}, flow.Options{Limits: flow.Limits{MaxGroupMembers: 4}}, "checks.body: a group holds 1 to 4 skills"},
		{"more members than the default", func(g *flow.Graph) {
			for _, k := range []string{"m1", "m2", "m3", "m4", "m5", "m6"} {
				member(g, k, "cr")
			}
		}, flow.Options{}, "checks.body: a group holds 1 to 10 skills"},
		{"eleven members allowed by the limit", func(g *flow.Graph) {
			for _, k := range []string{"m1", "m2", "m3", "m4", "m5", "m6"} {
				member(g, k, "cr")
			}
		}, flow.Options{Limits: flow.Limits{MaxGroupMembers: 11}}, ""},
		{"empty group", func(g *flow.Graph) {
			node(g, "checks").Body = nil
			g.Nodes = g.Nodes[:4]
			g.Nodes = append(g.Nodes, flow.Node{Key: "in_review", Type: flow.NodeStatus, Status: &activity.StatusTarget{Category: "in_review"}},
				flow.Node{Key: "owner", Type: flow.NodeApproval}, flow.Node{Key: "end", Type: flow.NodeEnd})
		}, flow.Options{}, "checks.body: a group holds 1 to 10 skills"},
		{"unknown member", func(g *flow.Graph) { node(g, "checks").Body[0] = "nope" }, flow.Options{}, "checks.body: unknown step \"nope\""},
		{"group inside a group", func(g *flow.Graph) {
			g.Nodes = append(g.Nodes, flow.Node{Key: "inner", Type: flow.NodeGroup, Body: []string{"x"}}, flow.Node{Key: "x", Type: flow.NodeAgent, Skill: "cr"})
			node(g, "checks").Body = append(node(g, "checks").Body, "inner")
		}, flow.Options{}, "checks.body: only skill steps go inside a group"},
		{"loop inside a group", func(g *flow.Graph) { node(g, "checks").Body = append(node(g, "checks").Body, "quality") }, flow.Options{}, "checks.body: only skill steps go inside a group"},
		{"member of two groups", func(g *flow.Graph) {
			g.Nodes = append(g.Nodes, flow.Node{Key: "other", Type: flow.NodeGroup, Body: []string{"cr"}})
			g.Edges = append(g.Edges, flow.Edge{From: "plan", To: "other", On: activity.OutcomeFailed})
		}, flow.Options{}, "other.body: \"cr\" is already inside group \"checks\""},
		{"member also in the loop", func(g *flow.Graph) { node(g, "quality").Body = append(node(g, "quality").Body, "cr") }, flow.Options{}, "cr.body: \"cr\" is inside both group \"checks\" and loop \"quality\""},
		{"member listed twice", func(g *flow.Graph) { node(g, "checks").Body = append(node(g, "checks").Body, "cr") }, flow.Options{}, "checks.body: \"cr\" is already inside group \"checks\""},
		{"at most at once within members", func(g *flow.Graph) { node(g, "checks").Group.MaxParallel = 5 }, flow.Options{}, ""},
		{"at most at once zero is every member", func(g *flow.Graph) { node(g, "checks").Group.MaxParallel = 0 }, flow.Options{}, ""},
		{"at most at once above members", func(g *flow.Graph) { node(g, "checks").Group.MaxParallel = 6 }, flow.Options{}, "checks.group: at most at once is 1 to 5"},
		{"negative at most at once", func(g *flow.Graph) { node(g, "checks").Group.MaxParallel = -1 }, flow.Options{}, "checks.group: at most at once is 1 to 5"},
		{"rerun all", func(g *flow.Graph) { node(g, "checks").Group.Rerun = activity.GroupRerunAll }, flow.Options{}, ""},
		{"rerun blocking is not available yet", func(g *flow.Graph) { node(g, "checks").Group.Rerun = "blocking" }, flow.Options{}, "checks.group: rerun is all"},
		{"group settings on a step", func(g *flow.Graph) { node(g, "build").Group = &activity.GroupPolicy{MaxParallel: 2} }, flow.Options{}, "build.group: only groups have group settings"},
		{"loop settings on a group", func(g *flow.Graph) { node(g, "checks").Loop = &activity.LoopPolicy{MaxIterations: 1} }, flow.Options{}, "checks.loop: only loops have stop conditions"},
		{"skill on a group", func(g *flow.Graph) { node(g, "checks").Skill = "cr" }, flow.Options{}, "checks.type: only agent steps have a skill"},
		{"location on a group", func(g *flow.Graph) { node(g, "checks").Location = activity.RuleCloud }, flow.Options{}, "checks.location: only agent steps have a location"},
		{"every member optional", func(g *flow.Graph) {
			for _, k := range []string{"sec", "deep", "cr"} {
				node(g, k).Optional = true
			}
		}, flow.Options{}, "checks.body: a group needs at least one required skill"},
		{"two code members", func(g *flow.Graph) {
			member(g, "fix1", "fix")
			member(g, "fix2", "fix")
		}, flow.Options{}, "checks.body: a group holds at most one skill that changes code"},
		{"review next to a build, not after it", func(g *flow.Graph) { member(g, "fix", "fix") }, flow.Options{}, "sec.after: a review in a group with a build runs after the build"},
		{"reviews after the build in their lanes", func(g *flow.Graph) {
			member(g, "fix", "fix")
			for _, k := range []string{"sec", "migr", "cr"} {
				node(g, k).After = "fix"
			}
		}, flow.Options{}, ""},
		{"two local members", func(g *flow.Graph) {
			node(g, "cr").Location = activity.RuleLocal
			node(g, "notes").Location = activity.RuleLocal
		}, flow.Options{}, "checks.body: at most one skill in a group runs locally"},
		{"one local member", func(g *flow.Graph) { node(g, "cr").Location = activity.RuleLocal }, flow.Options{}, ""},
		{"after an unknown member", func(g *flow.Graph) { node(g, "cr").After = "nope" }, flow.Options{}, "cr.after: \"nope\" is not a skill of group \"checks\""},
		{"after a step outside the group", func(g *flow.Graph) { node(g, "cr").After = "build" }, flow.Options{}, "cr.after: \"build\" is not a skill of group \"checks\""},
		{"after itself", func(g *flow.Graph) { node(g, "cr").After = "cr" }, flow.Options{}, "cr.after: a skill cannot follow itself"},
		{"lane cycle", func(g *flow.Graph) { node(g, "sec").After = "deep" }, flow.Options{}, "sec.after: a lane cannot follow itself"},
		{"lanes of three", func(g *flow.Graph) { node(g, "cr").After = "deep" }, flow.Options{}, ""},
		{"when on a lane head", func(g *flow.Graph) { node(g, "cr").When = &activity.When{Kind: activity.WhenAlways} }, flow.Options{}, "cr.when: only a skill that follows another has a condition"},
		{"unknown when", func(g *flow.Graph) { node(g, "deep").When.Kind = "sometimes" }, flow.Options{}, "deep.when: when is done, found, clean or always"},
		{"found without severity", func(g *flow.Graph) { node(g, "deep").When.Severity = "" }, flow.Options{}, "deep.when: found needs a severity"},
		{"found with an unknown severity", func(g *flow.Graph) { node(g, "deep").When.Severity = "blocker" }, flow.Options{}, "deep.when: found needs a severity"},
		{"severity on clean", func(g *flow.Graph) { node(g, "deep").When.Kind = activity.WhenClean }, flow.Options{}, "deep.when: only found has a severity"},
		{"clean after a review", func(g *flow.Graph) { *node(g, "deep").When = activity.When{Kind: activity.WhenClean} }, flow.Options{}, ""},
		{"always after a review", func(g *flow.Graph) { *node(g, "deep").When = activity.When{Kind: activity.WhenAlways} }, flow.Options{}, ""},
		{"done after an answer", func(g *flow.Graph) {
			node(g, "notes").Optional = false // a required member follows required ones only
			node(g, "cr").After, node(g, "cr").When = "notes", &activity.When{Kind: activity.WhenDone}
		}, flow.Options{}, ""},
		{"found after an answer", func(g *flow.Graph) {
			node(g, "notes").Optional = false // a required member follows required ones only
			node(g, "cr").After, node(g, "cr").When = "notes", &activity.When{Kind: activity.WhenFound, Severity: activity.High}
		}, flow.Options{}, "cr.when: found follows a review only; \"notes\" is not one"},
		{"clean after an answer", func(g *flow.Graph) {
			node(g, "notes").Optional = false // a required member follows required ones only
			node(g, "cr").After, node(g, "cr").When = "notes", &activity.When{Kind: activity.WhenClean}
		}, flow.Options{}, "cr.when: clean follows a review only"},
		{"optional outside a group", func(g *flow.Graph) { node(g, "build").Optional = true }, flow.Options{}, "build.optional: only skills inside a group are optional"},
		{"after outside a group", func(g *flow.Graph) { node(g, "build").After = "plan" }, flow.Options{}, "build.after: only skills inside a group follow another skill"},
		{"when outside a group", func(g *flow.Graph) { node(g, "build").When = &activity.When{Kind: activity.WhenAlways} }, flow.Options{}, "build.when: only skills inside a group have a condition"},
		{"member with a trigger", func(g *flow.Graph) {
			node(g, "cr").Triggers = []flow.Trigger{{FromStatus: "in_progress", ToStatus: "in_review", ItemType: "*", Mode: flow.ModeAsk}}
		}, flow.Options{}, "cr.triggers: a skill inside group \"checks\" starts with its group"},
		{"edge into a member", func(g *flow.Graph) { edge(g, "build", activity.OutcomeDone).To = "sec" }, flow.Options{}, "build.edges: skills inside group \"checks\" have no edges"},
		{"edge out of a member", func(g *flow.Graph) {
			g.Edges = append(g.Edges, flow.Edge{From: "cr", To: "owner", On: activity.OutcomeFailed})
		}, flow.Options{}, "cr.edges: skills inside group \"checks\" have no edges"},
		{"start at a member", func(g *flow.Graph) { g.Start = "sec" }, flow.Options{}, "start: start at the group, not inside it"},
		{"cycle through a group outside a loop", func(g *flow.Graph) {
			node(g, "quality").Body = []string{"build"}
			*edge(g, "checks", activity.OutcomeChangesRequested) = flow.Edge{From: "checks", To: "plan", On: activity.OutcomeChangesRequested}
			*edge(g, "build", activity.OutcomeDone) = flow.Edge{From: "build", To: "checks", On: activity.OutcomeDone}
			g.Edges = append(g.Edges, flow.Edge{From: "build", To: "build", On: activity.OutcomeFailed})
		}, flow.Options{}, "edges: steps can only repeat inside a loop"},
		{"step start on an edge inside the loop into the group", func(g *flow.Graph) { edge(g, "build", activity.OutcomeDone).Start = flow.ModeAuto }, flow.Options{}, "build.edges: steps inside loop \"quality\" follow the loop's advance setting"},
		{"group in a loop counts as one entry", func(g *flow.Graph) {}, flow.Options{Limits: flow.Limits{MaxLoopBody: 2}}, ""},
		{"loop body limit counts the group", func(g *flow.Graph) {}, flow.Options{Limits: flow.Limits{MaxLoopBody: 1}}, "quality.body: a loop holds 1 to 1 steps"},
		{"context on a step", func(g *flow.Graph) {
			node(g, "build").Context = &activity.ContextSettings{Inputs: activity.ContextFull, Path: activity.ContextNone, Siblings: activity.ContextOff}
		}, flow.Options{}, ""},
		{"unknown context level", func(g *flow.Graph) { node(g, "build").Context = &activity.ContextSettings{Path: "everything"} }, flow.Options{}, "build.context: inputs is full or summary"},
		{"context on a group", func(g *flow.Graph) {
			node(g, "checks").Context = &activity.ContextSettings{Inputs: activity.ContextFull}
		}, flow.Options{}, "checks.context: only agent steps have context settings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := groupGraph()
			tt.edit(&g)
			r, _ := g.Resolve(groupSkills)
			err := r.Validate(tt.opt)
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			assertIssue(t, err, tt.want)
		})
	}
}

func TestGroupInsideLoopValidation(t *testing.T) {
	g := entryGroupGraph()
	r := resolveGroup(t, g)
	require.NoError(t, r.Validate(flow.Options{}))

	// Without the back edge the loop never repeats its group.
	noBack := entryGroupGraph()
	edge(&noBack, "team", activity.OutcomeChangesRequested).To = "end"
	assertIssue(t, resolveGroup(t, noBack).Validate(flow.Options{}), "rounds.edges: a loop needs an edge back to its first step")

	enter := entryGroupGraph()
	edge(&enter, "plan", activity.OutcomeDone).To = "team"
	assertIssue(t, resolveGroup(t, enter).Validate(flow.Options{}), `plan.edges: enter loop "rounds" through the loop, not its step "team"`)
}

func TestHopIntoGroup(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	hop := g.Hop(*edge(&g.Graph, "build", activity.OutcomeDone))
	inLoop := func(k, name string, runner activity.Runner) activity.FlowHop {
		return activity.FlowHop{Node: k, Name: name, Runner: runner, InLoop: true}
	}
	sec := inLoop("sec", "Security review", activity.Findings)
	sec.Rule = activity.RuleCloud
	assert.Equal(t, activity.FlowHop{Node: "checks", Name: "Checks", Runner: activity.Findings, Auto: true, InLoop: true,
		Group: &activity.GroupHop{
			Lead:   "sec",
			Policy: activity.GroupPolicy{MaxParallel: 3},
			Members: []activity.MemberHop{
				{FlowHop: sec},
				{FlowHop: inLoop("deep", "Deep security review", activity.Findings), After: "sec", When: &activity.When{Kind: activity.WhenFound, Severity: activity.High}},
				{FlowHop: inLoop("migr", "Migration review", activity.Findings), Optional: true},
				{FlowHop: inLoop("cr", "Code review", activity.Findings)},
				{FlowHop: inLoop("notes", "Release notes", activity.Answer), Optional: true},
			},
		}}, hop)
	m, ok := hop.Group.Member("deep")
	require.True(t, ok)
	assert.Equal(t, "sec", m.After)
	_, ok = hop.Group.Member("build")
	assert.False(t, ok)

	back := g.Hop(*edge(&g.Graph, "checks", activity.OutcomeChangesRequested))
	assert.Equal(t, activity.FlowHop{Node: "build", Name: "Build", Runner: activity.Code, Auto: true, Back: true, InLoop: true}, back,
		"the loop's back edge leaves the group's changes requested")

	// Into a loop whose first entry is a group: the hop names the group.
	e := resolveGroup(t, entryGroupGraph())
	enter := e.Hop(*edge(&e.Graph, "plan", activity.OutcomeDone))
	assert.Equal(t, "team", enter.Node)
	assert.Equal(t, activity.Code, enter.Runner)
	assert.True(t, enter.Auto)
	assert.False(t, enter.Back)
	require.NotNil(t, enter.Group)
	assert.Equal(t, "fix", enter.Group.Lead)
	assert.Equal(t, activity.GroupPolicy{}, enter.Group.Policy)
	again := e.Hop(*edge(&e.Graph, "team", activity.OutcomeChangesRequested))
	assert.True(t, again.Back, "the group's own back edge starts the next round")
	assert.True(t, again.InLoop)
	require.NotNil(t, again.Group)
	assert.Len(t, again.Group.Members, 3)
}

func TestNonGroupHopJSONUnchanged(t *testing.T) {
	g := flow.DefaultResolved()
	data, err := json.Marshal(g.Hop(*edge(&g.Graph, "build", activity.OutcomeDone)))
	require.NoError(t, err)
	assert.JSONEq(t, `{"node":"review","name":"Review","runner":"findings","auto":true,"in_loop":true,"location_rule":"cloud"}`, string(data))
	ref, _ := g.Ref("v", "review", nil)
	data, err = json.Marshal(ref)
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"group"`)
}

func TestGroupMemberRefs(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	buildRef, ok := g.Ref("v1", "build", &activity.Run{ID: "p1", Runner: activity.Answer})
	require.True(t, ok)
	build := activity.Run{ID: "b1", Runner: activity.Code, Flow: &buildRef,
		Outputs: []activity.OutputRef{{Kind: activity.RefRepository, RepositoryID: "r", CommitSHA: "0123456789012345678901234567890123456789"}}}

	lead, ok := g.RefVia("v1", "sec", &build, activity.Next)
	require.True(t, ok)
	require.NotNil(t, lead.Group)
	assert.Equal(t, "checks", lead.Group.Node)
	assert.Equal(t, "b1", lead.Group.ID, "the run that entered the group names the execution")
	assert.Equal(t, "sec", lead.Group.Lead)
	assert.Len(t, lead.Group.Members, 5)
	assert.True(t, lead.IsMember())
	assert.Empty(t, lead.Hops, "members pin no hops")
	assert.Equal(t, "Checks", lead.Group.Name)
	assert.Equal(t, []activity.Outcome{activity.OutcomeDone, activity.OutcomeChangesRequested, activity.OutcomeFailed}, keysOf(lead.Group.Exits),
		"every member pins the group's outcome hops for its join run")
	assert.Equal(t, "build", lead.Group.Exits[activity.OutcomeChangesRequested].Node)
	assert.True(t, lead.Group.Exits[activity.OutcomeChangesRequested].Back)
	require.NotNil(t, lead.Loop, "members carry their group's loop state")
	assert.Equal(t, "quality", lead.Loop.Key)
	assert.Equal(t, 1, lead.Loop.Iteration, "a group after the loop's first step stays in the round")
	assert.Equal(t, activity.RevisionDigest(build.Outputs), lead.Loop.Revision)

	cr, ok := g.RefVia("v1", "cr", &build, activity.Next)
	require.True(t, ok)
	assert.Empty(t, cr.Hops, "other members pin no hops")
	assert.Equal(t, lead.Group, cr.Group)

	sec := activity.Run{ID: "s1", Runner: activity.Findings, Flow: &lead}
	deep, ok := g.RefVia("v1", "deep", &sec, activity.Next)
	require.True(t, ok)
	assert.Equal(t, "b1", deep.Group.ID, "a later lane member stays in the execution")
	assert.Empty(t, deep.Hops)
	assert.Equal(t, 1, deep.Loop.Iteration)

	failed := activity.Run{ID: "c1", Runner: activity.Findings, Flow: &cr}
	retry, ok := g.RefVia("v1", "cr", &failed, activity.Retry)
	require.True(t, ok)
	assert.Equal(t, "b1", retry.Group.ID, "a retry stays in the execution")

	// Outside a loop and without a predecessor the execution id is empty.
	plain := groupGraph()
	plain.Nodes[1].Body = []string{"build"}
	*edge(&plain, "checks", activity.OutcomeChangesRequested) = flow.Edge{From: "checks", To: "owner", On: activity.OutcomeChangesRequested}
	*edge(&plain, "build", activity.OutcomeDone) = flow.Edge{From: "build", To: "checks", On: activity.OutcomeDone}
	plain.Edges = append(plain.Edges, flow.Edge{From: "build", To: "build", On: activity.OutcomeFailed})
	p := resolveGroup(t, plain)
	require.NoError(t, p.Validate(flow.Options{}))
	alone, ok := p.Ref("v1", "sec", nil)
	require.True(t, ok)
	assert.Empty(t, alone.Group.ID)
	assert.Nil(t, alone.Loop)

	_, ok = g.Ref("v1", "checks", nil)
	assert.False(t, ok, "runs sit on agent steps, not on the group")
}

func TestGroupAsLoopEntryStartsRounds(t *testing.T) {
	g := resolveGroup(t, entryGroupGraph())
	planRun := activity.Run{ID: "p1", Runner: activity.Answer, Cost: 0.25}
	fixRef, ok := g.RefVia("v1", "fix", &planRun, activity.Next)
	require.True(t, ok)
	require.NotNil(t, fixRef.Loop)
	assert.Equal(t, 1, fixRef.Loop.Iteration, "entering the loop is round 1")
	assert.Equal(t, 0.25, fixRef.Loop.StartCost)
	assert.True(t, fixRef.IsMember())
	assert.Equal(t, "p1", fixRef.Group.ID)
	notesRef, _ := g.RefVia("v1", "notes", &planRun, activity.Next)
	assert.Equal(t, 1, notesRef.Loop.Iteration)

	fix := activity.Run{ID: "f1", Runner: activity.Code, Flow: &fixRef}
	revRef, _ := g.RefVia("v1", "rev", &fix, activity.Next)
	assert.Equal(t, 1, revRef.Loop.Iteration, "a lane member follows inside the round")
	assert.Equal(t, "p1", revRef.Group.ID)

	// The join's changes requested goes back to the group: every lane head
	// starts round 2 in a new execution named by the join run.
	join := joinOf(fixRef, "j1", activity.OutcomeChangesRequested, 2)
	again, ok := g.RefVia("v1", "fix", &join, activity.Next)
	require.True(t, ok)
	assert.Equal(t, 2, again.Loop.Iteration)
	assert.Equal(t, "j1", again.Group.ID)
	assert.Len(t, again.Loop.Fingerprints, 1)
	notes2, _ := g.RefVia("v1", "notes", &join, activity.Next)
	assert.Equal(t, 2, notes2.Loop.Iteration)
	assert.Equal(t, "j1", notes2.Group.ID)

	for _, via := range []activity.CommandType{activity.Retry, activity.Refine} {
		round2 := activity.Run{ID: "f2", Runner: activity.Code, Flow: &again}
		same, _ := g.RefVia("v1", "fix", &round2, via)
		assert.Equal(t, 2, same.Loop.Iteration, "%s of a lane head stays in the round", via)
		assert.Equal(t, "j1", same.Group.ID)
	}
	_, hasRepeat := fixRef.Hops[activity.OutcomeRepeat]
	assert.False(t, hasRepeat)
}

func TestMapHopsVisitsGroupMembers(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	buildRef, _ := g.Ref("v1", "build", nil)
	leadRef, _ := g.RefVia("v1", "sec", &activity.Run{ID: "b1", Runner: activity.Code, Flow: &buildRef}, activity.Next)
	cloud := func(h activity.FlowHop) activity.FlowHop {
		if h.Node != "" {
			h.Location = activity.Cloud
		}
		return h
	}
	mapped := buildRef.MapHops(cloud)
	for _, m := range mapped.Hops[activity.OutcomeDone].Group.Members {
		assert.Equal(t, activity.Cloud, m.Location, m.Node)
	}
	assert.Empty(t, buildRef.Hops[activity.OutcomeDone].Group.Members[0].Location, "the original is not changed")
	lead := leadRef.MapHops(cloud)
	for _, m := range lead.Group.Members {
		assert.Equal(t, activity.Cloud, m.Location, m.Node)
	}
	assert.Empty(t, leadRef.Group.Members[0].Location)
}

func TestGroupDefaultsHaveOneSpelling(t *testing.T) {
	plain := groupGraph()
	explicit := groupGraph()
	node(&explicit, "checks").Group.Rerun = activity.GroupRerunAll
	node(&explicit, "cr").After = "sec"
	node(&explicit, "cr").When = &activity.When{Kind: activity.WhenDone}
	node(&plain, "cr").After = "sec"
	node(&explicit, "build").Context = &activity.ContextSettings{}
	assert.Equal(t, plain.Digest(), explicit.Digest())

	empty := groupGraph()
	node(&empty, "checks").Group = &activity.GroupPolicy{Rerun: activity.GroupRerunAll}
	none := groupGraph()
	node(&none, "checks").Group = nil
	assert.Equal(t, none.Digest(), empty.Digest())

	data, err := json.Marshal(explicit)
	require.NoError(t, err)
	var decoded flow.Graph
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, plain.Digest(), decoded.Digest())
	assert.Nil(t, node(&decoded, "cr").When)
	assert.Nil(t, node(&decoded, "build").Context)
	require.NoError(t, resolveGroup(t, decoded).Validate(flow.Options{}))
}

func TestFirstOfSkipsGroupMembers(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	_, ok := g.FirstOf(activity.Findings)
	assert.False(t, ok, "every review is a group member")
	n, ok := g.FirstOf(activity.Code)
	require.True(t, ok)
	assert.Equal(t, "build", n.Key)
}

func TestGroupPolicyAndWhen(t *testing.T) {
	assert.Equal(t, 5, activity.GroupPolicy{}.Parallel(5))
	assert.Equal(t, 2, activity.GroupPolicy{MaxParallel: 2}.Parallel(5))
	assert.Equal(t, 3, activity.GroupPolicy{MaxParallel: 9}.Parallel(3))
	var none *activity.When
	assert.Equal(t, activity.When{Kind: activity.WhenDone}, none.OrDefault())
	assert.Equal(t, activity.When{Kind: activity.WhenDone}, (&activity.When{}).OrDefault())
	assert.Equal(t, activity.When{Kind: activity.WhenAlways}, (&activity.When{Kind: activity.WhenAlways}).OrDefault())
	assert.True(t, activity.GroupRerun("").Valid())
	assert.False(t, activity.GroupRerun("blocking").Valid())
}

func keysOf(m map[activity.Outcome]activity.FlowHop) []activity.Outcome {
	var out []activity.Outcome
	for _, o := range activity.Outcomes() {
		if _, ok := m[o]; ok {
			out = append(out, o)
		}
	}
	return out
}

func TestRequiredBlocksLockTheirSteps(t *testing.T) {
	parent := groupGraph()
	node(&parent, "checks").Required = true
	node(&parent, "quality").Required = true
	required := func(g *flow.Graph) {
		node(g, "checks").Required = true
		node(g, "quality").Required = true
	}
	tests := []struct {
		name string
		edit func(*flow.Graph)
		want string // "" = valid
	}{
		{"unchanged", func(g *flow.Graph) {}, ""},
		{"member's context and location may change", func(g *flow.Graph) {
			node(g, "cr").Location = activity.RuleCloud
			node(g, "notes").Context = nil
		}, ""},
		{"same settings spelled out", func(g *flow.Graph) { node(g, "checks").Group.Rerun = activity.GroupRerunAll }, ""},
		{"member removed", func(g *flow.Graph) { node(g, "checks").Body = []string{"sec", "deep", "migr", "cr"} }, "checks.required: a required group keeps its steps"},
		{"member added", func(g *flow.Graph) {
			g.Nodes = append(g.Nodes, flow.Node{Key: "extra", Type: flow.NodeAgent, Skill: "cr"})
			node(g, "checks").Body = append(node(g, "checks").Body, "extra")
		}, "checks.required: a required group keeps its steps"},
		{"members moved", func(g *flow.Graph) { node(g, "checks").Body = []string{"deep", "sec", "migr", "cr", "notes"} }, "checks.required: a required group keeps its steps"},
		{"member replaced", func(g *flow.Graph) { node(g, "cr").Skill = "rev" }, `cr.required: a skill of required group "checks" keeps its skill, lane and optional setting`},
		{"member made optional", func(g *flow.Graph) { node(g, "cr").Optional = true }, `cr.required: a skill of required group "checks"`},
		{"member moved to another lane", func(g *flow.Graph) { node(g, "cr").After = "sec" }, `cr.required: a skill of required group "checks"`},
		{"member condition changed", func(g *flow.Graph) { node(g, "deep").When.Severity = activity.Critical }, `deep.required: a skill of required group "checks"`},
		{"group settings changed", func(g *flow.Graph) { node(g, "checks").Group.MaxParallel = 2 }, "checks.required: a required group keeps its settings"},
		{"group settings removed", func(g *flow.Graph) { node(g, "checks").Group = nil }, "checks.required: a required group keeps its settings"},
		{"loop step removed", func(g *flow.Graph) {
			node(g, "quality").Body = []string{"checks"}
			edge(g, "plan", activity.OutcomeDone).To = "build"
		}, "quality.required: a required loop keeps its steps"},
		{"loop steps moved", func(g *flow.Graph) { node(g, "quality").Body = []string{"checks", "build"} }, "quality.required: a required loop keeps its steps"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := groupGraph()
			required(&g)
			tt.edit(&g)
			r, _ := g.Resolve(groupSkills)
			err := r.Validate(flow.Options{Parent: &parent})
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			assertIssue(t, err, tt.want)
		})
	}
}

func TestGroupRuntimeAcrossTheFlow(t *testing.T) {
	g := resolveGroup(t, groupGraph())
	require.NoError(t, g.Validate(flow.Options{}))
	owner := activity.Actor{UserID: "owner", Role: "member"}
	planRun := activity.Run{ID: "p1", Runner: activity.Answer, Cost: 0.5}
	buildRef, ok := g.RefVia("v1", "build", &planRun, activity.Next)
	require.True(t, ok)
	build := activity.Run{ID: "b1", Runner: activity.Code, State: activity.Submitted, OwnerID: "owner", Version: 1, Location: activity.Cloud, Cost: 1.5, Flow: &buildRef}

	// Build's done enters the group: one follow-up per lane head, at most
	// three at once, each placed on its member in execution b1.
	out, err := build.Successor(owner, activity.Command{Type: activity.Next, ExpectedVersion: 1})
	require.NoError(t, err)
	var heads []string
	for _, s := range out {
		heads = append(heads, s.Node)
	}
	assert.Equal(t, []string{"sec", "migr", "cr"}, heads)
	assert.Equal(t, "checks", build.SuccessorNode(activity.Next), "the group node; hosts place members from SuccessorRun.Node")

	secRef, ok := g.RefVia("v1", "sec", &build, activity.Next)
	require.True(t, ok)
	assert.Equal(t, "b1", secRef.Group.ID, "RefVia pins the execution: the run that entered")
	assert.Equal(t, "checks", secRef.Group.Node)
	sec := activity.Run{ID: "s1", Runner: activity.Findings, State: activity.Submitted, OwnerID: "owner", Version: 2, Cost: 2.5,
		Recommendation: activity.Approve, Flow: &secRef}
	_, _, ok = sec.FlowNext()
	assert.False(t, ok, "a member waits for its group")

	// The group's join run decides the hop: back to Build, the next round
	// records the union's fingerprint and the group's step.
	deepRef, ok := g.RefVia("v1", "deep", &sec, activity.Next)
	require.True(t, ok)
	assert.Equal(t, "b1", deepRef.Group.ID, "a later member stays in the execution of the member it follows")
	deepRef, ok = g.RefVia("v1", "deep", &build, activity.Next)
	require.True(t, ok)
	assert.Equal(t, "b1", deepRef.Group.ID, "after the entering run (its lane before it never ran): that run's execution")
	join := joinOf(secRef, "j1", activity.OutcomeChangesRequested, 6)
	deepRef, ok = g.RefVia("v1", "deep", &join, activity.Next)
	require.True(t, ok)
	assert.Equal(t, "j1", deepRef.Group.ID, "the group's join run entering it again starts a new execution")
	union := []activity.Finding{{ID: "f1", Severity: activity.Critical, Description: "leak"}}
	join.Findings = union
	hop, stop, ok := join.FlowNext()
	require.True(t, ok)
	assert.Empty(t, stop)
	assert.Equal(t, "build", hop.Node)
	assert.True(t, hop.Back)
	again, ok := g.RefVia("v1", "build", &join, activity.Next)
	require.True(t, ok)
	assert.Equal(t, 2, again.Loop.Iteration)
	fp := secRef.Loop.StallFingerprint(union)
	assert.Equal(t, []string{fp}, again.Loop.Fingerprints)
	assert.Equal(t, 0.5, again.Loop.StartCost, "the loop's start stays")
	require.Len(t, again.Loop.Ledger, 1)
	last := again.Loop.Ledger[0].Steps[len(again.Loop.Ledger[0].Steps)-1]
	assert.Equal(t, "checks", last.Node, "the round's last step is the group")
	assert.Equal(t, 6.0, last.CostTotal)
	assert.Equal(t, fp, last.Fingerprint)
}

// joinOf is the join run of the group a member's ref is in (what
// activity.NewJoin builds from a complete execution).
func joinOf(member activity.FlowRef, id string, outcome activity.Outcome, cost float64) activity.Run {
	group := *member.Group
	ref := activity.FlowRef{VersionID: member.VersionID, Node: group.Node, Hops: group.Exits, Loop: member.Loop, Group: &group}
	group.Exits = nil
	return activity.Run{ID: id, Runner: activity.Findings, State: activity.Submitted, Cost: cost, Flow: &ref, Join: &activity.Join{Outcome: outcome}}
}

func TestGroupLeadEntersLoopWithGroupCost(t *testing.T) {
	g := resolveGroup(t, flow.Graph{
		Start: "prep",
		Nodes: []flow.Node{
			{Key: "prep", Type: flow.NodeGroup, Name: "Prep", Body: []string{"notes", "label"}},
			{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
			{Key: "label", Type: flow.NodeAgent, Skill: "label"},
			{Key: "quality", Type: flow.NodeLoop, Body: []string{"build"}, Loop: &activity.LoopPolicy{MaxIterations: 2}},
			{Key: "build", Type: flow.NodeAgent, Skill: "steermi:build"},
			{Key: "end", Type: flow.NodeEnd},
		},
		Edges: []flow.Edge{
			{From: "prep", To: "quality", On: activity.OutcomeDone},
			{From: "build", To: "end", On: activity.OutcomeDone},
			{From: "quality", To: "end", On: activity.OutcomeExhausted},
		},
	})
	leadRef, ok := g.RefVia("v1", "notes", nil, "")
	require.True(t, ok)
	join := joinOf(leadRef, "j1", activity.OutcomeDone, 3.5)
	ref, ok := g.RefVia("v1", "build", &join, activity.Next)
	require.True(t, ok)
	require.NotNil(t, ref.Loop)
	assert.Equal(t, 3.5, ref.Loop.StartCost, "a loop after a group starts from the group's cost")
}

func TestGroupRevisionStallWithAFollowingCodeMember(t *testing.T) {
	// Notes (lead, a lane head) → Fix (code, follows notes) → Review, inside
	// a loop: the code member is not the lead, yet the loop records its
	// revision and stops a round that hands it back unchanged.
	g := resolveGroup(t, flow.Graph{
		Start: "plan",
		Nodes: []flow.Node{
			{Key: "plan", Type: flow.NodeAgent, Skill: "steermi:plan"},
			{Key: "rounds", Type: flow.NodeLoop, Body: []string{"team"}, Loop: &activity.LoopPolicy{MaxIterations: 4}},
			{Key: "team", Type: flow.NodeGroup, Body: []string{"notes", "fix", "rev"}},
			{Key: "notes", Type: flow.NodeAgent, Skill: "notes"},
			{Key: "fix", Type: flow.NodeAgent, Skill: "fix", After: "notes"},
			{Key: "rev", Type: flow.NodeAgent, Skill: "rev", After: "fix"},
			{Key: "end", Type: flow.NodeEnd},
		},
		Edges: []flow.Edge{
			{From: "plan", To: "rounds", On: activity.OutcomeDone},
			{From: "team", To: "team", On: activity.OutcomeChangesRequested},
			{From: "team", To: "end", On: activity.OutcomeDone},
			{From: "rounds", To: "end", On: activity.OutcomeExhausted},
		},
	})
	require.NoError(t, g.Validate(flow.Options{}))
	require.Equal(t, "notes", g.Lead("team"))
	repo := activity.OutputRef{Kind: activity.RefRepository, ResourceID: "r", RepositoryID: "r", CommitSHA: strings.Repeat("e", 40)}
	join := func(id string, ref activity.FlowRef, rev activity.OutputRef) activity.Run {
		j := joinOf(ref, id, activity.OutcomeChangesRequested, 1)
		j.Runner = activity.Code
		j.Outputs = []activity.OutputRef{rev}
		j.Join.Members = []activity.GroupMember{{Node: "notes", Runner: activity.Answer, RunID: "n", Outcome: activity.OutcomeDone},
			{Node: "fix", Runner: activity.Code, RunID: "f", Outcome: activity.OutcomeDone}}
		return j
	}
	ref1, ok := g.RefVia("v1", "notes", &activity.Run{ID: "p1", Runner: activity.Answer}, activity.Next)
	require.True(t, ok)
	join1 := join("j1", ref1, repo)
	_, stop, ok := join1.FlowNext()
	require.True(t, ok)
	assert.Empty(t, stop, "round 1 has nothing to compare")

	ref2, ok := g.RefVia("v1", "notes", &join1, activity.Next)
	require.True(t, ok)
	assert.Equal(t, 2, ref2.Loop.Iteration)
	assert.Equal(t, activity.RevisionDigest([]activity.OutputRef{repo}), ref2.Loop.Revision, "the following code member's revision is recorded")
	join2 := join("j2", ref2, repo)
	_, stop, _ = join2.FlowNext()
	assert.Equal(t, activity.BlockerLoopStalled, stop, "the same revision again: another round cannot help")

	join2.Outputs = []activity.OutputRef{{Kind: activity.RefRepository, ResourceID: "r", RepositoryID: "r", CommitSHA: strings.Repeat("f", 40)}}
	_, stop, _ = join2.FlowNext()
	assert.Empty(t, stop)
}

// Group rules name themselves (Issue.Code) so clients word them; other
// rules carry no code.
func TestGroupIssuesCarryCodes(t *testing.T) {
	g := groupGraph()
	r, _ := g.Resolve(groupSkills)
	err := r.Validate(flow.Options{Limits: flow.Limits{MaxGroupMembers: 4}})
	var issues flow.Issues
	require.ErrorAs(t, err, &issues)
	require.NotEmpty(t, issues)
	assert.Equal(t, flow.IssueGroupSize, issues[0].Code)
	assert.Equal(t, "checks", issues[0].Node)

	g = groupGraph()
	node(&g, "build").Context = &activity.ContextSettings{Path: "everything"}
	r, _ = g.Resolve(groupSkills)
	require.ErrorAs(t, r.Validate(flow.Options{}), &issues)
	assert.Empty(t, issues[0].Code, "not a group rule")
}

// D3: optional members never fail the group, so a required member may
// not follow an optional one unless it runs always (a failed optional
// member would otherwise skip it as lane_failed).
func TestValidateGroup_RequiredAfterOptional(t *testing.T) {
	after := func(key string, optional bool, when *activity.When) func(*flow.Graph) {
		return func(g *flow.Graph) {
			g.Nodes = append(g.Nodes, flow.Node{Key: key, Type: flow.NodeAgent, Skill: "rev", After: "migr", Optional: optional, When: when})
			node(g, "checks").Body = append(node(g, "checks").Body, key)
		}
	}
	tests := []struct {
		name string
		edit func(*flow.Graph)
		code flow.IssueCode // "" = valid
	}{
		{"required after optional", after("x", false, nil), flow.IssueGroupOptionalOrder},
		{"required after optional when done", after("x", false, &activity.When{Kind: activity.WhenDone}), flow.IssueGroupOptionalOrder},
		{"required after optional when always", after("x", false, &activity.When{Kind: activity.WhenAlways}), ""},
		{"optional after optional", after("x", true, nil), ""},
		{"required after required", func(g *flow.Graph) {
			g.Nodes = append(g.Nodes, flow.Node{Key: "x", Type: flow.NodeAgent, Skill: "rev", After: "cr"})
			node(g, "checks").Body = append(node(g, "checks").Body, "x")
		}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := groupGraph()
			tc.edit(&g)
			r := resolveGroup(t, g)
			err := r.Validate(flow.Options{})
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var issues flow.Issues
			require.ErrorAs(t, err, &issues)
			require.Len(t, issues, 1)
			assert.Equal(t, tc.code, issues[0].Code)
			assert.Equal(t, "x", issues[0].Node)
			assert.Equal(t, "after", issues[0].Field)
		})
	}
}
