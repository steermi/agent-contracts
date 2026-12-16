package flow_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/steermi/agent-contracts/activity"
	"github.com/steermi/agent-contracts/flow"
)

const testChannel = "0f8fad5b-d9cb-469f-a165-70867728950e"

// notifyFlow is the default flow with a notify node on Review's failed exit
// (before the hand-off) and one after the In review status (before End).
func notifyFlow() flow.Graph {
	g := flow.Default()
	g.Nodes = append(g.Nodes,
		flow.Node{Key: "alert", Type: flow.NodeNotify, Name: "Tell the team",
			Notify: &activity.NotifyTarget{ChannelRef: activity.ChannelRef{Slot: "default"}, Text: "Review failed, someone please look."}},
		flow.Node{Key: "announce", Type: flow.NodeNotify, Notify: &activity.NotifyTarget{ChannelRef: activity.ChannelRef{ChannelID: testChannel}}})
	edge(&g, "review", activity.OutcomeFailed).To = "alert"
	edge(&g, "in_review", activity.OutcomeDone).To = "announce"
	g.Edges = append(g.Edges,
		flow.Edge{From: "alert", To: "owner", On: activity.OutcomeDone},
		flow.Edge{From: "announce", To: "end", On: activity.OutcomeDone})
	return g
}

func TestNotifyNodesArePinnedOnHops(t *testing.T) {
	r := resolved(notifyFlow())
	require.NoError(t, r.Validate(flow.Options{}))
	ref, ok := r.Ref("v", "review", nil)
	require.True(t, ok)

	failed := ref.Hops[activity.OutcomeFailed]
	assert.Equal(t, []activity.FlowNotify{{Node: "alert", NotifyTarget: activity.NotifyTarget{ChannelRef: activity.ChannelRef{Slot: "default"}, Text: "Review failed, someone please look."}}}, failed.Notifies)
	assert.Equal(t, "owner", failed.Stop)
	assert.True(t, failed.Approval, "the post happens on the way to the hand-off")

	approved := ref.Hops[activity.OutcomeApproved]
	assert.Equal(t, []activity.StatusTarget{{Category: "in_review"}}, approved.Statuses)
	assert.Equal(t, []activity.FlowNotify{{Node: "announce", NotifyTarget: activity.NotifyTarget{ChannelRef: activity.ChannelRef{ChannelID: testChannel}}}}, approved.Notifies, "after the status, in order")
	assert.Equal(t, "end", approved.Stop)

	assert.Empty(t, ref.Hops[activity.OutcomeChangesRequested].Notifies)
}

func TestNotifyWithoutDoneEdgeStopsThere(t *testing.T) {
	g := notifyFlow()
	g.Edges = g.Edges[:len(g.Edges)-1] // announce has no done edge
	ref, _ := resolved(g).Ref("v", "review", nil)
	hop := ref.Hops[activity.OutcomeApproved]
	assert.Equal(t, "announce", hop.Stop)
	assert.Len(t, hop.Notifies, 1)
}

func TestNotifyValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(g *flow.Graph)
	}{
		{"no target", func(g *flow.Graph) { node(g, "alert").Notify = nil }},
		{"slot and channel", func(g *flow.Graph) { node(g, "alert").Notify.ChannelID = testChannel }},
		{"bad slot", func(g *flow.Graph) { node(g, "alert").Notify.Slot = "Team Alerts" }},
		{"bad channel", func(g *flow.Graph) {
			node(g, "announce").Notify.ChannelID = "C0ENG"
		}},
		{"long text", func(g *flow.Graph) {
			node(g, "alert").Notify.Text = string(make([]rune, flow.MaxNotifyTextLength+1))
		}},
		{"notify on another node", func(g *flow.Graph) {
			node(g, "end").Notify = &activity.NotifyTarget{ChannelRef: activity.ChannelRef{Slot: "default"}}
		}},
		{"auto edge into notify", func(g *flow.Graph) { edge(g, "review", activity.OutcomeFailed).Start = flow.ModeAuto }},
		{"cycle of notify and status", func(g *flow.Graph) {
			edge(g, "announce", activity.OutcomeDone).To = "in_review"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := notifyFlow()
			tt.mutate(&g)
			err := resolved(g).Validate(flow.Options{})
			assert.ErrorIs(t, err, flow.ErrInvalid)
		})
	}
}

func TestNotifyNotInDocPageFlows(t *testing.T) {
	g := flow.Graph{
		Subject: flow.SubjectDocPage, Start: "plan",
		Nodes: []flow.Node{
			{Key: "plan", Type: flow.NodeAgent, Skill: "steermi:plan"},
			{Key: "tell", Type: flow.NodeNotify, Notify: &activity.NotifyTarget{ChannelRef: activity.ChannelRef{Slot: "default"}}},
			{Key: "end", Type: flow.NodeEnd},
		},
		Edges: []flow.Edge{{From: "plan", To: "tell", On: activity.OutcomeDone}, {From: "tell", To: "end", On: activity.OutcomeDone}},
	}
	err := resolved(g).Validate(flow.Options{})
	require.ErrorIs(t, err, flow.ErrInvalid)
	assert.Contains(t, err.Error(), "docs page flows have no channel posts")
}
