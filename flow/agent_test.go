package flow_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/steermi/agent-contracts/activity"
	"github.com/steermi/agent-contracts/flow"
	"github.com/steermi/agent-contracts/skill/builtin"
)

// agentFlow is the default flow with step settings on Build and Review and
// a Zoe action that summarizes after the In review status.
func agentFlow() flow.Graph {
	g := flow.Default()
	node(&g, "build").Agent = activity.AgentSettings{Model: "claude-opus-5-5", Effort: activity.EffortHigh, MaxCost: 8}
	node(&g, "review").Agent = activity.AgentSettings{Tier: activity.TierStandard, Effort: activity.EffortHigh}
	g.Nodes = append(g.Nodes, flow.Node{Key: "summary", Type: flow.NodeAgent, Name: "Summarize", Skill: builtin.ZoeID,
		Agent: activity.AgentSettings{Tier: activity.TierFast, Effort: activity.EffortLow, Instructions: "Summarize the story for the team."}})
	edge(&g, "in_review", activity.OutcomeDone).To = "summary"
	g.Edges = append(g.Edges, flow.Edge{From: "summary", To: "end", On: activity.OutcomeDone})
	return g
}

func TestAgentSettingsValidate(t *testing.T) {
	require.NoError(t, resolved(agentFlow()).Validate(flow.Options{}))
}

func TestAgentSettingsValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(g *flow.Graph)
		want   string
	}{
		{"model and tier", func(g *flow.Graph) { node(g, "build").Agent.Tier = activity.TierDeep }, "not both"},
		{"bad model", func(g *flow.Graph) { node(g, "build").Agent.Model = "Claude Opus" }, "model id"},
		{"bad tier", func(g *flow.Graph) { node(g, "review").Agent.Tier = "huge" }, "tier is"},
		{"bad effort", func(g *flow.Graph) { node(g, "review").Agent.Effort = "extreme" }, "effort is"},
		{"negative budget", func(g *flow.Graph) { node(g, "build").Agent.MaxCost = -1 }, "step budget"},
		{"budget too high", func(g *flow.Graph) { node(g, "build").Agent.MaxCost = activity.MaxStepCost + 1 }, "step budget"},
		{"long instructions", func(g *flow.Graph) {
			node(g, "build").Agent.Instructions = strings.Repeat("x", activity.MaxStepInstructions+1)
		}, "4000"},
		{"settings on a status node", func(g *flow.Graph) {
			node(g, "in_review").Agent = activity.AgentSettings{Effort: activity.EffortLow}
		}, "only agent steps have model settings"},
		{"zoe action without instructions", func(g *flow.Graph) { node(g, "summary").Agent.Instructions = "  " }, "needs instructions"},
		{"zoe action without settings", func(g *flow.Graph) { node(g, "summary").Agent = activity.AgentSettings{} }, "needs instructions"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := agentFlow()
			tt.mutate(&g)
			err := resolved(g).Validate(flow.Options{})
			require.ErrorIs(t, err, flow.ErrInvalid)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestZoeActionIssueCode(t *testing.T) {
	g := agentFlow()
	node(&g, "summary").Agent.Instructions = ""
	var issues flow.Issues
	require.ErrorAs(t, resolved(g).Validate(flow.Options{}), &issues)
	require.Len(t, issues, 1)
	assert.Equal(t, flow.IssueZoeInstructions, issues[0].Code)
	assert.Equal(t, "summary", issues[0].Node)
}

func TestAgentSettingsNormalized(t *testing.T) {
	g := flow.Default()
	node(&g, "plan").Agent = activity.AgentSettings{}
	node(&g, "build").Agent = activity.AgentSettings{Instructions: "  focus on tests \n"}
	data, err := json.Marshal(g)
	require.NoError(t, err)
	var back flow.Graph
	require.NoError(t, json.Unmarshal(data, &back))
	plan, _ := back.Node("plan")
	assert.True(t, plan.Agent.IsZero(), "empty settings are no settings")
	build, _ := back.Node("build")
	assert.Equal(t, "focus on tests", build.Agent.Instructions)

	assert.Equal(t, flow.Default().Digest(), func() string {
		d := flow.Default()
		node(&d, "plan").Agent = activity.AgentSettings{}
		return d.Digest()
	}(), "empty settings keep the digest")
	assert.NotEqual(t, flow.Default().Digest(), agentFlow().Digest())
}

func TestRequiredNodeKeepsAgentSettings(t *testing.T) {
	parent := flow.Default()
	node(&parent, "review").Required = true
	node(&parent, "review").Agent = activity.AgentSettings{Model: "claude-opus-5-5"}
	child := flow.Default()
	node(&child, "review").Required = true
	node(&child, "review").Agent = activity.AgentSettings{Model: "claude-haiku-5-5"}
	err := resolved(child).Validate(flow.Options{Parent: &parent})
	require.ErrorIs(t, err, flow.ErrInvalid)
	assert.Contains(t, err.Error(), "keeps its model settings")

	node(&child, "review").Agent = activity.AgentSettings{Model: "claude-opus-5-5"}
	assert.NoError(t, resolved(child).Validate(flow.Options{Parent: &parent}))
}

func TestNotifyInclude(t *testing.T) {
	g := notifyFlow()
	node(&g, "announce").Notify.Include = activity.NotifyIncludeAnswer
	require.NoError(t, resolved(g).Validate(flow.Options{}))
	ref, _ := resolved(g).Ref("v", "review", nil)
	assert.Equal(t, activity.NotifyIncludeAnswer, ref.Hops[activity.OutcomeApproved].Notifies[0].Include, "pinned on the hop")

	node(&g, "announce").Notify.Include = "everything"
	err := resolved(g).Validate(flow.Options{})
	require.ErrorIs(t, err, flow.ErrInvalid)
	assert.Contains(t, err.Error(), "include is empty or answer")
}
