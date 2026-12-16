package activity

import (
	"errors"
	"regexp"
)

var (
	slotRe      = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	channelIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Errors of ChannelRef.Validate.
var (
	ErrChannelRefTarget = errors.New("choose a channel or a slot")
	ErrChannelSlot      = errors.New("a slot is lowercase letters, digits, - and _, at most 32 characters")
	ErrChannelID        = errors.New("unknown channel")
)

// ChannelRef names a host chat channel (Slack, Teams): exactly one of a
// slot, which the host resolves nearest-wins from the caller's scope (e.g.
// "default"), or one channel id (a lowercase UUID). Flow notify nodes
// (NotifyTarget) and the host's routines share it (0.9.0).
type ChannelRef struct {
	Slot      string `json:"slot,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
}

// ValidSlot reports whether s is a slot name: a lowercase letter, then up
// to 31 lowercase letters, digits, - and _.
func ValidSlot(s string) bool { return slotRe.MatchString(s) }

// Validate checks that exactly one of Slot and ChannelID is set and well
// formed.
func (c ChannelRef) Validate() error {
	switch {
	case (c.Slot == "") == (c.ChannelID == ""):
		return ErrChannelRefTarget
	case c.Slot != "" && !ValidSlot(c.Slot):
		return ErrChannelSlot
	case c.ChannelID != "" && !channelIDRe.MatchString(c.ChannelID):
		return ErrChannelID
	}
	return nil
}
