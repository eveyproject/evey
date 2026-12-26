package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
)

// QoEDecisionRecorder writes the decision a master was served with onto the
// live session of (profile, media). Fire-and-forget by contract.
type QoEDecisionRecorder func(ctx context.Context, profileID, mediaItemID string, d domainqoe.Decision)

// ffmpegCopiesAudio reports whether the audio ffmpeg serves for this plan is
// the source's own samples. Two gates, one per shape: a separate rendition has
// its own (whatever the number of video rungs), a muxed track rides the
// fingerprint's.
func (h *hlsVODServe) ffmpegCopiesAudio(r *http.Request, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan) bool {
	if rp.Plan.Delivery.AudioPerTrack || h.audioRenditionsFor(rp.Decision, streams) {
		return h.audioRenditionCopyCodec(r, item, streams, rp.AudioTrack) != ""
	}
	return rp.FP.AudioCopy
}

// recordQoEDecision keeps, on the session, what the server decided for this
// master: copy or transcode per track and why, the engines, and the QoE
// ceiling the ladder was cut to. The per-session QoE route reads it back.
//
// ffmpegPath: the master is the ffmpeg ladder's (the plan's own strategy or
// the fallback of a packager master that could not be built): both tracks
// ride ffmpeg, and the video is a copy only on the copy rung.
func (h *hlsVODServe) recordQoEDecision(r *http.Request, mediaID string, item *domainlibrary.MediaItem, streams []*domainlibrary.MediaStream, rp *requestPlan, ffmpegPath bool) {
	if h.qoeDecision == nil || rp == nil {
		return
	}
	claims := HTTPClaimsFromContext(r.Context())
	if claims == nil || claims.ProfileID == "" {
		return
	}
	d := domainqoe.Decision{
		At:          time.Now(),
		Video:       rp.Decision.VideoDecision,
		Audio:       rp.Decision.AudioDecision,
		Reasons:     append([]string{}, rp.Decision.TranscodeReasons...),
		VideoEngine: string(rp.Plan.Delivery.Video),
		AudioEngine: string(rp.Plan.Delivery.Audio),
	}
	if ffmpegPath {
		d.VideoEngine, d.AudioEngine = string(apptranscoding.EngineFFmpeg), string(apptranscoding.EngineFFmpeg)
		if !rp.IsCopy {
			d.Video = "transcode"
			d.Cause = apptranscoding.TranscodeCause(rp.Decision, streams)
		}
	}
	// ffmpeg re-encodes an audio the decision called "copy" when it cannot
	// pass it through: say what the bytes are.
	if d.Audio == "copy" && d.AudioEngine == string(apptranscoding.EngineFFmpeg) && !h.ffmpegCopiesAudio(r, item, streams, rp) {
		d.Audio = "transcode"
	}
	codec := ""
	for _, s := range streams {
		if s != nil && s.StreamType == domainlibrary.StreamTypeVideo {
			codec = s.Codec
			if s.Height != nil {
				d.SourceHeight = *s.Height
			}
			break
		}
	}
	for _, p := range rp.Profiles {
		d.TopRungHeight = max(d.TopRungHeight, p.Height)
	}
	if h.capOverride != nil && d.SourceHeight > 0 {
		if ov, ok := h.capOverride(codec, d.SourceHeight); ok {
			d.Ceiling = &domainqoe.Ceiling{
				SourceClass:  ov.SourceClass,
				MaxHeight:    ov.MaxHeight,
				StarvedRatio: ov.StarvedRatio,
				Samples:      ov.SamplesCount,
				AppliedAt:    ov.AppliedAt,
				ExpiresAt:    ov.ExpiresAt,
				Capped:       ov.MaxHeight < d.SourceHeight && d.TopRungHeight > 0 && d.TopRungHeight <= ov.MaxHeight,
			}
		}
	}
	// Off the master's path and its cancellation, bounded: one UPDATE must
	// not delay the playlist the player waits on.
	profileID, record := claims.ProfileID, h.qoeDecision
	base := context.WithoutCancel(r.Context())
	go func() {
		ctx, cancel := context.WithTimeout(base, 3*time.Second)
		defer cancel()
		record(ctx, profileID, mediaID, d)
		slog.DebugContext(ctx, "qoe: decision recorded", slog.String("media_id", mediaID), slog.Any("reasons", d.Reasons))
	}()
}
