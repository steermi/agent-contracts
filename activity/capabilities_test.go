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
