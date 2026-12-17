package flow

import (
	"strings"
)

type Issue struct {
	Node    string    `json:"node,omitempty"`
	Field   string    `json:"field"`
	Message string    `json:"message"`
	Code    IssueCode `json:"code,omitempty"`
}

// IssueCode names a validation rule.
type IssueCode string

// The group rules (validateGroup, validateMemberLane,
// validateGroupMembership).
const (
	IssueGroupSize             IssueCode = "group_size"
	IssueGroupPolicy           IssueCode = "group_policy"
	IssueGroupMemberKind       IssueCode = "group_member_kind"
	IssueGroupMemberTwice      IssueCode = "group_member_twice"
	IssueGroupRequired         IssueCode = "group_required"
	IssueGroupCode             IssueCode = "group_code"
	IssueGroupLocal            IssueCode = "group_local"
	IssueGroupLaneCycle        IssueCode = "group_lane_cycle"
	IssueGroupReviewOrder      IssueCode = "group_review_order"
	IssueGroupOptionalOrder    IssueCode = "group_optional_order"
	IssueGroupAfterSelf        IssueCode = "group_after_self"
	IssueGroupAfterUnknown     IssueCode = "group_after_unknown"
	IssueGroupWhenWithoutAfter IssueCode = "group_when_without_after"
	IssueGroupWhenSeverity     IssueCode = "group_when_severity"
	IssueGroupWhenNotReview    IssueCode = "group_when_not_review"
	IssueGroupOutside          IssueCode = "group_outside"
	IssueGroupTriggers         IssueCode = "group_triggers"
	IssueGroupAndLoop          IssueCode = "group_and_loop"
)

// Step rules (0.10.0).
const (
	// IssueZoeInstructions: a Zoe action step (steermi:zoe) has no
	// instructions.
	IssueZoeInstructions IssueCode = "zoe_instructions"
)

// Issues lists every validation problem.
type Issues []Issue

func (e Issues) Error() string {
	parts := make([]string, len(e))
	for i, issue := range e {
		prefix := issue.Field
		if issue.Node != "" {
			prefix = issue.Node + "." + issue.Field
		}
		parts[i] = prefix + ": " + issue.Message
	}
	return ErrInvalid.Error() + ": " + strings.Join(parts, "; ")
}

func (e Issues) Unwrap() error { return ErrInvalid }
