package transcoding

import (
	"context"
	"time"
)

// DecoderCheck is what a device's own audio decoder passed its launch check
// for: the codecs, for this user on this device, at that time.
type DecoderCheck struct {
	UserID string
	Device string
	Codecs []string
	At     time.Time
}

// DecoderCheckRepo keeps the decoder checks across restarts.
type DecoderCheckRepo interface {
	SaveDecoderCheck(ctx context.Context, c DecoderCheck) error
	DeleteDecoderCheck(ctx context.Context, userID, device string) error
	// LoadDecoderChecks returns the checks made since `since` and drops the
	// older ones.
	LoadDecoderChecks(ctx context.Context, since time.Time) ([]DecoderCheck, error)
}
