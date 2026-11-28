package transcoding

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/transcoding"
)

// deliveryStreams is a copyable H.264 source (keyframes, profile, level) with
// the audio tracks given, so the decision's copy verdicts hold on the video.
func deliveryStreams(audio ...string) []*library.MediaStream {
	streams := ladderStreams(1080)
	streams[0].Keyframes = []int64{0, 6000, 12000}
	streams[0].Profile = "High"
	streams[0].Level = new(40)
	for i, codec := range audio {
		streams = append(streams, &library.MediaStream{StreamType: library.StreamTypeAudio, Codec: codec, Channels: new(6), IsDefault: i == 0})
	}
	return streams
}

func deliveryResolver(packager, trim, audioPipeline bool) *PlanResolver {
	return &PlanResolver{
		OnDemandPackager: packager, OnDemandTrackTrim: trim,
		AudioRenditionEnabled: audioPipeline, AudioRenditionPipeline: audioPipeline,
	}
}

// decodesAll declares every codec the table's files carry.
var decodesAll = transcoding.ClientProfile{AudioCodecs: []string{"aac", "ac3", "eac3", "dts", "truehd"}}

// opusInFMP4 is a browser that probed Opus in fMP4 and declared it.
var opusInFMP4 = transcoding.ClientProfile{AudioCodecs: []string{"aac", "opus"}, FMP4AudioPassthrough: []string{"opus"}}

var (
	copyBoth  = transcoding.PlaybackDecision{VideoDecision: "copy", AudioDecision: "copy"}
	copyVideo = transcoding.PlaybackDecision{VideoDecision: "copy", AudioDecision: "transcode", AudioCodec: "aac"}
)

// The strategy is a projection of (request, decision, host wiring): the
// packager carries a copy it can package verbatim, the audio follows the
// tracks it can carry, ffmpeg takes the rest - exactly the gates the HTTP
// adapter's fall-through chain applied, now decided once with the plan.
func TestResolveDelivery_Table(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		pr       *PlanResolver
		req      PlaybackRequest
		decision transcoding.PlaybackDecision
		want     DeliveryStrategy
	}{
		{"no packager wired: ffmpeg carries everything", deliveryResolver(false, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac")}, copyBoth, DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineFFmpeg}},
		{"video not copy-eligible: ffmpeg transcode", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac")}, transcoding.PlaybackDecision{VideoDecision: "transcode", VideoCodec: "h264", AudioDecision: "copy"},
			DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineFFmpeg}},
		{"copy + every track carriable: the whole presentation on the packager", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "ac3"), Client: decodesAll}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}},
		{"a carriable track the client cannot decode: each track on its own engine", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "ac3"), Client: transcoding.DefaultWebProfile}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioPerTrack: true}},
		{"a carriable track the client cannot decode, no rendition pipeline: trimmed to the selected one", deliveryResolver(true, false, false),
			PlaybackRequest{Streams: deliveryStreams("aac", "ac3"), Client: transcoding.DefaultWebProfile}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioTrimmed: true}},
		{"an undecodable DTS beside the selected AC-3: each track on its own engine", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("dts", "ac3"), AudioTrack: 1, Client: transcoding.ClientProfile{AudioCodecs: []string{"aac", "ac3", "eac3"}}}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioPerTrack: true}},
		{"copy, no audio track: video-only on the packager", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams()}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}},
		{"the operator trims to the selected track", deliveryResolver(true, true, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "ac3")}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioTrimmed: true, AudioPerTrack: true}},
		{"AAC selected beside a TrueHD: both in one master, the AAC on the packager", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "truehd"), AudioTrack: 0}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioPerTrack: true}},
		{"the TrueHD selected beside the AAC: the same master, the selected track on ffmpeg", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "truehd"), AudioTrack: 1}, copyVideo, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg, AudioPerTrack: true}},
		{"AAC beside a TrueHD, no rendition pipeline: trimmed copy", deliveryResolver(true, false, false),
			PlaybackRequest{Streams: deliveryStreams("ac3", "truehd"), AudioTrack: 0}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioTrimmed: true}},
		{"AAC beside a TrueHD in a block-ordered file: the packager alone reads it, trimmed copy", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac", "truehd"), AudioTrack: 0, SourceNeedsRemux: true}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioTrimmed: true}},
		{"Opus the client takes in fMP4: the whole presentation on the packager", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("opus"), Client: opusInFMP4}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}},
		{"Opus selected beside a DTS, declared in fMP4: the Opus on the packager", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("opus", "dts"), Client: opusInFMP4}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioPerTrack: true}},
		{"Opus copied for a client that did not declare it in fMP4: ffmpeg's rendition", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("opus"), Client: transcoding.ClientProfile{AudioCodecs: []string{"aac", "opus"}}}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg, AudioPerTrack: true}},
		{"MP3 declared in fMP4: not on the packager, ffmpeg's rendition", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("mp3"), Client: transcoding.ClientProfile{AudioCodecs: []string{"aac", "mp3"}, FMP4AudioPassthrough: []string{"mp3"}}}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg, AudioPerTrack: true}},
		{"audio re-encoded, rendition pipeline wired: hybrid master", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("dts")}, copyVideo, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg, AudioPerTrack: true}},
		{"audio re-encoded, no rendition pipeline: the whole presentation falls to ffmpeg", deliveryResolver(true, false, false),
			PlaybackRequest{Streams: deliveryStreams("dts")}, copyVideo, DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineFFmpeg}},
		{"wasm audio on a copyable video: packager video, client audio", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("ac3"), WasmAudio: true, Prefs: DefaultTranscodingPreferences()}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineClient}},
		{"wasm audio on a transcoded video: ffmpeg video, client audio", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("eac3"), WasmAudio: true, Prefs: DefaultTranscodingPreferences()}, transcoding.PlaybackDecision{VideoDecision: "transcode", VideoCodec: "h264", AudioDecision: "copy"},
			DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineClient}},
		{"wasm asked on an AAC track: nothing for the decoder, the ordinary paths", deliveryResolver(true, false, true),
			PlaybackRequest{Streams: deliveryStreams("aac"), WasmAudio: true, Prefs: DefaultTranscodingPreferences(), Client: decodesAll}, copyBoth, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			route := ResolvedRoute{Copy: tc.decision.VideoDecision == "copy"}
			assert.Equal(t, tc.want, tc.pr.resolveDelivery(ctx, tc.req, tc.decision, route))
		})
	}
}

// A copy keeps the source rate, so the packager carries only tracks at
// 48 kHz or below: a 96 kHz AAC beside the selected 48 kHz one was served
// verbatim as a rendition, the rate the decision refuses to copy for the
// selected track ("audio_samplerate_exceeded").
func TestResolveDelivery_ATrackAbove48kHzIsNotPackagedVerbatim(t *testing.T) {
	streams := deliveryStreams("aac", "aac")
	streams[1].SampleRate, streams[2].SampleRate = new(48000), new(96000)
	route := ResolvedRoute{Copy: true}
	got := deliveryResolver(true, false, true).resolveDelivery(context.Background(), PlaybackRequest{Streams: streams, AudioTrack: 0}, copyBoth, route)
	assert.Equal(t, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo, AudioPerTrack: true}, got)
}

// Loudnorm re-encodes every track: the audio leaves the packager (hybrid
// master), trimmed or not.
func TestResolveDelivery_LoudnormLeavesThePackagerAudio(t *testing.T) {
	pr := deliveryResolver(true, false, true)
	pr.AudioNormalize = func(context.Context) bool { return true }
	got := pr.resolveDelivery(context.Background(), PlaybackRequest{Streams: deliveryStreams("aac")}, copyBoth, ResolvedRoute{Copy: true})
	assert.Equal(t, DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg, AudioPerTrack: true}, got)
}

// The planned path checkDelivery holds the adapter to: the strategy's
// engines, the video a copy on the packager whatever the route says.
func TestDeliveryStrategy_Planned(t *testing.T) {
	cases := []struct {
		name     string
		delivery DeliveryStrategy
		route    ResolvedRoute
		want     DeliveryPath
	}{
		{"packager presentation", DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}, ResolvedRoute{Copy: true},
			DeliveryPath{VideoCopy: true, VideoEngine: EngineMkvgo, AudioEngine: EngineMkvgo}},
		{"hybrid", DeliveryStrategy{Video: EngineMkvgo, Audio: EngineFFmpeg}, ResolvedRoute{Copy: true},
			DeliveryPath{VideoCopy: true, VideoEngine: EngineMkvgo, AudioEngine: EngineFFmpeg}},
		{"ffmpeg copy rung", DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineFFmpeg}, ResolvedRoute{Copy: true},
			DeliveryPath{VideoCopy: true, VideoEngine: EngineFFmpeg, AudioEngine: EngineFFmpeg}},
		{"transcode", DeliveryStrategy{Video: EngineFFmpeg, Audio: EngineFFmpeg}, ResolvedRoute{Backend: BackendSelection{Name: "qsv"}},
			DeliveryPath{VideoEngine: EngineFFmpeg, AudioEngine: EngineFFmpeg}},
		{"wasm audio", DeliveryStrategy{Video: EngineMkvgo, Audio: EngineClient}, ResolvedRoute{Copy: true},
			DeliveryPath{VideoCopy: true, VideoEngine: EngineMkvgo, AudioEngine: EngineClient}},
		// The packager carries the video while the route, priced for the ffmpeg
		// path behind it (no copy producer, or no cache room), says transcode:
		// what is served is a copy, and the planned path must say so or the
		// adapter is accused of re-deciding (measured 2026-09-26).
		{"packager video on a transcode route", DeliveryStrategy{Video: EngineMkvgo, Audio: EngineMkvgo}, ResolvedRoute{Backend: BackendSelection{Name: "vaapi"}},
			DeliveryPath{VideoCopy: true, VideoEngine: EngineMkvgo, AudioEngine: EngineMkvgo}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.delivery.Planned(tc.route))
		})
	}
}
