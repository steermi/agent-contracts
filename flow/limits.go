package flow

// Limits keep flows readable as a diagram.
const (
	// MaxNodes, MaxLoopBody and MaxLoopIterations are the default limits
	// (DefaultLimits); validation uses Options.Limits.Effective().
	MaxNodes           = 40
	MaxGroupMembers    = 10
	MaxTriggersPerNode = 8
	MaxRequiredChecks  = 10
	MaxLoopBody        = 4
	MaxLoopIterations  = 6
	DefaultIterations  = 3
	DefaultStallRounds = 2
	maxNameLength      = 80
	// MaxNoteLength bounds an approval node's note (characters).
	MaxNoteLength = 500
	// MaxNotifyTextLength bounds a notify node's text (0.9.0).
	MaxNotifyTextLength = 500
	maxCheckLength      = 100
)

// Limits are the configurable graph size limits.
type Limits struct {
	MaxNodes          int
	MaxGroupMembers   int
	MaxLoopBody       int
	MaxLoopIterations int
}

// DefaultLimits apply when Options.Limits leaves a field zero.
var DefaultLimits = Limits{MaxNodes: MaxNodes, MaxGroupMembers: MaxGroupMembers, MaxLoopBody: MaxLoopBody, MaxLoopIterations: MaxLoopIterations}

// CeilingLimits are the hard maxima no override can exceed.
var CeilingLimits = Limits{MaxNodes: 128, MaxGroupMembers: 32, MaxLoopBody: 8, MaxLoopIterations: 12}

// Effective returns each field with zero (or negative) replaced by the
// default and the result capped at the ceiling.
func (l Limits) Effective() Limits {
	pick := func(v, def, ceil int) int {
		if v <= 0 {
			v = def
		}
		return min(v, ceil)
	}
	return Limits{
		MaxNodes:          pick(l.MaxNodes, DefaultLimits.MaxNodes, CeilingLimits.MaxNodes),
		MaxGroupMembers:   pick(l.MaxGroupMembers, DefaultLimits.MaxGroupMembers, CeilingLimits.MaxGroupMembers),
		MaxLoopBody:       pick(l.MaxLoopBody, DefaultLimits.MaxLoopBody, CeilingLimits.MaxLoopBody),
		MaxLoopIterations: pick(l.MaxLoopIterations, DefaultLimits.MaxLoopIterations, CeilingLimits.MaxLoopIterations),
	}
}
