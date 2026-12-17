// Package hint suggests how much model a run deserves. Steermi names a tier
// and an effort, never a model: cloud runs map the tier onto the
// organization's catalog, local runs onto the developer's agent profile.
// The suggestion is advice; nothing is authorized or blocked by it.
package hint

import (
	"strconv"
	"strings"

	"github.com/steermi/agent-contracts/activity"
)

// Tier is a model size class: activity.ModelTier, the one tier vocabulary
// (0.10.0; its Valid accepts "" as no tier).
type Tier = activity.ModelTier

const (
	Fast     = activity.TierFast
	Standard = activity.TierStandard
	Deep     = activity.TierDeep
)

// Effort is how hard the model should think.
type Effort string

const (
	Low    Effort = "low"
	Medium Effort = "medium"
	High   Effort = "high"
)

// Valid reports whether e is a known effort.
func (e Effort) Valid() bool { return e == Low || e == Medium || e == High }

// ParseEffort reads a skill's metadata value ("" or unknown → "").
func ParseEffort(s string) Effort {
	e := Effort(strings.ToLower(strings.TrimSpace(s)))
	if e.Valid() {
		return e
	}
	return ""
}

// Hint is the suggestion carried by a launch bundle.
type Hint struct {
	Tier   Tier   `json:"tier"`
	Effort Effort `json:"effort"`
	// Reason is one human sentence shown next to the suggestion.
	Reason string `json:"reason"`
	// Model is the host model id a flow step names (activity.AgentSettings
	// .Model; 0.10.0), empty otherwise. A local agent may run it when its
	// vendor offers it; Tier stays the portable suggestion.
	Model string `json:"model,omitempty"`
}

// Input is what the suggestion is derived from.
type Input struct {
	Runner activity.Runner
	// SkillEffort is the skill's `metadata.steermi-effort` ("" = unset).
	SkillEffort Effort
	// LoopIteration is the run's round inside a flow loop (0 = not in one).
	LoopIteration int
	// PriorFailed: the run follows a failed run or a review that asked for
	// changes (retry, apply fixes).
	PriorFailed bool
	// Step is the run's flow step (zero = none; 0.10.0).
	Step Step
}

// Step is what a flow step asks of its run's model (0.10.0): its settings
// and, when they name a model, that model's size class as the host's
// catalog knows it (Settings.Tier names a class directly instead).
type Step struct {
	Settings activity.AgentSettings
	// ModelTier is the tier of Settings.Model ("" = unknown or no model).
	ModelTier Tier
}

// tier is the class the step asks for: its tier, else its model's.
func (s Step) tier() Tier {
	if s.Settings.Tier != "" {
		return s.Settings.Tier
	}
	return s.ModelTier
}

// For returns the suggestion for in. Rules, in order:
//  1. the skill's declared effort sets the base (low → fast, high → deep);
//     unset: findings runs think harder (standard/high), others standard/medium;
//  2. a second or later loop round, or a run after a failure, escalates one
//     tier and sets effort high;
//  3. the flow step's settings (Input.Step) win: its tier, its model and its
//     effort (clamped to low..high; an explicit effort turns escalation off).
func For(in Input) Hint {
	h := Hint{Tier: Standard, Effort: Medium, Reason: "default for " + runnerName(in.Runner)}
	switch in.SkillEffort {
	case Low:
		h = Hint{Tier: Fast, Effort: Low, Reason: "the skill declares low effort"}
	case High:
		h = Hint{Tier: Deep, Effort: High, Reason: "the skill declares high effort"}
	case Medium:
		h.Reason = "the skill declares medium effort"
	default:
		if in.Runner == activity.Findings {
			h.Effort = High
			h.Reason = "findings skills read carefully"
		}
	}
	escalate := ""
	switch {
	case in.Step.Settings.Effort != "":
		// The author chose the effort: no escalation.
	case in.LoopIteration >= 2:
		escalate = "loop round " + strconv.Itoa(in.LoopIteration)
	case in.PriorFailed:
		escalate = "the previous run did not pass"
	}
	if escalate != "" {
		switch h.Tier {
		case Fast:
			h.Tier = Standard
		default:
			h.Tier = Deep
		}
		h.Effort = High
		h.Reason = escalate + "; " + h.Reason
	}
	return withStep(h, in.Step)
}

// withStep applies a flow step's settings to h.
func withStep(h Hint, step Step) Hint {
	s := step.Settings
	var parts []string
	if t := step.tier(); t != "" && t.Valid() {
		h.Tier = t
	}
	if s.Model != "" {
		h.Model = s.Model
		parts = append(parts, s.Model)
	} else if s.Tier != "" {
		parts = append(parts, string(s.Tier)+" model")
	}
	if s.Effort != "" && s.Effort.Valid() {
		h.Effort = clamp(s.Effort)
		parts = append(parts, string(s.Effort)+" effort")
	}
	if len(parts) > 0 {
		h.Reason = "the flow step asks for " + strings.Join(parts, ", ")
	}
	return h
}

// clamp maps a catalog effort onto the hint's three levels.
func clamp(e activity.Effort) Effort {
	switch e {
	case activity.EffortOff, activity.EffortLow:
		return Low
	case activity.EffortMedium:
		return Medium
	}
	return High
}

func runnerName(r activity.Runner) string {
	if r == "" {
		return "this run"
	}
	return string(r) + " skills"
}

// FromRun is For applied to a run: its runner, its loop round and whether its
// predecessor (nil = none) failed or was a findings run that asked for changes.
func FromRun(run activity.Run, skillEffort Effort, predecessor *activity.Run) Hint {
	return FromStep(run, skillEffort, predecessor, Step{})
}

// FromStep is FromRun with the run's flow step (zero = none).
func FromStep(run activity.Run, skillEffort Effort, predecessor *activity.Run, step Step) Hint {
	in := Input{Runner: run.Runner, SkillEffort: skillEffort, Step: step}
	if run.Flow != nil && run.Flow.Loop != nil {
		in.LoopIteration = run.Flow.Loop.Iteration
	}
	if predecessor != nil {
		in.PriorFailed = predecessor.State == activity.Failed || predecessor.Outcome() == activity.OutcomeChangesRequested
	}
	return For(in)
}
