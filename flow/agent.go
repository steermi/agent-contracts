package flow

import (
	"strings"

	"github.com/steermi/agent-contracts/activity"
	"github.com/steermi/agent-contracts/skill/builtin"
)

// validateAgentSettings checks a node's agent settings (activity.AgentSettings):
// only agent steps have them, their shape is valid, and a Zoe action step
// (the steermi:zoe built-in) has instructions, its only task.
func validateAgentSettings(n Node, add func(code IssueCode, node, field, format string, args ...any)) {
	if n.Type != NodeAgent {
		if !n.Agent.IsZero() {
			add("", n.Key, "agent", "only agent steps have model settings")
		}
		return
	}
	if err := n.Agent.Validate(); err != nil {
		add("", n.Key, "agent", "%s", err)
	}
	if n.Skill == builtin.ZoeID && strings.TrimSpace(n.Agent.Instructions) == "" {
		add(IssueZoeInstructions, n.Key, "agent", "%s", activity.ErrAgentNoInstructions)
	}
}
