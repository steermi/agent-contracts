package flow

import "github.com/steermi/agent-contracts/activity"

// passThrough reports whether nodes of t act on arrival and continue on
// their done edge without running a step or waiting for a person: status
// nodes (set a status) and notify nodes (post to a chat channel). Hops pin
// what they do (pinArrival).
func (t NodeType) passThrough() bool { return t == NodeStatus || t == NodeNotify }

// pinArrival pins what a status or notify node does on arrival on the hop
// that passes it: its status, or its chat post (named by the node's key).
func pinArrival(n Node, hop *activity.FlowHop) {
	switch {
	case n.Type == NodeStatus && n.Status != nil:
		hop.Statuses = append(hop.Statuses, *n.Status)
	case n.Type == NodeNotify && n.Notify != nil:
		hop.Notifies = append(hop.Notifies, activity.FlowNotify{Node: n.Key, NotifyTarget: *n.Notify})
	}
}
