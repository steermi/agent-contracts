package hint_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/steermi/agent-contracts/activity"
	"github.com/steermi/agent-contracts/hint"
)

func TestFor(t *testing.T) {
	cases := []struct {
		name string
		in   hint.Input
		tier hint.Tier
		eff  hint.Effort
	}{
		{"build default", hint.Input{Runner: activity.Code}, hint.Standard, hint.Medium},
		{"review default", hint.Input{Runner: activity.Findings}, hint.Standard, hint.High},
		{"low skill", hint.Input{Runner: activity.Answer, SkillEffort: hint.Low}, hint.Fast, hint.Low},
		{"high skill", hint.Input{Runner: activity.Code, SkillEffort: hint.High}, hint.Deep, hint.High},
		{"loop round 2", hint.Input{Runner: activity.Code, LoopIteration: 2}, hint.Deep, hint.High},
		{"loop round 1 stays", hint.Input{Runner: activity.Code, LoopIteration: 1}, hint.Standard, hint.Medium},
		{"low skill after failure", hint.Input{Runner: activity.Code, SkillEffort: hint.Low, PriorFailed: true}, hint.Standard, hint.High},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := hint.For(c.in)
			assert.Equal(t, c.tier, h.Tier)
			assert.Equal(t, c.eff, h.Effort)
			assert.NotEmpty(t, h.Reason)
		})
	}
	assert.Contains(t, hint.For(hint.Input{Runner: activity.Code, LoopIteration: 12}).Reason, "loop round 12")
}

func TestParseEffort(t *testing.T) {
	assert.Equal(t, hint.High, hint.ParseEffort(" HIGH "))
	assert.Equal(t, hint.Effort(""), hint.ParseEffort("max"))
}

func TestFromRun(t *testing.T) {
	run := activity.Run{Runner: activity.Code, Flow: &activity.FlowRef{Loop: &activity.LoopState{Iteration: 2}}}
	assert.Equal(t, hint.Deep, hint.FromRun(run, "", nil).Tier)
	failed := activity.Run{State: activity.Failed}
	assert.True(t, hint.FromRun(activity.Run{Runner: activity.Code}, hint.Low, &failed).Effort == hint.High)
	assert.Equal(t, hint.Fast, hint.FromRun(activity.Run{Runner: activity.Answer}, hint.Low, nil).Tier)
}

func TestForStep(t *testing.T) {
	// An explicit effort wins over the skill and turns escalation off.
	h := hint.For(hint.Input{Runner: activity.Code, SkillEffort: hint.High, LoopIteration: 3,
		Step: hint.Step{Settings: activity.AgentSettings{Model: "claude-haiku-5-5", Effort: activity.EffortLow}, ModelTier: activity.TierFast}})
	assert.Equal(t, hint.Fast, h.Tier)
	assert.Equal(t, hint.Low, h.Effort)
	assert.Equal(t, "claude-haiku-5-5", h.Model)
	assert.Equal(t, "the flow step asks for claude-haiku-5-5, low effort", h.Reason)

	// A tier alone keeps escalation of the effort.
	h = hint.For(hint.Input{Runner: activity.Code, LoopIteration: 2, Step: hint.Step{Settings: activity.AgentSettings{Tier: activity.TierFast}}})
	assert.Equal(t, hint.Fast, h.Tier)
	assert.Equal(t, hint.High, h.Effort)

	// Catalog efforts clamp to the hint's three levels.
	for e, want := range map[activity.Effort]hint.Effort{activity.EffortOff: hint.Low, activity.EffortMedium: hint.Medium, activity.EffortXHigh: hint.High, activity.EffortMax: hint.High} {
		assert.Equal(t, want, hint.For(hint.Input{Runner: activity.Answer, Step: hint.Step{Settings: activity.AgentSettings{Effort: e}}}).Effort, e)
	}

	// No settings: the rules alone.
	assert.Equal(t, hint.For(hint.Input{Runner: activity.Findings}), hint.For(hint.Input{Runner: activity.Findings, Step: hint.Step{}}))
}

func TestStepModelTierIsTheModelsClass(t *testing.T) {
	// A step naming a model passes that model's class: the hint's tier
	// follows it, while the settings themselves stay valid (no tier).
	step := hint.Step{Settings: activity.AgentSettings{Model: "claude-opus-5-5"}, ModelTier: hint.Deep}
	assert.NoError(t, step.Settings.Validate())
	h := hint.For(hint.Input{Runner: activity.Answer, SkillEffort: hint.Low, Step: step})
	assert.Equal(t, hint.Deep, h.Tier)
	assert.Equal(t, "claude-opus-5-5", h.Model)

	// An unknown class keeps the rules' tier.
	h = hint.For(hint.Input{Runner: activity.Answer, SkillEffort: hint.Low, Step: hint.Step{Settings: activity.AgentSettings{Model: "x-1"}}})
	assert.Equal(t, hint.Fast, h.Tier)
}
