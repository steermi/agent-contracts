package flow

import (
	"unicode/utf8"

	"github.com/steermi/agent-contracts/activity"
)

// validateNotify checks a notify node: its channel (activity.ChannelRef)
// and the text's length.
// Docs page flows have no scope a channel could be resolved from.
func validateNotify(n Node, doc bool, add func(code IssueCode, node, field, format string, args ...any)) {
	if doc {
		add("", n.Key, "type", "docs page flows have no channel posts")
	}
	if n.Notify == nil {
		add("", n.Key, "notify", "%s", activity.ErrChannelRefTarget)
		return
	}
	t := *n.Notify
	switch err := t.ChannelRef.Validate(); {
	case err != nil:
		add("", n.Key, "notify", "%s", err)
	case !utf8.ValidString(t.Text) || utf8.RuneCountInString(t.Text) > MaxNotifyTextLength:
		add("", n.Key, "notify", "at most %d characters", MaxNotifyTextLength)
	case !t.Include.Valid():
		add("", n.Key, "notify", "include is empty or answer")
	}
}
