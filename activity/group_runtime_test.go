package activity

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The group fixture: Security review (lead) → Deep review (found high) ‖
// Code review ‖ Release notes (optional), entered by Build e1.
var (
	gRepo    = OutputRef{Kind: RefRepository, ResourceID: "repo-1", RepositoryID: "repo-1", CommitSHA: strings.Repeat("b", 40)}
	gFixRepo = OutputRef{Kind: RefRepository, ResourceID: "repo-1", RepositoryID: "repo-1", CommitSHA: strings.Repeat("c", 40)}
)

func gHop(maxParallel int) GroupHop {
	return GroupHop{
		Lead:   "sec",
		Policy: GroupPolicy{MaxParallel: maxParallel},
		Members: []MemberHop{
			{FlowHop: FlowHop{Node: "sec", Name: "Security review", Runner: Findings, Location: Cloud}},
			{FlowHop: FlowHop{Node: "deep", Name: "Deep review", Runner: Findings, Location: Cloud}, After: "sec", When: &When{Kind: WhenFound, Severity: High}},
			{FlowHop: FlowHop{Node: "cr", Name: "Code review", Runner: Findings, Location: Cloud}},
			{FlowHop: FlowHop{Node: "notes", Name: "Release notes", Runner: Answer, Location: Cloud}, Optional: true},
		},
	}
}

func gEntered() Run {
	return Run{ID: "e1", Runner: Code, State: Submitted, OwnerID: "owner", Cost: 1, Outputs: []OutputRef{gRepo}}
}

// gRef is the fixture group pinned with hop.
func gRef(hop GroupHop) GroupRef {
	return GroupRef{Node: "checks", Name: "Checks", ID: "e1", GroupHop: hop}
}

// gExits are the fixture group's outcome hops.
func gExits() map[Outcome]FlowHop {
	return map[Outcome]FlowHop{
		OutcomeDone:             {Node: "in_review", Stop: "end"},
		OutcomeChangesRequested: {Node: "build", Name: "Build", Runner: Code, Auto: true, Location: Cloud},
		OutcomeFailed:           {Stop: "owner", Approval: true},
	}
}

// gRun is a member run of execution e1; pred is the run it follows.
func gRun(id, node string, runner Runner, pred string, cost float64) Run {
	return Run{ID: id, Runner: runner, State: Running, OwnerID: "owner", PredecessorID: pred, Cost: cost, RootID: "root", InputDigest: "in",
		Flow: &FlowRef{VersionID: "v1", Node: node, Group: &GroupRef{Node: "checks", Name: "Checks", ID: "e1", GroupHop: gHop(0), Exits: gExits()}}}
}

// gProgress is GroupStateOf's ready and skipped members and, once the
// execution is complete, its join run.
func gProgress(entered Run, runs []Run, hop GroupHop) (ready []MemberHop, skipped []string, join *Run) {
	s := GroupStateOf(entered, runs, gRef(hop))
	for _, m := range s.Members {
		if m.Skipped {
			skipped = append(skipped, m.Node)
		}
	}
	if !s.Complete {
		return s.Ready(), skipped, nil
	}
	j, err := NewJoin("j1", s, nil)
	if err != nil {
		panic(err)
	}
	j.CreatedAt, j.UpdatedAt = time.Time{}, time.Time{}
	return s.Ready(), skipped, &j
}

// reviewed submits a findings run.
func reviewed(r Run, findings ...Finding) Run {
	r.State, r.Recommendation = Submitted, Approve
	for i := range findings {
		findings[i] = findings[i].submitted()
		r.Recommendation = ChangesRequested
	}
	r.Findings = findings
	return r
}

func answered(r Run) Run {
	r.State, r.Summary, r.HandoffNote = Submitted, "Notes written", "Mention the flag"
	r.Outputs = []OutputRef{{Kind: RefDocs, ResourceID: "page-1", Revision: "1", Hash: strings.Repeat("d", 64)}}
	return r
}

func failedRun(r Run) Run {
	r.State = Failed
	return r
}

var (
	highF = Finding{ID: "f-1", Severity: High, Location: "auth.go:10", Description: "Token logged"}
	lowF  = Finding{ID: "f-2", Severity: Low, Location: "ui.go:3", Description: "Typo"}
	medF  = Finding{ID: "f-1", Severity: Medium, Location: "db.go:7", Description: "Missing index"}
)

func nodes(ms []MemberHop) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Node)
	}
	return out
}

func TestGroupProgressMatrix(t *testing.T) {
	sec := gRun("s1", "sec", Findings, "e1", 1)
	deep := gRun("d1", "deep", Findings, "s1", 2)
	cr := gRun("c1", "cr", Findings, "e1", 1)
	notes := gRun("n1", "notes", Answer, "e1", 1)

	tests := []struct {
		name        string
		parallel    int
		hop         func(GroupHop) GroupHop
		runs        []Run
		ready       []string
		skipped     []string
		outcome     Outcome // "" = no result yet
		findings    int
		memberState map[string]Outcome
	}{
		{name: "entry starts every lane head", ready: []string{"sec", "cr", "notes"}},
		{name: "max parallel bounds the heads", parallel: 2, ready: []string{"sec", "cr"}},
		{name: "a slot frees when a member finishes", parallel: 2, runs: []Run{reviewed(sec), cr}, ready: []string{"notes"}, skipped: []string{"deep"}},
		{name: "running members fill the slots", parallel: 2, runs: []Run{sec, cr}},
		{name: "found: deep review starts on a high finding", runs: []Run{reviewed(sec, highF), cr, notes}, ready: []string{"deep"}},
		{name: "found: deep review skipped on low findings only", runs: []Run{reviewed(sec, lowF), reviewed(cr), answered(notes)},
			skipped: []string{"deep"}, outcome: OutcomeDone, findings: 1},
		{name: "found counts the lane's final findings",
			hop: func(h GroupHop) GroupHop {
				h.Members = append(h.Members, MemberHop{FlowHop: FlowHop{Node: "third", Runner: Findings}, After: "deep", When: &When{Kind: WhenFound, Severity: High}})
				return h
			},
			runs: []Run{reviewed(sec, highF), func() Run {
				d := reviewed(deep)
				d.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictDismissed, Reason: "test fixture"}}
				return d
			}(), reviewed(cr), answered(notes)},
			skipped: []string{"third"}, outcome: OutcomeDone},
		{name: "clean: runs when nothing blocks",
			hop: func(h GroupHop) GroupHop {
				h.Members[1].When = &When{Kind: WhenClean}
				return h
			},
			runs: []Run{reviewed(sec, lowF), cr, notes}, ready: []string{"deep"}},
		{name: "clean: skipped when something blocks",
			hop: func(h GroupHop) GroupHop {
				h.Members[1].When = &When{Kind: WhenClean}
				return h
			},
			runs: []Run{reviewed(sec, highF), cr, notes}, skipped: []string{"deep"}},
		{name: "done after a failed member skips the lane and fails the group",
			hop: func(h GroupHop) GroupHop {
				h.Members[1].When = nil
				return h
			},
			runs: []Run{failedRun(sec), reviewed(cr), answered(notes)}, skipped: []string{"deep"}, outcome: OutcomeFailed,
			memberState: map[string]Outcome{"sec": OutcomeFailed}},
		{name: "always runs after a failed member",
			hop: func(h GroupHop) GroupHop {
				h.Members[1].When = &When{Kind: WhenAlways}
				return h
			},
			runs: []Run{failedRun(sec), cr, notes}, ready: []string{"deep"}},
		{name: "a required member skipped after a failure fails the group",
			hop: func(h GroupHop) GroupHop {
				h.Members[0].Optional = true
				h.Members[1].When = nil
				return h
			},
			runs: []Run{failedRun(sec), reviewed(cr), answered(notes)}, skipped: []string{"deep"}, outcome: OutcomeFailed},
		{name: "a skip after a skip propagates",
			hop: func(h GroupHop) GroupHop {
				h.Members = append(h.Members, MemberHop{FlowHop: FlowHop{Node: "third", Runner: Answer}, After: "deep"})
				return h
			},
			runs: []Run{reviewed(sec), reviewed(cr), answered(notes)}, skipped: []string{"deep", "third"}, outcome: OutcomeDone},
		{name: "always runs after a skipped member (skipped counts as finished)",
			hop: func(h GroupHop) GroupHop {
				h.Members = append(h.Members, MemberHop{FlowHop: FlowHop{Node: "third", Runner: Answer}, After: "deep", When: &When{Kind: WhenAlways}})
				return h
			},
			runs: []Run{reviewed(sec), reviewed(cr), answered(notes)}, ready: []string{"third"}, skipped: []string{"deep"}},
		{name: "a required lane blocks on a finding an optional head reported",
			hop: func(h GroupHop) GroupHop {
				h.Members[0].Optional = true
				h.Members[1].When = nil
				return h
			},
			runs: []Run{reviewed(sec, highF), reviewed(deep), reviewed(cr), answered(notes)}, outcome: OutcomeChangesRequested, findings: 1},
		{name: "an optional follower's dismissal applies to its required lane",
			hop: func(h GroupHop) GroupHop {
				h.Members[1].Optional = true
				return h
			},
			runs: []Run{reviewed(sec, highF), func() Run {
				d := reviewed(deep)
				d.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictDismissed, Reason: "Not reachable"}}
				return d
			}(), reviewed(cr), answered(notes)}, outcome: OutcomeDone},
		{name: "max parallel gates a lane follower",
			parallel: 2, runs: []Run{reviewed(sec, highF), cr, notes}, ready: nil},
		{name: "max parallel frees a slot for the follower",
			parallel: 2, runs: []Run{reviewed(sec, highF), cr, answered(notes)}, ready: []string{"deep"}},
		{name: "found reads a refinement that raised the severity",
			hop: func(h GroupHop) GroupHop {
				mid := MemberHop{FlowHop: FlowHop{Node: "mid", Runner: Findings}, After: "sec"}
				h.Members[1].After = "mid"
				h.Members = append(h.Members, mid)
				return h
			},
			runs: []Run{reviewed(sec, lowF), func() Run {
				m := reviewed(gRun("m1", "mid", Findings, "s1", 1), Finding{ID: "m-1", Severity: High, Location: "ui.go:3", Description: "Typo hides the cancel button", Supersedes: []string{"f-2"}})
				m.Verdicts = []FindingVerdict{{FindingID: "f-2", Verdict: VerdictRefined}}
				return m
			}(), cr, notes}, ready: []string{"deep"}},
		{name: "found stays unmet when the refinement keeps the severity low",
			hop: func(h GroupHop) GroupHop {
				mid := MemberHop{FlowHop: FlowHop{Node: "mid", Runner: Findings}, After: "sec"}
				h.Members[1].After = "mid"
				h.Members = append(h.Members, mid)
				return h
			},
			runs: []Run{reviewed(sec, highF), func() Run {
				m := reviewed(gRun("m1", "mid", Findings, "s1", 1), Finding{ID: "m-1", Severity: Low, Location: "auth.go:10", Description: "Token logged at debug level only", Supersedes: []string{"f-1"}})
				m.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictRefined}}
				return m
			}(), cr, notes}, skipped: []string{"deep"}},
		{name: "a retried member holds its follower's lane while the retry works",
			parallel: 2,
			hop: func(h GroupHop) GroupHop {
				h.Members[1].When = &When{Kind: WhenAlways}
				return h
			},
			runs: []Run{failedRun(sec), gRun("d1", "deep", Findings, "s1", 1), gRun("s2", "sec", Findings, "s1", 1)}},
		{name: "an optional member that failed never fails the group",
			runs: []Run{reviewed(sec), reviewed(cr), failedRun(notes)}, skipped: []string{"deep"}, outcome: OutcomeDone,
			memberState: map[string]Outcome{"notes": OutcomeFailed, "sec": OutcomeApproved}},
		{name: "a required lane's blocking finding requests changes",
			runs: []Run{reviewed(sec, highF), reviewed(deep), reviewed(cr), answered(notes)}, outcome: OutcomeChangesRequested, findings: 1},
		{name: "an optional member's blocking finding never blocks",
			hop: func(h GroupHop) GroupHop {
				h.Members[2].Optional = true
				return h
			},
			runs: []Run{reviewed(sec), reviewed(cr, highF), answered(notes)}, skipped: []string{"deep"}, outcome: OutcomeDone, findings: 1},
		{name: "a later member's dismissal wins in its lane",
			runs: []Run{reviewed(sec, highF), func() Run {
				d := reviewed(deep)
				d.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictDismissed, Reason: "Not reachable"}}
				return d
			}(), reviewed(cr), answered(notes)}, outcome: OutcomeDone},
		{name: "a member still working holds the result",
			runs: []Run{reviewed(sec), cr, answered(notes)}, skipped: []string{"deep"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hop := gHop(tt.parallel)
			if tt.hop != nil {
				hop = tt.hop(hop)
			}
			runs := make([]Run, 0, len(tt.runs))
			for _, r := range tt.runs {
				r.Flow.Group.GroupHop = hop
				runs = append(runs, r)
			}
			ready, skipped, result := gProgress(gEntered(), runs, hop)
			assert.Equal(t, tt.ready, nodes(ready))
			assert.Equal(t, tt.skipped, skipped)
			if tt.outcome == "" {
				assert.Nil(t, result)
				return
			}
			require.NotNil(t, result)
			assert.Equal(t, tt.outcome, result.Join.Outcome)
			assert.Len(t, result.Findings, tt.findings)
			for node, o := range tt.memberState {
				for _, m := range result.Join.Members {
					if m.Node == node {
						assert.Equal(t, o, m.Outcome, node)
					}
				}
			}
		})
	}
}

func TestGroupJoinParts(t *testing.T) {
	hop := gHop(0)
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 2), highF, lowF)
	deep := reviewed(gRun("d1", "deep", Findings, "s1", 2.5), Finding{ID: "f-1", Severity: Critical, Location: "auth.go:10", Description: "Token logged in plain text", Supersedes: []string{"f-1"}})
	deep.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictRefined}, {FindingID: "f-2", Verdict: VerdictDismissed, Reason: "Copy is fine"}}
	// Code review reports the same low finding under another id, and a
	// medium one whose id collides with the deep review's.
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1.5), Finding{ID: "x-9", Severity: Low, Location: "ui.go:3", Description: "Typo"}, medF)
	// A failed attempt of the notes, then its retry.
	notesFailed := failedRun(gRun("n1", "notes", Answer, "e1", 1.25))
	notes := answered(gRun("n2", "notes", Answer, "n1", 1.75))
	other := reviewed(gRun("zz", "cr", Findings, "e0", 9), highF)
	other.Flow.Group.ID = "e0"

	ready, skipped, join := gProgress(gEntered(), []Run{notes, deep, other, cr, notesFailed, sec}, hop)
	assert.Empty(t, ready)
	assert.Empty(t, skipped)
	require.NotNil(t, join)
	assert.True(t, join.Flow.IsJoin())
	assert.False(t, join.Flow.IsMember())
	assert.Equal(t, "checks", join.Flow.Node)
	assert.Equal(t, "e1", join.Flow.Group.ID)
	assert.Equal(t, "e1", join.PredecessorID, "the join follows the run that entered the group")
	assert.Equal(t, gExits(), join.Flow.Hops, "the group's exits are its hops")
	assert.Nil(t, join.Flow.Group.Exits, "pinned once")
	assert.Equal(t, Findings, join.Runner, "reviews: a findings join")
	assert.Equal(t, Submitted, join.State)
	assert.Equal(t, "Checks", join.SkillName())
	assert.Empty(t, join.Capabilities, "a join never executes")
	assert.Equal(t, OutcomeChangesRequested, join.Outcome(), "the refined critical finding blocks")

	byID := map[string]Finding{}
	for _, f := range join.Findings {
		byID[f.ID] = f
	}
	require.Len(t, join.Findings, 3, "refined replaced, the dismissed low dropped (the code review's typo is its own)")
	assert.Equal(t, []string{"d1"}, byID["d1/f-1"].Sources, "the refinement, renamed in its lane")
	assert.Equal(t, Critical, byID["d1/f-1"].Severity)
	assert.Equal(t, []string{"c1"}, byID["x-9"].Sources)
	assert.Equal(t, []string{"c1"}, byID["f-1"].Sources, "the code review's own f-1 keeps its id: the lane renamed the other")
	assert.Empty(t, join.Join.Dismissed, "the typo the deep review dismissed is kept by the code review's lane")

	require.Len(t, join.Join.Answers, 1)
	assert.Equal(t, "n2", join.Join.Answers[0].RunID, "the retry is the member's run")
	assert.Equal(t, "Release notes", join.Join.Answers[0].Name)
	assert.Equal(t, "Mention the flag", join.Join.Answers[0].HandoffNote)
	assert.Equal(t, []OutputRef{gRepo}, join.Outputs, "no code member: the input revision")

	// Cost: 1 (entered) + sec 1 + deep 0.5 + cr 0.5 + notes 0.25 + 0.5.
	assert.InDelta(t, 3.75, join.Cost, 1e-9)
	assert.Equal(t, []GroupMember{
		{Node: "sec", Runner: Findings, RunID: "s1", Outcome: OutcomeChangesRequested, Cost: 1},
		{Node: "deep", Runner: Findings, RunID: "d1", Outcome: OutcomeChangesRequested, Cost: 0.5},
		{Node: "cr", Runner: Findings, RunID: "c1", Outcome: OutcomeChangesRequested, Cost: 0.5},
		{Node: "notes", Runner: Answer, RunID: "n2", Outcome: OutcomeDone, Optional: true, Cost: 0.75},
	}, join.Join.Members)
	crit := byID["d1/f-1"]
	assert.Equal(t, LoopPolicy{}.StallFingerprint([]Finding{crit}), LoopStepOf(*join).Fingerprint, "the blocking union")

	// The join is stable whatever the order of members.
	_, _, again := gProgress(gEntered(), []Run{sec, notesFailed, cr, other, deep, notes}, hop)
	assert.Equal(t, join, again)
}

func TestGroupBranchKeepsWhatAnotherBranchDismissed(t *testing.T) {
	// Security review → Deep review and → Second opinion (two followers of
	// one member): the deep review dismisses, the second opinion keeps.
	hop := GroupHop{Lead: "sec", Members: []MemberHop{
		{FlowHop: FlowHop{Node: "sec", Runner: Findings}},
		{FlowHop: FlowHop{Node: "deep", Runner: Findings}, After: "sec"},
		{FlowHop: FlowHop{Node: "second", Runner: Findings}, After: "sec"},
	}}
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), highF)
	deep := reviewed(gRun("d1", "deep", Findings, "s1", 1))
	deep.Verdicts = []FindingVerdict{{FindingID: "f-1", Verdict: VerdictDismissed, Reason: "Not reachable"}}
	second := reviewed(gRun("o1", "second", Findings, "s1", 1))
	_, _, join := gProgress(gEntered(), []Run{sec, deep, second}, hop)
	require.NotNil(t, join)
	require.Len(t, join.Findings, 1)
	assert.Equal(t, "f-1", join.Findings[0].ID)
	assert.Empty(t, join.Join.Dismissed, "kept by one branch: only kept")
	assert.Equal(t, OutcomeChangesRequested, join.Outcome())

	second.Verdicts = deep.Verdicts
	_, _, join = gProgress(gEntered(), []Run{sec, deep, second}, hop)
	require.NotNil(t, join)
	assert.Empty(t, join.Findings)
	assert.Len(t, join.Join.Dismissed, 2, "dismissed by both branches: once per dismissing run")
	assert.Equal(t, OutcomeDone, join.Outcome())
}

func TestGroupUnionDedupes(t *testing.T) {
	hop := gHop(0)
	hop.Members = []MemberHop{hop.Members[0], hop.Members[2]}
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), highF)
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1), Finding{ID: "c-1", Severity: High, Location: " Auth.go:10", Description: "Token  logged"})
	_, _, join := gProgress(gEntered(), []Run{sec, cr}, hop)
	require.NotNil(t, join)
	require.Len(t, join.Findings, 1, "the same problem from two lanes is one finding")
	assert.Equal(t, "f-1", join.Findings[0].ID)
	assert.Equal(t, []string{"s1", "c1"}, join.Findings[0].Sources)
	assert.False(t, join.Findings[0].Advisory)
	assert.Equal(t, OutcomeChangesRequested, join.Outcome())
}

func TestGroupAdvisoryFindingsNeverBlock(t *testing.T) {
	hop := gHop(0)
	hop.Members = []MemberHop{hop.Members[0], hop.Members[2]}
	hop.Members[1].Optional = true
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1))
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1), highF)
	_, _, join := gProgress(gEntered(), []Run{sec, cr}, hop)
	require.NotNil(t, join)
	require.Len(t, join.Findings, 1)
	assert.True(t, join.Findings[0].Advisory, "only an optional lane holds it")
	assert.Equal(t, OutcomeDone, join.Outcome())
	assert.Empty(t, LoopStepOf(*join).Red, "an advisory finding is no red")
	sub := highF
	sub.Advisory, sub.Sources = true, []string{"x"}
	assert.Equal(t, Finding{}.Sources, sub.submitted().Sources, "a submission never sets sources")
	assert.False(t, sub.submitted().Advisory, "nor advisory")
}

func TestGroupCodeMember(t *testing.T) {
	hop := GroupHop{Lead: "fix", Members: []MemberHop{
		{FlowHop: FlowHop{Node: "fix", Runner: Code}},
		{FlowHop: FlowHop{Node: "rev", Runner: Findings}, After: "fix"},
	}}
	fix := gRun("f1", "fix", Code, "e1", 1)
	fix.State, fix.Outputs = Submitted, []OutputRef{gFixRepo}
	fix.Policy.RequiredChecks = []string{"ci"}
	check := Check{Name: "ci", RepositoryID: "repo-1", CommitSHA: gFixRepo.CommitSHA, Provenance: ProviderVerified, Status: CheckPending}
	fix.Checks = []Check{check}

	ready, _, join := gProgress(gEntered(), []Run{fix}, hop)
	assert.Empty(t, ready, "pending checks keep the code member working")
	assert.Nil(t, join)

	fix.Checks[0].Status = CheckFailed
	ready, skipped, join := gProgress(gEntered(), []Run{fix}, hop)
	assert.Empty(t, ready)
	assert.Equal(t, []string{"rev"}, skipped, "a failed required check fails the member and stops its lane")
	require.NotNil(t, join)
	assert.Equal(t, OutcomeFailed, join.Outcome())
	assert.Equal(t, []OutputRef{gRepo}, join.Outputs, "a failed code member wrote no revision")

	fix.Checks[0].Status = CheckSuccess
	ready, _, _ = gProgress(gEntered(), []Run{fix}, hop)
	assert.Equal(t, []string{"rev"}, nodes(ready))
	rev := reviewed(gRun("r1", "rev", Findings, "f1", 1))
	_, _, join = gProgress(gEntered(), []Run{fix, rev}, hop)
	require.NotNil(t, join)
	assert.Equal(t, OutcomeDone, join.Outcome())
	assert.Equal(t, []OutputRef{gFixRepo}, join.Outputs, "the code member's revision")
	assert.Equal(t, fix.Checks, join.Checks, "with the checks recorded for it")
	assert.True(t, join.Join.changedCode())
	assert.Equal(t, RevisionDigest([]OutputRef{gFixRepo}), LoopStepOf(*join).Revision, "the ledger records the group's revision")

	// Acceptance sent back on the code member requests changes.
	fix.Decisions = []Decision{{UserID: "reviewer", Kind: RequestChanges, EvidenceDigest: fix.EvidenceDigest()}}
	_, _, join = gProgress(gEntered(), []Run{fix, rev}, hop)
	require.NotNil(t, join)
	assert.Equal(t, OutcomeChangesRequested, join.Outcome())
}

func TestGroupRevisionFromAFollowingCodeMember(t *testing.T) {
	// The answer head leads; the code member follows it and still gives
	// the group its revision.
	hop := GroupHop{Lead: "notes", Members: []MemberHop{
		{FlowHop: FlowHop{Node: "notes", Runner: Answer}},
		{FlowHop: FlowHop{Node: "fix", Runner: Code}, After: "notes"},
	}}
	notes := answered(gRun("n1", "notes", Answer, "e1", 1))
	fix := gRun("f1", "fix", Code, "n1", 1)
	fix.State, fix.Outputs = Submitted, []OutputRef{gFixRepo}
	fix.Checks = []Check{{Name: "ci", RepositoryID: "repo-1", CommitSHA: gFixRepo.CommitSHA, Provenance: ProviderVerified, Status: CheckSuccess}}
	_, _, join := gProgress(gEntered(), []Run{notes, fix}, hop)
	require.NotNil(t, join)
	assert.Equal(t, Code, join.Runner, "no review: a code join")
	assert.Equal(t, []OutputRef{gFixRepo}, join.Outputs)
	assert.Equal(t, fix.Checks, join.Checks)

	// A review after the group gets the code member's revision and checks
	// although the answer head leads, so required checks can pass on it.
	review, err := NewRun("rv", "o", "p", "i", Actor{UserID: "owner", Role: "member"},
		Request{Runner: Findings, Location: Cloud, InputDigest: "x", Policy: Policy{RequiredChecks: []string{"ci"}}}, join)
	require.NoError(t, err)
	assert.Equal(t, []OutputRef{gFixRepo}, review.Outputs)
	assert.Equal(t, fix.Checks, review.Checks)
	assert.True(t, review.ChecksPassed())
	assert.Equal(t, join.Cost, review.Cost, "successors start from the group's cost")
	review.Checks[0].Status = CheckFailed
	assert.Equal(t, CheckSuccess, join.Checks[0].Status, "the review holds a copy")

	// The code member skipped after a failed head: the join carries the
	// failed outcome with the input revision.
	_, skipped, join := gProgress(gEntered(), []Run{failedRun(gRun("n1", "notes", Answer, "e1", 1))}, hop)
	assert.Equal(t, []string{"fix"}, skipped)
	require.NotNil(t, join)
	assert.Equal(t, OutcomeFailed, join.Outcome())
	assert.Equal(t, []OutputRef{gRepo}, join.Outputs)
	assert.Empty(t, join.Checks, "the entering run's checks: none recorded")
	assert.Equal(t, "n1", join.Join.Members[0].RunID)
}

func TestGroupChecksFromTheEnteringRun(t *testing.T) {
	// No code member: the input revision with the entering run's checks.
	entered := gEntered()
	entered.Checks = []Check{{Name: "ci", RepositoryID: "repo-1", CommitSHA: gRepo.CommitSHA, Provenance: ProviderVerified, Status: CheckSuccess}}
	hop := gHop(0)
	hop.Members = []MemberHop{hop.Members[0]}
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1))
	_, _, join := gProgress(entered, []Run{sec}, hop)
	require.NotNil(t, join)
	assert.Equal(t, []OutputRef{gRepo}, join.Outputs)
	assert.Equal(t, entered.Checks, join.Checks)
}

// The join's findings are its own: people answer and dismiss them there,
// and a follower's dismissal settled its lane's question before the join.
func TestJoinDecisions(t *testing.T) {
	q := Finding{ID: "q-1", Severity: Medium, Location: "api.go", Description: "Which version wins?", Suggestion: &FindingSuggestion{Action: SuggestDecide}}
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), q)
	deep := reviewed(gRun("d1", "deep", Findings, "s1", 1))
	deep.Verdicts = []FindingVerdict{{FindingID: "q-1", Verdict: VerdictDismissed, Reason: "Only v2 is deployed."}}
	hop := gHop(0)
	hop.Members[1].When = nil
	others := []Run{reviewed(gRun("c1", "cr", Findings, "e1", 1)), answered(gRun("n1", "notes", Answer, "e1", 1))}
	_, _, join := gProgress(gEntered(), append([]Run{sec, deep}, others...), hop)
	require.NotNil(t, join)
	assert.Equal(t, 0, join.OpenDecisions(), "a follower settled it: the group's hop is not held")

	deep.Verdicts = nil
	_, _, join = gProgress(gEntered(), append([]Run{sec, deep}, others...), hop)
	require.NotNil(t, join)
	join.Version = 1
	assert.Equal(t, 1, join.OpenDecisions(), "kept by the lane: it holds the group's hop")
	_, auto := join.AutoHop()
	assert.False(t, auto)
	owner := Actor{OrgID: "o", UserID: "owner", Role: "member"}
	assert.Contains(t, join.AllowedCommands(owner, HostFacts{}), ResolveFinding, "answered on the join run")
	require.NoError(t, join.Apply(owner, Command{Type: ResolveFinding, ExpectedVersion: 1, FindingID: "q-1", Choice: ResolutionChoice("subject"), Reason: "v2"}))
	assert.Equal(t, 0, join.OpenDecisions())
	assert.NotContains(t, join.AllowedCommands(owner, HostFacts{}), Refine, "a join is refined through its members")
}

func TestFlowNextOfGroupMembersAndJoin(t *testing.T) {
	owner := Actor{UserID: "owner", Role: "member"}
	flowActor := Actor{UserID: "owner", Purpose: PurposeFlow}

	// Members never move on their own, even a code member whose checks
	// failed (no repeat of its own).
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), highF)
	sec.Version = 3
	_, _, ok := sec.FlowNext()
	assert.False(t, ok, "the group's join run follows its outcome")
	assert.Empty(t, sec.NextRunner())
	_, err := sec.Successor(owner, Command{Type: Next, ExpectedVersion: 3})
	require.ErrorIs(t, err, ErrConflict)
	assert.False(t, sec.canApplyFixes())
	code := gRun("f1", "fix", Code, "e1", 1)
	code.State, code.Outputs, code.Policy.RequiredChecks = Submitted, []OutputRef{gFixRepo}, []string{"ci"}
	code.Checks = []Check{{Name: "ci", RepositoryID: "repo-1", CommitSHA: gFixRepo.CommitSHA, Provenance: ProviderVerified, Status: CheckFailed}}
	assert.Equal(t, OutcomeRepeat, code.Outcome())
	_, _, ok = code.FlowNext()
	assert.False(t, ok)

	_, _, join := gProgress(gEntered(), []Run{sec, reviewed(gRun("d1", "deep", Findings, "s1", 1)), reviewed(gRun("c1", "cr", Findings, "e1", 1)), answered(gRun("n1", "notes", Answer, "e1", 1))}, gHop(0))
	require.NotNil(t, join)
	hop, stop, ok := join.FlowNext()
	require.True(t, ok, "the join follows the group's outcome")
	assert.Empty(t, stop)
	assert.Equal(t, "build", hop.Node)
	_, auto := join.AutoHop()
	assert.True(t, auto, "the group's outcome hop follows the normal auto rule")
	next, err := single(join.Successor(flowActor, Command{Type: Next, ExpectedVersion: 1}))
	require.NoError(t, err)
	assert.Equal(t, SuccessorRun{Runner: Code, Location: Cloud, Node: "build", Start: true}, next)
	assert.True(t, join.canApplyFixes(), "one more round from the group's changes")
}

func TestGroupJoinInLoopStops(t *testing.T) {
	join := Run{ID: "j1", Runner: Findings, State: Submitted, Cost: 7,
		Findings: []Finding{highF.submitted()},
		Join:     &Join{Outcome: OutcomeChangesRequested},
		Flow: &FlowRef{VersionID: "v1", Node: "checks", Group: &GroupRef{Node: "checks", Name: "Checks", ID: "e1"},
			Hops: map[Outcome]FlowHop{OutcomeChangesRequested: {Node: "build", Runner: Code, Back: true, InLoop: true, Location: Cloud}},
			Loop: &LoopState{Key: "quality", LoopPolicy: LoopPolicy{MaxIterations: 3, Budget: 5, StallRounds: 2}, Iteration: 1, StartCost: 1,
				Exhausted: FlowHop{Stop: "owner", Approval: true}}}}
	_, stop, _ := join.FlowNext()
	assert.Equal(t, BlockerBudget, stop, "the group's cost counts against the loop budget")

	fp := LoopPolicy{}.StallFingerprint(join.Findings)
	join.Flow.Loop.Budget = 0
	join.Flow.Loop.Fingerprints = []string{fp}
	_, stop, _ = join.FlowNext()
	assert.Equal(t, BlockerLoopStalled, stop, "the union's fingerprint repeats")

	join.Flow.Loop.Fingerprints = []string{"other"}
	_, stop, _ = join.FlowNext()
	assert.Empty(t, stop)

	join.Join.Members = []GroupMember{{Node: "fix", Runner: Code, RunID: "f2", Outcome: OutcomeDone}}
	join.Outputs = []OutputRef{gFixRepo}
	join.Flow.Loop.Iteration, join.Flow.Loop.Revision = 2, RevisionDigest([]OutputRef{gFixRepo})
	_, stop, _ = join.FlowNext()
	assert.Equal(t, BlockerLoopStalled, stop, "the code member handed back last round's revision")

	join.Flow.Loop.Iteration = 3
	_, stop, _ = join.FlowNext()
	assert.Equal(t, BlockerRepairLimit, stop)

	step := LoopStepOf(join)
	assert.Equal(t, "checks", step.Node)
	assert.Equal(t, "Checks", step.Name)
	assert.Equal(t, 7.0, step.CostTotal)
	assert.Equal(t, fp, step.Fingerprint)
	assert.Equal(t, gFixRepo.CommitSHA, step.Commit)
}

func TestSuccessorFansOutIntoGroup(t *testing.T) {
	owner := Actor{UserID: "owner", Role: "member"}
	flowActor := Actor{UserID: "owner", Purpose: PurposeFlow}
	hop := gHop(2)
	build := gEntered()
	build.Version = 2
	build.Location = Local
	build.Flow = &FlowRef{VersionID: "v1", Node: "build", Hops: map[Outcome]FlowHop{
		OutcomeDone: {Node: "checks", Name: "Checks", Runner: Findings, Auto: true, Group: &hop},
	}}
	out, err := build.Successor(owner, Command{Type: Next, ExpectedVersion: 2})
	require.NoError(t, err)
	require.Len(t, out, 2, "max parallel 2 of three lane heads")
	assert.Equal(t, []SuccessorRun{
		{Runner: Findings, Location: Cloud, Node: "sec", Start: true},
		{Runner: Findings, Location: Cloud, Node: "cr", Start: true},
	}, out, "cloud members start at once, whoever entered the group")

	_, auto := build.AutoHop()
	assert.True(t, auto, "an auto edge into a group whose heads run in the cloud")
	fanned, err := build.Successor(flowActor, Command{Type: Next, ExpectedVersion: 2})
	require.NoError(t, err)
	assert.Len(t, fanned, 2)

	local := gHop(0)
	local.Members[3].Location = Local
	build.Flow.Hops[OutcomeDone] = FlowHop{Node: "checks", Runner: Findings, Auto: true, Group: &local}
	_, auto = build.AutoHop()
	assert.False(t, auto, "a local lane head waits for a person")
	out, err = build.Successor(owner, Command{Type: Next, ExpectedVersion: 2})
	require.NoError(t, err)
	assert.Equal(t, []string{"sec", "cr", "notes"}, []string{out[0].Node, out[1].Node, out[2].Node})
	assert.Equal(t, Local, out[2].Location)
	assert.False(t, out[2].Start, "a local member waits for its developer")

	_, err = build.Successor(owner, Command{Type: Next, ExpectedVersion: 2, Location: Cloud})
	require.ErrorIs(t, err, ErrValidation, "members run where their hops are pinned")
	assert.False(t, build.CanChooseLocation(owner))

	// Retry of a member stays on its node and starts as a member.
	failed := failedRun(gRun("c1", "cr", Findings, "e1", 1))
	failed.Version = 1
	failed.Location = Cloud
	retry, err := single(failed.Successor(owner, Command{Type: Retry, ExpectedVersion: 1}))
	require.NoError(t, err)
	assert.Equal(t, "cr", retry.Node)
	assert.True(t, retry.Start)

	// A hop that starts no step starts nothing.
	build.Flow.Hops[OutcomeDone] = FlowHop{Node: "in_review"}
	out, err = build.Successor(owner, Command{Type: Next, ExpectedVersion: 2})
	require.Error(t, err)
	assert.Empty(t, out, "never a follow-up without a runner")
}

// PlaceMembers keeps one member of an execution on the developer's
// machine: a later local member moves to the cloud and starts at once; a
// retry of the local member stays local; a failed local member frees it.
func TestPlaceMembers(t *testing.T) {
	entered := gEntered()
	req := func(node string, loc Location) Request {
		return Request{Runner: Findings, Location: loc, Flow: &FlowRef{VersionID: "v1", Node: node, Group: &GroupRef{Node: "checks", ID: "e1", GroupHop: gHop(0)}}}
	}
	solo := Request{Runner: Code, Location: Local}

	out := PlaceMembers([]Run{entered}, []Request{req("sec", Local), solo, req("cr", Local), req("notes", Cloud)})
	assert.Equal(t, []Location{Local, Local, Cloud, Cloud}, []Location{out[0].Location, out[1].Location, out[2].Location, out[3].Location})
	assert.True(t, out[2].Start, "moved to the cloud: it starts at once")
	assert.False(t, out[1].Start, "outside a group: as it is")

	sec := gRun("s1", "sec", Findings, "e1", 1)
	sec.Location = Local
	out = PlaceMembers([]Run{entered, sec}, []Request{req("cr", Local), req("sec", Local)})
	assert.Equal(t, Cloud, out[0].Location, "another member runs locally")
	assert.Equal(t, Local, out[1].Location, "a retry of the local member stays local")

	sec = failedRun(sec)
	out = PlaceMembers([]Run{entered, sec}, []Request{req("cr", Local)})
	assert.Equal(t, Local, out[0].Location, "a failed local member frees the machine")
}

// MemberSuccessor places a ready member after the run it follows.
func TestMemberSuccessor(t *testing.T) {
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), highF)
	sec.Location, sec.StepMode = Local, StepModeAsk
	sec.Feedback = &Feedback{Text: "tighten it", Source: FeedbackStepDecision}
	hop := gHop(0)
	hop.Members[1].Location = ""
	s := GroupStateOf(gEntered(), []Run{sec}, gRef(hop))
	deep, _ := s.Member("deep")
	next := s.MemberSuccessor(deep.MemberHop)
	assert.Equal(t, SuccessorRun{Runner: Findings, Location: Local, StepMode: StepModeAsk, Node: "deep"}, next,
		"after sec, at its location, the entry's step mode, no lane head feedback, waiting for its developer")
	cr, _ := s.Member("cr")
	next = s.MemberSuccessor(cr.MemberHop)
	assert.Equal(t, Cloud, next.Location)
	assert.True(t, next.Start)
	assert.Equal(t, sec.Feedback, next.Feedback, "a lane head gets the entry's feedback")
}

func TestJoinEvidenceDigest(t *testing.T) {
	_, _, join := gProgress(gEntered(), []Run{reviewed(gRun("s1", "sec", Findings, "e1", 1), highF), reviewed(gRun("d1", "deep", Findings, "s1", 1)),
		reviewed(gRun("c1", "cr", Findings, "e1", 1)), answered(gRun("n1", "notes", Answer, "e1", 1))}, gHop(0))
	require.NotNil(t, join)
	digest := join.EvidenceDigest()
	plain := *join
	plain.Join = nil
	assert.NotEqual(t, plain.EvidenceDigest(), digest, "the group's record is evidence")

	same := *join
	same.Cost = 9
	same.Join = &Join{Outcome: join.Join.Outcome, Members: join.Join.Members, Answers: []Handoff{{RunID: "n1", Summary: "other words"}}}
	same.Findings = slices.Clone(join.Findings)
	same.Findings[0].DismissalReason = "known"
	assert.Equal(t, digest, same.EvidenceDigest(), "cost, answers' wording and people's notes are not evidence")

	changed := *join
	changed.Join = &Join{Outcome: OutcomeDone, Members: join.Join.Members}
	assert.NotEqual(t, digest, changed.EvidenceDigest())
}

func TestFollowedBy(t *testing.T) {
	next := Run{ID: "r1", PredecessorID: "j1", State: Ready}
	assert.True(t, FollowedBy([]Run{next}, Run{ID: "j1"}), "the predecessor counts")
	assert.False(t, FollowedBy([]Run{next}, Run{ID: "x"}))
	next.State = Cancelled
	assert.False(t, FollowedBy([]Run{next}, Run{ID: "j1"}), "only open runs")
}

// Rejoin: a join stands until a member changes under it; people's notes
// carry over to the replacement, decisions keep it.
func TestRejoin(t *testing.T) {
	hop := gHop(0)
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1), highF)
	runs := []Run{sec, reviewed(gRun("d1", "deep", Findings, "s1", 1)), reviewed(gRun("c1", "cr", Findings, "e1", 1)), answered(gRun("n1", "notes", Answer, "e1", 1))}
	s := GroupStateOf(gEntered(), runs, gRef(hop))
	require.True(t, s.Complete)
	join, err := NewJoin("j1", s, nil)
	require.NoError(t, err)
	join.Findings[0].DismissalReason = "known"
	assert.False(t, s.Rejoin(join), "the same members: it stands, notes and all")

	s = GroupStateOf(gEntered(), append(runs, join), gRef(hop))
	require.NotNil(t, s.Joined)
	assert.Equal(t, "j1", s.Joined.ID)

	late := runs[2]
	late.Cost = 4
	late.Version++
	s = GroupStateOf(gEntered(), []Run{runs[0], runs[1], late, runs[3]}, gRef(hop))
	assert.True(t, s.Rejoin(join), "a late cost changes the group's total")
	next, err := NewJoin("j2", s, &join)
	require.NoError(t, err)
	assert.Equal(t, "known", next.Findings[0].DismissalReason, "people's notes carry over")

	retry := gRun("s2", "sec", Findings, "s1", 1)
	s = GroupStateOf(gEntered(), append(runs, retry), gRef(hop))
	assert.False(t, s.Complete)
	assert.True(t, s.Rejoin(join), "a retry reopened the group")
	_, err = NewJoin("j3", s, nil)
	require.ErrorIs(t, err, ErrValidation)

	join.StepDecisions = []StepDecision{{Node: "owner", Outcome: OutcomeApproved}}
	assert.False(t, s.Rejoin(join), "decided on: it stays")
}

// StopGroup and ResumeGroup: one rule (GroupState.Check) for the
// coordinator and the views.
func TestGroupStopAndResume(t *testing.T) {
	owner := Actor{OrgID: "o", UserID: "owner", Role: "member"}
	other := Actor{OrgID: "o", UserID: "other", Role: "member"}
	admin := Actor{OrgID: "o", UserID: "admin", Role: "admin"}
	hop := gHop(0)
	sec := gRun("s1", "sec", Findings, "e1", 1)
	sec.Version = 2
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1))
	s := GroupStateOf(gEntered(), []Run{sec, cr}, gRef(hop))
	assert.Equal(t, []string{"s1"}, runIDs(s.Open()), "a clean submission is finished")
	assert.Equal(t, []string{"notes"}, nodes(s.Ready()))

	require.NoError(t, s.Check(owner, cr, StopGroup, HostFacts{}))
	require.NoError(t, s.Check(admin, cr, StopGroup, HostFacts{}))
	require.ErrorIs(t, s.Check(other, cr, StopGroup, HostFacts{}), ErrForbidden)
	require.ErrorIs(t, s.Check(Actor{UserID: "owner", Purpose: PurposeFlow}, cr, StopGroup, HostFacts{}), ErrForbidden)
	assert.Contains(t, s.AllowedCommands(owner, cr, HostFacts{}), StopGroup)

	require.ErrorIs(t, s.Check(owner, cr, ResumeGroup, HostFacts{}), ErrConflict, "progress has not stalled")
	require.NoError(t, s.Check(owner, cr, ResumeGroup, HostFacts{GroupStalled: true}))
	require.ErrorIs(t, s.Check(admin, cr, ResumeGroup, HostFacts{GroupStalled: true}), ErrForbidden, "the owner resumes")
	assert.Contains(t, s.AllowedCommands(owner, cr, HostFacts{GroupStalled: true}), ResumeGroup)
	assert.NotContains(t, s.AllowedCommands(owner, cr, HostFacts{}), ResumeGroup)

	require.ErrorIs(t, cr.Apply(owner, Command{Type: StopGroup, ExpectedVersion: cr.Version}), ErrConflict, "a finished member is not stopped")
	require.NoError(t, sec.Apply(owner, Command{Type: StopGroup, ExpectedVersion: 2}))
	assert.Equal(t, Cancelled, sec.State)
	assert.Equal(t, "owner", sec.GroupStoppedBy)
	require.ErrorIs(t, gEntered().guard(owner, Command{Type: StopGroup}), ErrConflict, "only members are stopped")

	s = GroupStateOf(gEntered(), []Run{sec, cr}, gRef(hop))
	assert.True(t, s.Stopped())
	assert.Equal(t, "owner", s.StoppedBy)
	assert.Empty(t, s.Ready(), "a stopped execution starts nothing")
	assert.True(t, s.Complete, "it joins (as failed) once nothing is open")
	m, _ := s.Member("notes")
	assert.False(t, m.Waiting)
	require.ErrorIs(t, s.Check(owner, cr, StopGroup, HostFacts{}), ErrConflict)
	require.ErrorIs(t, s.Check(owner, cr, ResumeGroup, HostFacts{GroupStalled: true}), ErrConflict)
	failed := failedRun(gRun("x1", "deep", Findings, "s1", 1))
	require.ErrorIs(t, s.Check(owner, failed, Retry, HostFacts{}), ErrConflict, "no new attempt in a stopped execution")
	assert.NotContains(t, s.AllowedCommands(owner, failed, HostFacts{}), Retry)
	assert.True(t, StopGroup.Public())
	assert.True(t, ResumeGroup.Public())
	require.ErrorIs(t, cr.Apply(owner, Command{Type: ResumeGroup, ExpectedVersion: cr.Version}), ErrValidation, "resume changes no run")
}

// GroupStateOf reports each member: its lane, current attempt, the run it
// starts after, why it was skipped, whether it waits for a slot, and its
// spend.
func TestGroupStateOf(t *testing.T) {
	hop := gHop(1)
	hop.Members = append(hop.Members, MemberHop{FlowHop: FlowHop{Node: "after_deep", Runner: Findings}, After: "deep"})
	sec := reviewed(gRun("s1", "sec", Findings, "e1", 1.5), lowF)
	cr := gRun("c1", "cr", Findings, "e1", 2)

	s := GroupStateOf(gEntered(), []Run{sec, cr}, gRef(hop))
	member := func(node string) MemberState {
		m, ok := s.Member(node)
		require.True(t, ok, node)
		return m
	}
	assert.Equal(t, "sec", hop.LaneHead("after_deep"), "a lane is named by its head")
	assert.Equal(t, []string{"after_deep", "deep", "sec"}, nodes(hop.Lane("after_deep")))
	assert.Equal(t, "sec", member("after_deep").LaneHead)
	assert.Equal(t, "cr", member("cr").LaneHead)
	assert.Equal(t, "s1", member("sec").Current.ID)
	assert.True(t, member("sec").Finished)
	assert.InDelta(t, 0.5, member("sec").Cost, 1e-9, "spend from the entering run's cost")

	deep := member("deep")
	assert.True(t, deep.Skipped)
	assert.Equal(t, SkipCondition, deep.SkipReason, "nothing high found")
	assert.Equal(t, SkipAfterSkipped, member("after_deep").SkipReason, "it follows a skipped member")

	notes := member("notes")
	assert.False(t, notes.Ready)
	assert.True(t, notes.Waiting, "one at a time: Code review holds the slot")
	assert.Empty(t, s.Ready())
	assert.Equal(t, gEntered().ID, s.Predecessor("notes").ID, "a lane head starts after the entering run")
	assert.Equal(t, "s1", s.Predecessor("after_deep").ID, "the nearest lane member that ran")
	assert.False(t, s.Complete)

	failed := failedRun(gRun("s1", "sec", Findings, "e1", 1))
	s = GroupStateOf(gEntered(), []Run{failed}, gRef(hop))
	m, _ := s.Member("deep")
	assert.Equal(t, SkipLaneFailed, m.SkipReason)
	m, _ = s.Member("after_deep")
	assert.Equal(t, SkipLaneFailed, m.SkipReason, "a failure skips the rest of the lane")

	// Every attempt counts, each from the run it followed; a chained
	// group's members start from the first group's join cost.
	retry := gRun("s2", "sec", Findings, "s1", 4.5)
	retry.State = Failed
	s = GroupStateOf(gEntered(), []Run{gRun("s1", "sec", Findings, "e1", 3), retry}, gRef(hop))
	m, _ = s.Member("sec")
	assert.InDelta(t, 3.5, m.Cost, 1e-9)
	assert.Equal(t, OutcomeFailed, m.Outcome)
	chained := gEntered()
	chained.Cost = 6
	s = GroupStateOf(chained, []Run{gRun("s1", "sec", Findings, "e1", 7.5)}, gRef(hop))
	m, _ = s.Member("sec")
	assert.InDelta(t, 1.5, m.Cost, 1e-9)

	// A pinned lane that closes a cycle ends.
	cyclic := GroupHop{Members: []MemberHop{{FlowHop: FlowHop{Node: "a"}, After: "b"}, {FlowHop: FlowHop{Node: "b"}, After: "a"}}}
	assert.Len(t, cyclic.Lane("a"), 2)
	s = GroupStateOf(gEntered(), nil, gRef(cyclic))
	assert.Empty(t, s.Ready())
}

// GroupExecution reads an execution from a subject's runs (any order);
// CheckGroup applies its rule to a run of it and nothing to other runs.
func TestGroupExecutionAndCheckGroup(t *testing.T) {
	owner := Actor{OrgID: "o", UserID: "owner", Role: "member"}
	sec := gRun("s1", "sec", Findings, "e1", 1)
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1))
	solo := Run{ID: "x", Runner: Code, State: Failed}
	_, ok := GroupExecution([]Run{sec, cr}, "e1")
	assert.False(t, ok, "the entering run is missing")
	_, ok = GroupExecution([]Run{gEntered()}, "e1")
	assert.False(t, ok, "no member ran")
	s, ok := GroupExecution([]Run{cr, solo, gEntered(), sec}, "e1")
	require.True(t, ok)
	assert.Equal(t, "checks", s.Ref.Node)
	assert.Equal(t, "e1", s.Ref.ID)
	assert.Equal(t, [][]string{{"sec", "deep"}, {"cr"}, {"notes"}}, laneNodes(s.Lanes()))

	sec.GroupStoppedBy, sec.State = "owner", Cancelled
	runs := []Run{gEntered(), sec, cr}
	failed := failedRun(gRun("c0", "cr", Findings, "e1", 1))
	require.ErrorIs(t, CheckGroup(append(runs, failed), owner, failed, Retry, HostFacts{}), ErrConflict, "no new attempt in a stopped execution")
	require.NoError(t, CheckGroup(runs, owner, solo, Retry, HostFacts{}), "outside a group: the run's own rule")
}

// Stalled: the host's stall while members wait to start, neither joined
// nor stopped.
func TestGroupStalled(t *testing.T) {
	cr := reviewed(gRun("c1", "cr", Findings, "e1", 1))
	s := GroupStateOf(gEntered(), []Run{gRun("s1", "sec", Findings, "e1", 1), cr}, gRef(gHop(0)))
	require.NotEmpty(t, s.Ready())
	assert.True(t, s.Stalled(HostFacts{GroupStalled: true}))
	assert.False(t, s.Stalled(HostFacts{}), "the host's progress did not stall")
	joined := s
	joined.Joined = &Run{ID: "j1"}
	assert.False(t, joined.Stalled(HostFacts{GroupStalled: true}), "joined")
	stopped := s
	stopped.StoppedBy = "owner"
	assert.False(t, stopped.Stalled(HostFacts{GroupStalled: true}), "stopped")
}

// MemberResult: once joined, a member's outcome and cost are the join
// run's record; before, or for a member it does not list, its own.
func TestGroupMemberResult(t *testing.T) {
	joined := GroupState{Joined: &Run{Join: &Join{Members: []GroupMember{{Node: "deep", Outcome: OutcomeDone, Cost: 9}}}}}
	outcome, cost := joined.MemberResult(MemberState{MemberHop: MemberHop{FlowHop: FlowHop{Node: "deep"}}, Cost: 0.5})
	assert.Equal(t, OutcomeDone, outcome)
	assert.InDelta(t, 9.0, cost, 1e-9)
	_, cost = joined.MemberResult(MemberState{MemberHop: MemberHop{FlowHop: FlowHop{Node: "sec"}}, Cost: 2.5})
	assert.InDelta(t, 2.5, cost, 1e-9)
}

func laneNodes(lanes [][]MemberState) [][]string {
	out := make([][]string, len(lanes))
	for i, lane := range lanes {
		for _, m := range lane {
			out[i] = append(out[i], m.Node)
		}
	}
	return out
}
