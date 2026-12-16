package activity_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/steermi/agent-contracts/activity"
)

func TestChannelRefValidate(t *testing.T) {
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	tests := []struct {
		name string
		ref  activity.ChannelRef
		want error
	}{
		{"slot", activity.ChannelRef{Slot: "default"}, nil},
		{"channel", activity.ChannelRef{ChannelID: id}, nil},
		{"neither", activity.ChannelRef{}, activity.ErrChannelRefTarget},
		{"both", activity.ChannelRef{Slot: "default", ChannelID: id}, activity.ErrChannelRefTarget},
		{"upper-case slot", activity.ChannelRef{Slot: "Alerts"}, activity.ErrChannelSlot},
		{"long slot", activity.ChannelRef{Slot: "a234567890123456789012345678901234"}, activity.ErrChannelSlot},
		{"not a uuid", activity.ChannelRef{ChannelID: "C0ENG"}, activity.ErrChannelID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.ErrorIs(t, tt.ref.Validate(), tt.want)
			if tt.want == nil {
				assert.NoError(t, tt.ref.Validate())
			}
		})
	}
}
