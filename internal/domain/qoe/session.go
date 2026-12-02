// Package qoe holds the per-session view of playback quality: what one play
// session was decided, what its player reported (startup, stalls) and what
// its segment requests carried (CMCD), read back for an operator or a tool
// asking "why did this playback buffer?".
package qoe

import (
	"context"
	"time"
)

// Decision is the playback decision the server took for a session, recorded
// when it served the master playlist: copy or transcode per track, why, which
// engine carries each track, and the adaptive ceiling it applied.
type Decision struct {
	At    time.Time `json:"at"`
	Video string    `json:"video"`
	Audio string    `json:"audio"`
	// Reasons are the decision engine's reason codes (video_codec_unsupported,
	// bitrate_exceeded, ...). Empty on a session served as is.
	Reasons []string `json:"reasons"`
	// Cause names, on a transcoded video, the one fact that kept it from a
	// copy (the reason code, or "copy_blocked:<what>" when the source itself
	// cannot ride a copy rung).
	Cause       string `json:"cause,omitempty"`
	VideoEngine string `json:"video_engine,omitempty"`
	AudioEngine string `json:"audio_engine,omitempty"`
	// SourceHeight is the source picture height, TopRungHeight the tallest
	// rung the master offered.
	SourceHeight  int `json:"source_height,omitempty"`
	TopRungHeight int `json:"top_rung_height,omitempty"`
	// Ceiling is the temporary quality ceiling the server's QoE feedback had
	// set on this source class when the master was served; nil when none.
	Ceiling *Ceiling `json:"qoe_ceiling,omitempty"`
}

// Ceiling is a server-side adjustment: a lowered maximum height on a source
// class after sustained starvation, until it expires.
type Ceiling struct {
	SourceClass  string    `json:"source_class"`
	MaxHeight    int       `json:"max_height"`
	StarvedRatio float64   `json:"starved_ratio"`
	Samples      int       `json:"samples"`
	AppliedAt    time.Time `json:"applied_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	// Capped: the ceiling actually cut the ladder of this session (the source
	// is taller than the ceiling and the offered top rung stays under it).
	Capped bool `json:"capped"`
}

// MarkKind names what a player reported about its own timeline.
type MarkKind string

const (
	// MarkStartup: the time from the player asking for the stream to the
	// first frame playing.
	MarkStartup MarkKind = "startup"
	// MarkStall: playback stopped for lack of data, outside a seek, then
	// resumed after DurationMs.
	MarkStall MarkKind = "stall"
	// MarkFatal: the player gave up. Code says why; DurationMs is how long it
	// had been waiting for data when it did (the stall it was in, closed with
	// it, or a start that never reached a first frame), 0 while it played.
	MarkFatal MarkKind = "fatal"
)

// Valid reports a known kind.
func (k MarkKind) Valid() bool { return k == MarkStartup || k == MarkStall || k == MarkFatal }

// MaxMarkDuration bounds what a player may report: past an hour it is not a
// stall but a player left open.
const MaxMarkDuration = time.Hour

// MinStallDuration is the shortest wait counted as a stall; below it the
// player is crossing a segment boundary.
const MinStallDuration = 100 * time.Millisecond

// MaxFatalCodeLen bounds a fatal mark's code: a short token, never a message.
const MaxFatalCodeLen = 48

// ValidFatalCode: 1 to MaxFatalCodeLen characters of [A-Za-z0-9_.:-], e.g.
// "hls:fragLoadError", "media:3", "ERROR_CODE_IO_BAD_HTTP_STATUS". A free
// text message (which may carry a URL, a path or a name) never fits.
func ValidFatalCode(code string) bool {
	if code == "" || len(code) > MaxFatalCodeLen {
		return false
	}
	for _, c := range code {
		allowed := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == ':' || c == '-'
		if !allowed {
			return false
		}
	}
	return true
}

// Mark is one player-reported event of a session.
type Mark struct {
	Kind       MarkKind  `json:"kind"`
	At         time.Time `json:"at"`
	DurationMs int64     `json:"duration_ms"`
	PositionMs int64     `json:"position_ms"`
	// Code is a fatal mark's reason; empty on the others.
	Code string `json:"code,omitempty"`
}

// Sample is one CMCD record of the session: a segment (or playlist) request
// and the player state it carried.
type Sample struct {
	At           time.Time
	ObjectType   string
	Variant      *int
	Segment      *int
	BufferMs     *int
	EncodedKbps  *int
	MeasuredKbps *int
	TopKbps      *int
	Starved      bool
	Startup      bool
}

// Session is who played what, where, and what the server decided and served.
type Session struct {
	ID            string
	UserID        string
	Username      string
	ProfileID     string
	ProfileName   string
	DeviceName    string
	DeviceType    string
	DeviceClass   string
	MediaItemID   string
	MediaTitle    string
	MediaType     string
	SeriesTitle   string
	SeasonNumber  int
	EpisodeNumber int
	StartedAt     time.Time
	EndedAt       *time.Time
	PositionMs    int64
	DurationMs    int64
	PlayMethod    string
	Served        Served
	// Decisions are the server's decisions for the session, oldest first: one
	// per master that changed it (a player's rescue reload adds one).
	Decisions []Decision
}

// ServedLeg is what the server sent for one leg of the session, as the
// playback context observed it on the response that carried the bytes. The
// adapter that reads the row converts it; this context does not import
// playback (ADR-0001).
type ServedLeg struct {
	Engine      string
	Copy        bool
	Track       int
	Codec       string
	SourceCodec string
	Width       int
	Height      int
	Channels    int
	Backend     string
	At          time.Time
}

// Served is the latest observation of each leg. A nil leg was never served.
type Served struct {
	Video *ServedLeg
	Audio *ServedLeg
}

// Decision is the session's latest decision; nil when none was recorded.
func (s Session) Decision() *Decision {
	if len(s.Decisions) == 0 {
		return nil
	}
	return &s.Decisions[len(s.Decisions)-1]
}

// Stats is the session's quality, aggregated from its CMCD records and its
// player marks.
type Stats struct {
	Samples        int
	StarvedSamples int
	FirstSampleAt  *time.Time
	LastSampleAt   *time.Time
	// Buffer and bitrate figures come from the video segment requests.
	BufferMinMs     *int
	BufferAvgMs     *int
	BufferMaxMs     *int
	EncodedAvgKbps  *int
	EncodedMinKbps  *int
	EncodedMaxKbps  *int
	MeasuredAvgKbps *int
	MeasuredMinKbps *int
	TopKbps         *int
	QualityChanges  int
	// StartupMs is the first startup mark; nil when the player sent none.
	StartupMs      *int64
	Stalls         int
	StallTotalMs   int64
	StallLongestMs int64
	// Fatals counts the times the player gave up; FatalCode is the last
	// one's code.
	Fatals    int
	FatalCode string
}

// Summary is one row of the recent-sessions list.
type Summary struct {
	Session Session
	Stats   Stats
}

// QualityChange is the player moving from one rung to another, as its video
// segment requests show it.
type QualityChange struct {
	At          time.Time
	FromVariant int
	ToVariant   int
	EncodedKbps *int
}

// Detail is one session with its timeline.
type Detail struct {
	Summary
	Marks          []Mark
	QualityChanges []QualityChange
	Samples        []Sample
	// SamplesTruncated: the session has more CMCD records than were returned
	// (the most recent ones are kept).
	SamplesTruncated bool
}

// ListFilter narrows the recent-sessions list.
type ListFilter struct {
	Since time.Time
	Limit int
	// UserID keeps one account's sessions; empty keeps all.
	UserID string
}

// SessionReader reads sessions back with their quality.
type SessionReader interface {
	ListSessions(ctx context.Context, f ListFilter) ([]Summary, error)
	// GetSession returns nil, nil for an unknown id.
	GetSession(ctx context.Context, sessionID string, maxSamples int) (*Detail, error)
}

// SessionRecorder writes what the server decided and what a player reported
// onto the session.
type SessionRecorder interface {
	// RecordDecision appends the decision to the live session of (profile,
	// media) when it differs from the last one; false when there is no
	// live session.
	RecordDecision(ctx context.Context, profileID, mediaItemID string, d Decision) (bool, error)
	// RecordMark appends a mark to sessionID when that session belongs to
	// profileID and plays mediaItemID; false otherwise.
	RecordMark(ctx context.Context, profileID, mediaItemID, sessionID string, m Mark) (bool, error)
}
