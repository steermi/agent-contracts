package activity

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode/utf8"
)

// Verdicts: a findings run that follows another findings run (a lane, a
// review after a review) may judge each upstream finding it was handed
// instead of repeating it. LaneFindings applies the verdicts along a chain.

// VerdictKind is a findings run's judgement of one upstream finding.
type VerdictKind string

const (
	// VerdictConfirmed keeps the upstream finding as it is.
	VerdictConfirmed VerdictKind = "confirmed"
	// VerdictDismissed drops it; Reason is required.
	VerdictDismissed VerdictKind = "dismissed"
	// VerdictRefined replaces it with a new finding of the same submission
	// whose Supersedes names it.
	VerdictRefined VerdictKind = "refined"
)

// MaxFindingVerdicts bounds the verdicts of one submission.
const MaxFindingVerdicts = 100

var verdictKinds = []VerdictKind{VerdictConfirmed, VerdictDismissed, VerdictRefined}

// Valid reports whether v is a known verdict.
func (v VerdictKind) Valid() bool { return slices.Contains(verdictKinds, v) }

// FindingVerdict judges one upstream finding (by its id as the run was
// handed it, LaneFindings). Reason: why (≤ MaxFindingNoteRunes; required for
// dismissed).
type FindingVerdict struct {
	FindingID string      `json:"finding_id"`
	Verdict   VerdictKind `json:"verdict"`
	Reason    string      `json:"reason,omitempty"`
}

// cleanVerdicts validates a findings submission's verdicts against the
// upstream finding ids the host handed the run (upstream) and the
// submission's own findings, and returns them with trimmed reasons:
//
//   - every verdict names a distinct upstream finding (none when the host
//     handed none: verdicts without upstream findings are refused);
//   - dismissed needs a reason; reasons are valid UTF-8 within
//     MaxFindingNoteRunes;
//   - refined is matched by a new finding whose Supersedes names it, and
//     every Supersedes id has a refined verdict.
func cleanVerdicts(in []FindingVerdict, upstream []string, findings []Finding) ([]FindingVerdict, error) {
	if len(in) > MaxFindingVerdicts {
		return nil, ErrValidation
	}
	out := make([]FindingVerdict, 0, len(in))
	refined := map[string]bool{}
	for _, v := range in {
		v.Reason = strings.TrimSpace(v.Reason)
		switch {
		case !v.Verdict.Valid(), v.FindingID == "", len(v.FindingID) > MaxFindingIDBytes,
			!slices.Contains(upstream, v.FindingID),
			slices.ContainsFunc(out, func(o FindingVerdict) bool { return o.FindingID == v.FindingID }),
			!utf8.ValidString(v.Reason), utf8.RuneCountInString(v.Reason) > MaxFindingNoteRunes,
			v.Verdict == VerdictDismissed && v.Reason == "":
			return nil, ErrValidation
		}
		if v.Verdict == VerdictRefined {
			refined[v.FindingID] = true
		}
		out = append(out, v)
	}
	superseded := map[string]bool{}
	for _, f := range findings {
		for _, id := range f.Supersedes {
			if !refined[id] {
				return nil, ErrValidation
			}
			superseded[id] = true
		}
	}
	for id := range refined {
		if !superseded[id] {
			return nil, ErrValidation
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// DismissedFinding is an upstream finding a later run of the lane
// dismissed (VerdictDismissed), with the dismissing run and its reason:
// what group results and people see as dropped.
type DismissedFinding struct {
	Finding
	Reason string `json:"reason"`
	RunID  string `json:"run_id"`
}

// LaneFindings is what a chain of findings runs (a lane, oldest first) found
// together: each run's verdicts applied to the findings handed to it, then
// its own findings added. Unanswered and confirmed upstream findings stay as
// they were; a refined one is replaced by the new finding that supersedes
// it; a dismissed one moves to dismissed with the dismissing run and its
// reason. Findings a person dismissed are not handed on. Runs of other
// runners are skipped. A later finding with the same Fingerprint as one
// already kept is dropped. A new finding whose id is already taken in the
// lane, was dropped by the run itself or exceeds MaxFindingIDBytes is
// renamed (laneID), so every id the next run is handed is unique, never
// names a finding a verdict removed, and may be named by a verdict. The
// result is in lane order; it never modifies the runs.
func LaneFindings(chain []Run) (kept []Finding, dismissed []DismissedFinding) {
	var out []Finding
	for _, r := range chain {
		if r.Runner != Findings {
			continue
		}
		drop := map[string]bool{}
		reasons := map[string]string{}
		for _, v := range r.Verdicts {
			switch v.Verdict {
			case VerdictDismissed:
				drop[v.FindingID] = true
				reasons[v.FindingID] = v.Reason
			case VerdictRefined:
				drop[v.FindingID] = true
			}
		}
		for _, f := range r.Findings {
			for _, id := range f.Supersedes {
				drop[id] = true
				delete(reasons, id)
			}
		}
		out = slices.DeleteFunc(out, func(f Finding) bool {
			if reason, ok := reasons[f.ID]; ok {
				dismissed = append(dismissed, DismissedFinding{Finding: f, Reason: reason, RunID: r.ID})
			}
			return drop[f.ID]
		})
		for _, f := range r.Findings {
			if !f.open() {
				continue
			}
			fp := f.fingerprint()
			if slices.ContainsFunc(out, func(o Finding) bool { return o.fingerprint() == fp }) {
				continue
			}
			f.Fingerprint = fp
			f.Supersedes = slices.Clone(f.Supersedes)
			if drop[f.ID] || len(f.ID) > MaxFindingIDBytes || slices.ContainsFunc(out, func(o Finding) bool { return o.ID == f.ID }) {
				f.ID = laneID(r.ID, f.ID)
			}
			out = append(out, f)
		}
	}
	return out, dismissed
}

// laneID renames a new lane finding: "<run id>/<id>" when it fits
// MaxFindingIDBytes, else a hash of both, so verdicts can always name it.
func laneID(runID, id string) string {
	if n := runID + "/" + id; len(n) <= MaxFindingIDBytes {
		return n
	}
	sum := sha256.Sum256([]byte(runID + "/" + id))
	return "lane-" + hex.EncodeToString(sum[:16])
}
