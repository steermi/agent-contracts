package activity

import (
	"encoding/json"
	"slices"
	"strings"
)

// Handoff is what a finished step leaves for the steps after it, derived
// from the run (no storage of its own beyond Run.HandoffNote). Every text
// in it is model output or a person's note: hosts give it to models as
// data, never as instructions (RenderFlowContext).
type Handoff struct {
	// Step is the run's flow node; Name the step's display name.
	Step   string `json:"step,omitempty"`
	RunID  string `json:"run_id"`
	Name   string `json:"name,omitempty"`
	Skill  string `json:"skill,omitempty"`
	Runner Runner `json:"runner"`
	// Outcome is Run.Outcome ("" while the run works).
	Outcome Outcome `json:"outcome,omitempty"`
	// Round is the loop round the run ran in (0 outside a loop).
	Round       int         `json:"round,omitempty"`
	Summary     string      `json:"summary,omitempty"`
	HandoffNote string      `json:"handoff_note,omitempty"`
	Assumptions []string    `json:"assumptions,omitempty"`
	Tried       string      `json:"tried,omitempty"`
	Outputs     []OutputRef `json:"outputs,omitempty"`
	// Findings are the run's open findings (a person's dismissal sets one
	// aside), with people's answers; Verdicts its judgements of the
	// upstream findings it was handed.
	Findings       []Finding        `json:"findings,omitempty"`
	Verdicts       []FindingVerdict `json:"verdicts,omitempty"`
	Recommendation Recommendation   `json:"recommendation,omitempty"`
	// Decisions are people's decisions at the approval nodes the run's
	// flow stopped at.
	Decisions []StepDecision `json:"decisions,omitempty"`
	// FindingsOmitted counts findings left out to fit a budget or a
	// summary depth (ContextFor); read them with read_step_result.
	FindingsOmitted int `json:"findings_omitted,omitempty"`
}

// HandoffOf is the handoff of run r. name is the step's display name from
// the pinned flow version (the only part not on the run); "" uses the
// skill's name. The handoff shares no slices with r.
func HandoffOf(r Run, name string) Handoff {
	h := Handoff{
		RunID: r.ID, Name: strings.TrimSpace(name), Runner: r.Runner, Outcome: r.Outcome(),
		Summary: r.Summary, HandoffNote: r.HandoffNote, Assumptions: slices.Clone(r.Assumptions), Tried: r.Tried,
		Outputs: slices.Clone(r.Outputs), Verdicts: slices.Clone(r.Verdicts), Recommendation: r.Recommendation,
		Decisions: slices.Clone(r.StepDecisions),
	}
	if h.Name == "" {
		h.Name = r.SkillName()
	}
	if r.Skill != nil {
		h.Skill = r.Skill.Slug
	}
	if r.Flow != nil {
		h.Step = r.Flow.Node
		if r.Flow.Loop != nil {
			h.Round = r.Flow.Loop.Iteration
		}
	}
	for _, f := range r.Findings {
		if f.open() {
			f.Supersedes = slices.Clone(f.Supersedes)
			h.Findings = append(h.Findings, f)
		}
	}
	return h
}

// StepResultPart is the part of a handoff read_step_result returns.
type StepResultPart string

const (
	PartAll      StepResultPart = "all"
	PartFindings StepResultPart = "findings"
	PartSummary  StepResultPart = "summary"
	PartOutputs  StepResultPart = "outputs"
)

var stepResultParts = []StepResultPart{PartAll, PartFindings, PartSummary, PartOutputs}

// Valid reports whether p is a known part ("" means all).
func (p StepResultPart) Valid() bool { return p == "" || slices.Contains(stepResultParts, p) }

// Part is the handoff cut to one part: the step's identity and outcome
// always; findings adds findings, verdicts and recommendation; summary the
// summary, handoff note, assumptions, tried and decisions; outputs the
// output refs; all (or "") everything.
func (h Handoff) Part(p StepResultPart) Handoff {
	if p == "" || p == PartAll {
		return h
	}
	out := Handoff{Step: h.Step, RunID: h.RunID, Name: h.Name, Skill: h.Skill, Runner: h.Runner, Outcome: h.Outcome, Round: h.Round}
	switch p {
	case PartFindings:
		out.Findings, out.Verdicts, out.Recommendation, out.FindingsOmitted = h.Findings, h.Verdicts, h.Recommendation, h.FindingsOmitted
	case PartSummary:
		out.Summary, out.HandoffNote, out.Assumptions, out.Tried, out.Decisions = h.Summary, h.HandoffNote, h.Assumptions, h.Tried, h.Decisions
	case PartOutputs:
		out.Outputs = h.Outputs
	}
	return out
}

// ReadStepResultTool is the capability that reads an earlier step's full
// handoff (CapabilitiesFor, every run runner). Hosts admit only runs of
// the caller's flow run tree that are its ancestors or settled members of a
// group it follows, and fence the result as data.
const ReadStepResultTool = "read_step_result"

// ReadStepResultInput is the tool's input: exactly one of Step (a flow
// node key on the caller's path) or RunID, and an optional Part.
type ReadStepResultInput struct {
	Step  string         `json:"step,omitempty"`
	RunID string         `json:"run_id,omitempty"`
	Part  StepResultPart `json:"part,omitempty"`
}

// Validate refuses an input naming neither or both of step and run_id, an
// over-long one or an unknown part.
func (in ReadStepResultInput) Validate() error {
	step, run := strings.TrimSpace(in.Step), strings.TrimSpace(in.RunID)
	if (step == "") == (run == "") || len(step) > MaxRunIDBytes || len(run) > MaxRunIDBytes || !in.Part.Valid() {
		return ErrValidation
	}
	return nil
}

// ReadStepResultSchema is the tool's JSON input schema.
var ReadStepResultSchema = json.RawMessage(`{"type":"object","properties":{` +
	`"step":{"type":"string","maxLength":128,"description":"Key of an earlier step of this flow on your path (as in flow_context). Give step or run_id, not both."},` +
	`"run_id":{"type":"string","maxLength":128,"description":"Run id of an earlier step (as in flow_context)."},` +
	`"part":{"type":"string","enum":["findings","summary","outputs","all"],"description":"What to read; all when omitted."}},` +
	`"additionalProperties":false}`)

// cloneHandoff copies h so the copy shares no slices with it.
func cloneHandoff(h Handoff) Handoff {
	h.Assumptions = slices.Clone(h.Assumptions)
	h.Outputs = slices.Clone(h.Outputs)
	h.Verdicts = slices.Clone(h.Verdicts)
	h.Decisions = slices.Clone(h.Decisions)
	findings := make([]Finding, 0, len(h.Findings))
	for _, f := range h.Findings {
		f.Supersedes = slices.Clone(f.Supersedes)
		findings = append(findings, f)
	}
	if h.Findings == nil {
		findings = nil
	}
	h.Findings = findings
	return h
}

// ValidateHandoff checks a submission's hand-off fields as a host boundary
// can without the run: the handoff note (cleanHandoffNote), each finding's
// supersedes bound, and the verdicts (cleanVerdicts: kind, distinct
// non-empty finding id, reason bounds, a dismissal's reason, refined
// verdicts matched by superseding findings). Which upstream findings the
// run was handed is the host's to set (HostFacts.UpstreamFindingIDs), so
// this check admits any verdict id; Run.Apply checks everything again
// against the run.
func ValidateHandoff(note string, verdicts []FindingVerdict, findings []Finding) error {
	if _, err := cleanHandoffNote(note); err != nil {
		return err
	}
	for _, f := range findings {
		if len(f.Supersedes) > MaxSupersedes {
			return ErrValidation
		}
	}
	ids := make([]string, len(verdicts))
	for i, v := range verdicts {
		ids[i] = v.FindingID
	}
	_, err := cleanVerdicts(verdicts, ids, findings)
	return err
}
