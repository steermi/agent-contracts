package activity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runningFindings() Run {
	return Run{ID: "deep", Runner: Findings, State: Running, OwnerID: "owner", Version: 2, InputDigest: "in"}
}

func submitFindings(r *Run, c Command) error {
	c.Type, c.ExpectedVersion = SubmitFindings, r.Version
	if c.Summary == "" {
		c.Summary = "s"
	}
	if c.Recommendation == "" {
		c.Recommendation = ChangesRequested
	}
	return r.Apply(Actor{UserID: "owner", Role: "member"}, c)
}

func TestSubmitFindingsFillsFingerprint(t *testing.T) {
	r := runningFindings()
	require.NoError(t, submitFindings(&r, Command{Findings: []Finding{
		{ID: "f1", Severity: High, Location: " a.go:3 ", Description: "Nil  map"},
		{ID: "f2", Severity: Low, Description: "x", Fingerprint: "forged"},
	}}))
	assert.Equal(t, FindingFingerprint(Finding{Severity: High, Location: "A.go:3", Description: "nil map"}), r.Findings[0].Fingerprint,
		"severity, location and wording, normalized")
	assert.Len(t, r.Findings[0].Fingerprint, 64)
	assert.Equal(t, FindingFingerprint(Finding{Severity: Low, Description: "x"}), r.Findings[1].Fingerprint,
		"a submitted fingerprint is never trusted")

	forged := runningFindings()
	require.NoError(t, submitFindings(&forged, Command{Findings: []Finding{{ID: "f", Severity: Low, Description: "x", Fingerprint: strings.Repeat("a", 500)}}}))
	assert.Len(t, forged.Findings[0].Fingerprint, 64, "overwritten, not refused")
}

func TestSubmitFindingsVerdicts(t *testing.T) {
	upstream := []string{"u1", "u2", "u3"}
	refine := Finding{ID: "n1", Severity: Medium, Description: "narrower", Supersedes: []string{"u2"}}
	for name, tc := range map[string]struct {
		cmd Command
		err error
	}{
		"confirm, dismiss, refine": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Findings: []Finding{refine}, Verdicts: []FindingVerdict{
			{FindingID: "u1", Verdict: VerdictConfirmed}, {FindingID: "u3", Verdict: VerdictDismissed, Reason: " PDF path is safe "}, {FindingID: "u2", Verdict: VerdictRefined}}}},
		"no verdicts, no upstream":   {cmd: Command{Findings: []Finding{{ID: "n1", Severity: Low, Description: "x"}}}},
		"verdict without upstream":   {cmd: Command{Verdicts: []FindingVerdict{{FindingID: "u1", Verdict: VerdictConfirmed}}}, err: ErrValidation},
		"unknown upstream id":        {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "zz", Verdict: VerdictConfirmed}}}, err: ErrValidation},
		"unknown verdict":            {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u1", Verdict: "maybe"}}}, err: ErrValidation},
		"duplicate verdict":          {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u1", Verdict: VerdictConfirmed}, {FindingID: "u1", Verdict: VerdictConfirmed}}}, err: ErrValidation},
		"dismissed without a reason": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u1", Verdict: VerdictDismissed, Reason: "  "}}}, err: ErrValidation},
		"reason too long": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{
			{FindingID: "u1", Verdict: VerdictDismissed, Reason: strings.Repeat("é", MaxFindingNoteRunes+1)}}}, err: ErrValidation},
		"refined without a replacement": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u2", Verdict: VerdictRefined}}}, err: ErrValidation},
		"supersedes without refined": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Findings: []Finding{refine},
			Verdicts: []FindingVerdict{{FindingID: "u2", Verdict: VerdictConfirmed}}}, err: ErrValidation},
		"supersedes without any verdict": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Findings: []Finding{refine}}, err: ErrValidation},
		"duplicate supersedes": {cmd: Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u2", Verdict: VerdictRefined}},
			Findings: []Finding{{ID: "n1", Severity: Low, Description: "x", Supersedes: []string{"u2", "u2"}}}}, err: ErrValidation},
	} {
		t.Run(name, func(t *testing.T) {
			r := runningFindings()
			err := submitFindings(&r, tc.cmd)
			if tc.err != nil {
				assert.ErrorIs(t, err, tc.err)
				assert.Equal(t, Running, r.State, "a refused submission changes nothing")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, Submitted, r.State)
			assert.Len(t, r.Verdicts, len(tc.cmd.Verdicts))
		})
	}
	r := runningFindings()
	require.NoError(t, submitFindings(&r, Command{Facts: HostFacts{UpstreamFindingIDs: upstream}, Verdicts: []FindingVerdict{{FindingID: "u1", Verdict: VerdictDismissed, Reason: " safe "}}}))
	assert.Equal(t, "safe", r.Verdicts[0].Reason, "reasons are trimmed")
}

func TestVerdictsAreEvidence(t *testing.T) {
	r := submittedFindingsRun()
	before := r.EvidenceDigest()
	r.HandoffNote = "a note"
	assert.Equal(t, before, r.EvidenceDigest(), "the handoff note is not evidence")
	r.Verdicts = []FindingVerdict{{FindingID: "u1", Verdict: VerdictConfirmed}}
	assert.NotEqual(t, before, r.EvidenceDigest(), "verdicts decide what later steps work from")
}

func TestHandoffNoteOnBothSubmits(t *testing.T) {
	owner := Actor{UserID: "o"}
	out := []OutputRef{{Kind: RefDocs, ResourceID: "d", Revision: "1", Hash: strings.Repeat("a", 64)}}
	a := Run{ID: "a", Runner: Answer, State: Running, Version: 1, OwnerID: "o"}
	require.ErrorIs(t, a.Apply(owner, Command{Type: Submit, ExpectedVersion: 1, Outputs: out, HandoffNote: strings.Repeat("x", MaxHandoffNoteRunes+1)}), ErrValidation)
	require.NoError(t, a.Apply(owner, Command{Type: Submit, ExpectedVersion: 1, Outputs: out, HandoffNote: "  the PDF path is safe "}))
	assert.Equal(t, "the PDF path is safe", a.HandoffNote)

	f := runningFindings()
	require.ErrorIs(t, submitFindings(&f, Command{HandoffNote: strings.Repeat("x", MaxHandoffNoteRunes+1)}), ErrValidation)
	require.NoError(t, submitFindings(&f, Command{HandoffNote: strings.Repeat("é", MaxHandoffNoteRunes)}))
	assert.Equal(t, strings.Repeat("é", MaxHandoffNoteRunes), f.HandoffNote)
}

func laneRun(id string, findings []Finding, verdicts ...FindingVerdict) Run {
	return Run{ID: id, Runner: Findings, State: Submitted, Findings: findings, Verdicts: verdicts}
}

func ids(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return out
}

func TestLaneFindings(t *testing.T) {
	a1 := Finding{ID: "f1", Severity: High, Location: "a.go", Description: "unsafe path"}
	a2 := Finding{ID: "f2", Severity: Medium, Description: "missing test"}
	a3 := Finding{ID: "f3", Severity: Low, Description: "typo"}
	first := laneRun("r1", []Finding{a1, a2, a3})
	for name, tc := range map[string]struct {
		chain     []Run
		want      []string
		dismissed []DismissedFinding
		check     func(t *testing.T, got []Finding)
	}{
		"one run": {chain: []Run{first}, want: []string{"f1", "f2", "f3"}},
		"unanswered stay, confirmed stay": {chain: []Run{first, laneRun("r2", nil, FindingVerdict{FindingID: "f1", Verdict: VerdictConfirmed})},
			want: []string{"f1", "f2", "f3"}},
		"dismissed dropped with its reason": {chain: []Run{first, laneRun("r2", nil, FindingVerdict{FindingID: "f1", Verdict: VerdictDismissed, Reason: "safe"})},
			want: []string{"f2", "f3"}, dismissed: []DismissedFinding{{Finding: a1, Reason: "safe", RunID: "r2"}}},
		"new finding reuses a dismissed id": {chain: []Run{first, laneRun("r2",
			[]Finding{{ID: "f1", Severity: Medium, Description: "no test for empty rows"}},
			FindingVerdict{FindingID: "f1", Verdict: VerdictDismissed, Reason: "safe"})},
			want: []string{"f2", "f3", "r2/f1"}, dismissed: []DismissedFinding{{Finding: a1, Reason: "safe", RunID: "r2"}}},
		"new finding reuses a refined id": {chain: []Run{first, laneRun("r2",
			[]Finding{{ID: "f1", Severity: High, Description: "narrower", Supersedes: []string{"f1"}}},
			FindingVerdict{FindingID: "f1", Verdict: VerdictRefined})},
			want: []string{"f2", "f3", "r2/f1"}},
		"long renamed id is bounded": {chain: []Run{first, laneRun(strings.Repeat("r", 130), []Finding{{ID: "f1", Severity: Low, Description: "other"}})},
			check: func(t *testing.T, got []Finding) {
				require.Len(t, got, 4)
				assert.LessOrEqual(t, len(got[3].ID), MaxFindingIDBytes)
				assert.True(t, strings.HasPrefix(got[3].ID, "lane-"))
			}},
		"over-long new id is renamed": {chain: []Run{laneRun("r1", []Finding{{ID: strings.Repeat("x", MaxFindingIDBytes+1), Severity: Low, Description: "d"}})},
			check: func(t *testing.T, got []Finding) {
				require.Len(t, got, 1)
				assert.LessOrEqual(t, len(got[0].ID), MaxFindingIDBytes)
			}},
		"refined replaced": {chain: []Run{first, laneRun("r2",
			[]Finding{{ID: "n1", Severity: High, Description: "path join without clean", Supersedes: []string{"f1"}}},
			FindingVerdict{FindingID: "f1", Verdict: VerdictRefined})},
			want: []string{"f2", "f3", "n1"},
			check: func(t *testing.T, got []Finding) {
				assert.Equal(t, []string{"f1"}, got[2].Supersedes)
			}},
		"new ones added, colliding id renamed": {chain: []Run{first, laneRun("r2", []Finding{{ID: "f1", Severity: Critical, Description: "secret in log"}})},
			want: []string{"f1", "f2", "f3", "r2/f1"}},
		"same fingerprint deduped": {chain: []Run{first, laneRun("r2", []Finding{{ID: "x", Severity: High, Location: "A.go", Description: "Unsafe  path"}})},
			want: []string{"f1", "f2", "f3"}},
		"person-dismissed upstream not handed on": {chain: []Run{laneRun("r1", []Finding{a1, {ID: "f2", Severity: Low, Description: "d", DismissalReason: "no"}})},
			want: []string{"f1"}},
		"verdicts on renamed id": {chain: []Run{first,
			laneRun("r2", []Finding{{ID: "f1", Severity: Critical, Description: "secret in log"}}),
			laneRun("r3", nil, FindingVerdict{FindingID: "r2/f1", Verdict: VerdictDismissed, Reason: "test fixture"})},
			want: []string{"f1", "f2", "f3"}, dismissed: []DismissedFinding{{Finding: Finding{ID: "r2/f1", Severity: Critical, Description: "secret in log",
				Fingerprint: FindingFingerprint(Finding{Severity: Critical, Description: "secret in log"})}, Reason: "test fixture", RunID: "r3"}}},
		"three deep": {chain: []Run{first,
			laneRun("r2", []Finding{{ID: "n1", Severity: Medium, Description: "narrow", Supersedes: []string{"f2"}}},
				FindingVerdict{FindingID: "f2", Verdict: VerdictRefined}, FindingVerdict{FindingID: "f3", Verdict: VerdictDismissed, Reason: "style"}),
			laneRun("r3", nil, FindingVerdict{FindingID: "n1", Verdict: VerdictDismissed, Reason: "covered"})},
			want: []string{"f1"}},
		"other runners skipped": {chain: []Run{{ID: "b", Runner: Code, Findings: []Finding{a3}}, first}, want: []string{"f1", "f2", "f3"}},
		"empty":                 {chain: nil, want: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, dismissed := LaneFindings(tc.chain)
			if tc.want != nil {
				assert.Equal(t, tc.want, ids(got))
			}
			for i := range tc.dismissed {
				tc.dismissed[i].Fingerprint = cmpOr(tc.dismissed[i].Fingerprint, FindingFingerprint(tc.dismissed[i].Finding))
			}
			if name != "three deep" {
				assert.Equal(t, tc.dismissed, dismissed)
			} else {
				assert.Equal(t, []string{"f3", "n1"}, []string{dismissed[0].ID, dismissed[1].ID})
				assert.Equal(t, []string{"style", "covered"}, []string{dismissed[0].Reason, dismissed[1].Reason})
				assert.Equal(t, []string{"r2", "r3"}, []string{dismissed[0].RunID, dismissed[1].RunID})
			}
			for _, f := range got {
				assert.Len(t, f.Fingerprint, 64, "every lane finding carries its fingerprint")
			}
			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
	assert.Empty(t, first.Findings[0].Fingerprint, "the runs are not modified")
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
