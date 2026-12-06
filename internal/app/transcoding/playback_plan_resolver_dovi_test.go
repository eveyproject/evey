package transcoding

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/transcoding"
)

// A UHD Blu-ray remux: HEVC Main 10, Dolby Vision profile 7 over an HDR10
// base layer (compatibility 6), keyframes indexed.
func doviProfile7Streams() []*library.MediaStream {
	return []*library.MediaStream{
		videoStream(func(s *library.MediaStream) {
			s.Codec, s.Profile = "hevc", "Main 10"
			s.Width, s.Height, s.Level = new(3840), new(2160), new(153)
			s.BitDepth = new(10)
			s.ColorTransfer = new("smpte2084")
			s.HDRType = new("dolby_vision")
			s.DoViProfile, s.DoViBLCompat = new(7), new(6)
			s.Keyframes = []int64{0, 6000, 12000}
		}),
		{StreamType: library.StreamTypeAudio, Codec: "aac", Channels: new(2), IsDefault: true},
	}
}

func doviRequest(container, path string, hdr bool) PlaybackRequest {
	return PlaybackRequest{
		MediaID: "m1", SourcePath: path, Streams: doviProfile7Streams(), Container: container,
		Client: transcoding.ClientProfile{VideoCodecs: []string{"h264", "hevc"}, AudioCodecs: []string{"aac"}, Containers: []string{"mp4"}, SupportsHDR: hdr},
		Prefs:  DefaultTranscodingPreferences(), AudioTrack: -1, SubtitleBurnInTrack: -1,
	}
}

// The packager serves the base layer of a profile 7 track as it is stored:
// an HDR client keeps the copy, and nothing tone-maps it.
func TestDecide_DoViProfile7_PackagerCopiesTheBaseLayer(t *testing.T) {
	pr := hwResolver(vaapiCapable())
	pr.OnDemandPackager = true
	req := doviRequest("matroska", "/f.mkv", true)

	d := pr.Decide(context.Background(), req)
	assert.Equal(t, "copy", d.VideoDecision)
	assert.Contains(t, d.TranscodeReasons, "dovi_base_layer_copy")
	assert.NotContains(t, d.TranscodeReasons, "hdr_tonemapping_needed")
	assert.NotContains(t, d.TranscodeReasons, "dovi_base_layer")
	assert.Equal(t, EngineMkvgo, pr.resolveDelivery(context.Background(), req, d, ResolvedRoute{}).Video)
}

// A client that declared Dolby Vision beside HDR gets the same copy converted
// to profile 8.1; the declaration alone, without HDR, changes nothing.
func TestDecide_DoViProfile7_DolbyVisionClientGetsProfile81(t *testing.T) {
	pr := hwResolver(vaapiCapable())
	pr.OnDemandPackager = true
	req := doviRequest("matroska", "/f.mkv", true)
	req.Client.SupportsDolbyVision = true

	d := pr.Decide(context.Background(), req)
	assert.Equal(t, "copy", d.VideoDecision)
	assert.Contains(t, d.TranscodeReasons, "dovi_profile81_copy")
	assert.NotContains(t, d.TranscodeReasons, "dovi_base_layer_copy")
	assert.NotContains(t, d.TranscodeReasons, "hdr_tonemapping_needed")
	assert.True(t, DoViProfile81Copy(d))
	assert.Equal(t, EngineMkvgo, pr.resolveDelivery(context.Background(), req, d, ResolvedRoute{}).Video)

	sdr := doviRequest("matroska", "/f.mkv", false)
	sdr.Client.SupportsDolbyVision = true
	d = pr.Decide(context.Background(), sdr)
	assert.Equal(t, "transcode", d.VideoDecision)
	assert.Contains(t, d.TranscodeReasons, "hdr_tonemapping_needed")
	assert.False(t, DoViProfile81Copy(d))
}

// The profile 8.1 copy falls back like the base layer copy does: where the
// packager does not execute it, the base layer is re-encoded.
func TestDecide_DoViProfile7_Profile81WithoutThePackagerIsAReEncode(t *testing.T) {
	pr := hwResolver(vaapiCapable())
	req := doviRequest("matroska", "/f.mkv", true)
	req.Client.SupportsDolbyVision = true

	d := pr.Decide(context.Background(), req)
	assert.Equal(t, "transcode", d.VideoDecision)
	assert.NotContains(t, d.TranscodeReasons, "dovi_profile81_copy")
	assert.Contains(t, d.TranscodeReasons, "dovi_base_layer")
}

// The base layer copy stands only where something executes it. Everywhere
// else the track is re-encoded, and a re-encode of a PQ picture is never
// handed out as it is: tone-mapped here (no Main 10 encoder), HDR kept where
// the encoder carries it.
func TestDecide_DoViProfile7_WithoutThePackagerIsAReEncodeThatHandlesItsHDR(t *testing.T) {
	cases := []struct {
		name     string
		packager bool
		req      PlaybackRequest
	}{
		{"packager switched off", false, doviRequest("matroska", "/f.mkv", true)},
		{"MP4 source, which the packager does not convert", true, doviRequest("mov,mp4,m4a,3gp,3g2,mj2", "/f.mp4", true)},
		{"no recorded container, MP4 by its extension", true, doviRequest("", "/f.mp4", true)},
		{"video pinned to a re-encode, the ffmpeg path took the plan over", true, func() PlaybackRequest {
			r := doviRequest("matroska", "/f.mkv", true)
			r.PinnedVideoDecision = "transcode"
			return r
		}()},
		{"no keyframe index yet", true, func() PlaybackRequest {
			r := doviRequest("matroska", "/f.mkv", true)
			r.Streams[0].Keyframes = nil
			return r
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pr := hwResolver(vaapiCapable())
			pr.OnDemandPackager = tc.packager
			d := pr.Decide(context.Background(), tc.req)
			assert.Equal(t, "transcode", d.VideoDecision)
			assert.NotContains(t, d.TranscodeReasons, "dovi_base_layer_copy")
			assert.Contains(t, d.TranscodeReasons, "dovi_base_layer")
			assert.Contains(t, d.TranscodeReasons, "hdr_tonemapping_needed", "a PQ picture re-encoded without a Main 10 encoder is tone-mapped")
			assert.Equal(t, EngineFFmpeg, pr.resolveDelivery(context.Background(), tc.req, d, ResolvedRoute{}).Video)

			// With a Main 10 encoder the re-encode keeps the HDR instead.
			hdr := hwResolver(hevcCapable())
			hdr.OnDemandPackager = tc.packager
			kept := hdr.Decide(context.Background(), tc.req)
			assert.Equal(t, "transcode", kept.VideoDecision)
			assert.NotContains(t, kept.TranscodeReasons, "hdr_tonemapping_needed")
			assert.True(t, hdr.planFor(context.Background(), tc.req, kept).Fingerprint.HDRPassthrough)
		})
	}
}

// An SDR client never gets the base layer as it is, packager or not.
func TestDecide_DoViProfile7_SDRClientIsToneMapped(t *testing.T) {
	pr := hwResolver(vaapiCapable())
	pr.OnDemandPackager = true
	d := pr.Decide(context.Background(), doviRequest("matroska", "/f.mkv", false))
	assert.Equal(t, "transcode", d.VideoDecision)
	assert.Contains(t, d.TranscodeReasons, "hdr_tonemapping_needed")
	assert.NotContains(t, d.TranscodeReasons, "dovi_base_layer_copy")
}

// Only an HEVC profile 7 track declaring an HDR10 compatible base layer is
// served as that base layer.
func TestDoViBaseLayerServable(t *testing.T) {
	assert.True(t, DoViBaseLayerServable("hevc", new(7), new(6)), "UHD Blu-ray")
	assert.True(t, DoViBaseLayerServable("hevc", new(7), new(1)), "HDR10 compatible")
	assert.False(t, DoViBaseLayerServable("hevc", new(7), nil), "compatibility never probed")
	assert.False(t, DoViBaseLayerServable("hevc", new(7), new(0)), "no compatible base layer")
	assert.False(t, DoViBaseLayerServable("hevc", new(5), new(0)), "profile 5 has no HDR10 picture")
	assert.False(t, DoViBaseLayerServable("hevc", new(8), new(1)), "profile 8.1 is already a plain HDR10 copy")
	assert.False(t, DoViBaseLayerServable("hevc", nil, nil))
	assert.False(t, DoViBaseLayerServable("av1", new(7), new(6)))
}
