package activity

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ModelTier is a model size class a flow step may ask for instead of one
// model (0.10.0). The host maps it onto the best model of that class its
// organization can use, so the step keeps running when the organization
// changes providers.
type ModelTier string

const (
	TierFast     ModelTier = "fast"
	TierStandard ModelTier = "standard"
	TierDeep     ModelTier = "deep"
)

// Valid reports whether t is empty (no tier) or a known tier.
func (t ModelTier) Valid() bool {
	return t == "" || t == TierFast || t == TierStandard || t == TierDeep
}

// Effort is how hard a step's model thinks (0.10.0): the hosts' catalog
// vocabulary, from off to max. A model that lacks the level runs the
// nearest one it has (the host decides).
type Effort string

const (
	EffortOff    Effort = "off"
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

// Efforts lists every effort, lightest first.
var Efforts = []Effort{EffortOff, EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax}

// Valid reports whether e is empty (no effort set) or a known effort.
func (e Effort) Valid() bool {
	if e == "" {
		return true
	}
	for _, v := range Efforts {
		if e == v {
			return true
		}
	}
	return false
}

// Limits of a step's agent settings.
const (
	// MaxStepInstructions bounds AgentSettings.Instructions (characters).
	MaxStepInstructions = 4000
	// MaxStepCost bounds AgentSettings.MaxCost (USD).
	MaxStepCost = 1000
	// MaxModelIDBytes bounds a model id.
	MaxModelIDBytes = 80
)

var modelIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*$`)

// ValidModelID reports whether id is shaped like a host model id. Which
// models exist is the host's catalog; this checks the spelling only.
func ValidModelID(id string) bool {
	return len(id) <= MaxModelIDBytes && modelIDRe.MatchString(id)
}

var (
	ErrAgentModelAndTier   = errors.New("choose a model or a tier, not both")
	ErrAgentModel          = errors.New("unknown model id spelling")
	ErrAgentTier           = errors.New("tier is fast, standard or deep")
	ErrAgentEffort         = errors.New("effort is off, low, medium, high, xhigh or max")
	ErrAgentMaxCost        = errors.New("the step budget is 0 (none) to 1000 USD")
	ErrAgentInstructions   = errors.New("instructions are at most 4000 characters")
	ErrAgentNoInstructions = errors.New("a Zoe action needs instructions")
)

// AgentSettings override how a flow step's agent runs (0.10.0). Every field
// is optional; empty fields keep the host's defaults (the scope's model and
// effort, the run policy's budget, the skill's prompt alone).
//
//   - Model names one model of the host's catalog, Tier a size class the
//     host resolves among the models the organization can use; at most one.
//   - Effort is exact: it replaces the host's own effort rules for the step
//     (a skill's declared effort, escalation in later loop rounds).
//   - MaxCost caps what one run of the step may spend (USD; Run.Cost -
//     Run.StartCost), under the run policy's and the organization's
//     limits. A run that reaches it stops with BlockerStepBudget.
//   - Instructions are the flow author's extra task for the step, given to
//     the model next to its skill. A Zoe action step (the steermi:zoe
//     built-in) has no other task, so it requires them.
type AgentSettings struct {
	Model        string    `json:"model,omitempty"`
	Tier         ModelTier `json:"tier,omitempty"`
	Effort       Effort    `json:"effort,omitempty"`
	MaxCost      float64   `json:"max_cost,omitempty"`
	Instructions string    `json:"instructions,omitempty"`
}

// IsZero reports whether s overrides nothing.
func (s AgentSettings) IsZero() bool { return s == AgentSettings{} }

// Normalized trims the instructions, the settings' one spelling.
func (s AgentSettings) Normalized() AgentSettings {
	s.Instructions = strings.TrimSpace(s.Instructions)
	return s
}

// Validate checks every field's shape; whether the model exists and can run
// is the host's question.
func (s AgentSettings) Validate() error {
	switch {
	case s.Model != "" && s.Tier != "":
		return ErrAgentModelAndTier
	case s.Model != "" && !ValidModelID(s.Model):
		return ErrAgentModel
	case !s.Tier.Valid():
		return ErrAgentTier
	case !s.Effort.Valid():
		return ErrAgentEffort
	case math.IsNaN(s.MaxCost) || s.MaxCost < 0 || s.MaxCost > MaxStepCost:
		return ErrAgentMaxCost
	case !utf8.ValidString(s.Instructions) || utf8.RuneCountInString(s.Instructions) > MaxStepInstructions:
		return ErrAgentInstructions
	}
	return nil
}
