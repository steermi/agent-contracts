package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The Docs tools that read across every area the person reads belong to the
// person's own chat at every scope, never to a run.
func TestPersonChatDocsToolsArePersonChatOnly(t *testing.T) {
	for _, scope := range []string{"organization", "workspace", "team", "project"} {
		for _, name := range personChatDocsTools {
			assert.True(t, CapabilitiesFor("", scope).Allows(name), "%s %s", scope, name)
			for _, r := range []Runner{Answer, Findings, Code} {
				assert.False(t, CapabilitiesFor(r, scope).Allows(name), "%s %s %s", r, scope, name)
			}
		}
	}
}

func TestHarnessToolsOnlyInPersonChat(t *testing.T) {
	for _, tool := range []string{CheckHarnessTool, ProposeHarnessTool} {
		assert.True(t, CapabilitiesFor("", "project").Allows(tool), tool)
		assert.True(t, CapabilitiesFor("", "team").Allows(tool), tool)
		for _, r := range []Runner{Answer, Code, Findings} {
			assert.False(t, CapabilitiesFor(r, "project").Allows(tool), tool, r)
		}
		assert.False(t, CapabilitiesForMeeting().Allows(tool), tool)
	}
}
