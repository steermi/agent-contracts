package activity

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgentSettingsShape(t *testing.T) {
	assert.True(t, AgentSettings{}.IsZero())
	assert.NoError(t, AgentSettings{Model: "claude-opus-5-5", Effort: EffortMax, MaxCost: 12.5, Instructions: "x"}.Validate())
	assert.NoError(t, AgentSettings{Model: "openrouter/kimi-k3"}.Validate())
	assert.ErrorIs(t, AgentSettings{MaxCost: math.NaN()}.Validate(), ErrAgentMaxCost)
	assert.ErrorIs(t, AgentSettings{Model: "a", Tier: TierFast}.Validate(), ErrAgentModelAndTier)
	assert.ErrorIs(t, AgentSettings{Instructions: string([]byte{0xff})}.Validate(), ErrAgentInstructions)
	assert.Equal(t, "do it", AgentSettings{Instructions: " do it\n"}.Normalized().Instructions)
	assert.False(t, ValidModelID(""))
	assert.False(t, ValidModelID("-opus"))
}
