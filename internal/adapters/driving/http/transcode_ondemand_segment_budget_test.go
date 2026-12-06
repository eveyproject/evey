package httpapi

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	pkgcache "github.com/eveyproject/evey/internal/pkg/cache"
)

// keyframesEvery is a video stream with a keyframe every gapMs over durMs.
func keyframesEvery(gapMs, durMs int64) []*domainlibrary.MediaStream {
	var kf []int64
	for ts := int64(0); ts < durMs; ts += gapMs {
		kf = append(kf, ts)
	}
	return []*domainlibrary.MediaStream{
		{StreamType: domainlibrary.StreamTypeAudio, Codec: "aac"},
		{StreamType: domainlibrary.StreamTypeVideo, Codec: "hevc", Keyframes: kf},
	}
}

func durMs(ms int64) shared.Duration {
	d, _ := shared.NewDurationMs(ms)
	return d
}

func fileAt(bps int64) *domainlibrary.MediaItem {
	return &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m/a.mkv", Bitrate: bps, Duration: durMs(7_200_000)}}
}

// The target segment duration is what the byte budget lasts at the file's
// bitrate, less half a keyframe interval, between 2 s and 6 s.
func TestCopySegmentMs(t *testing.T) {
	const h = int64(2 * 60 * 60 * 1000)
	cases := []struct {
		name    string
		item    *domainlibrary.MediaItem
		streams []*domainlibrary.MediaStream
		want    int64
	}{
		{"a light file keeps the 6 s target", fileAt(8_000_000), keyframesEvery(2000, h), 6000},
		{"the last bitrate that keeps the 6 s target, 1 s keyframes", fileAt(19_692_307), keyframesEvery(1000, h), 6000},
		{"just above it the target shortens", fileAt(19_800_000), keyframesEvery(1000, h), 5964},
		{"a 26 Mb/s UHD remux with a keyframe every 2.6 s", fileAt(26_272_080), keyframesEvery(2600, h), 3572},
		{"a 63 Mb/s UHD remux with a keyframe every second", fileAt(63_227_623), keyframesEvery(1000, h), 2000},
		{"a heavier file stays at 2 s", fileAt(120_000_000), keyframesEvery(1000, h), 2000},
		{"no keyframe index: the bare budget", fileAt(26_272_080), nil, 4872},
		{"no file", &domainlibrary.MediaItem{}, nil, 6000},
		{"no item", nil, nil, 6000},
		{"no bitrate and nothing to derive it from", &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m/a.mkv"}}, keyframesEvery(1000, h), 6000},
		{
			"a bitrate derived from size and duration",
			&domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Path: "/m/a.mkv", Size: 57_600_000_000, Duration: durMs(7_200_000)}},
			keyframesEvery(1000, h), 2000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, copySegmentMs(tc.item, tc.streams))
		})
	}
}

// The same stored facts give the same target whoever asks: the master and its
// sub-requests must build one plan.
func TestCopySegmentMs_SameForEveryRequest(t *testing.T) {
	item, streams := fileAt(26_272_080), keyframesEvery(2600, 60_000)
	first := copySegmentMs(item, streams)
	for range 5 {
		assert.Equal(t, first, copySegmentMs(item, streams))
	}
}

func TestMedianKeyframeGapMs(t *testing.T) {
	video := func(kf ...int64) []*domainlibrary.MediaStream {
		return []*domainlibrary.MediaStream{{StreamType: domainlibrary.StreamTypeVideo, Keyframes: kf}}
	}
	assert.Equal(t, int64(0), medianKeyframeGapMs(nil))
	assert.Equal(t, int64(0), medianKeyframeGapMs(video(0, 1000)), "too few keyframes to tell")
	assert.Equal(t, int64(1000), medianKeyframeGapMs(video(0, 1000, 2000, 3000)))
	assert.Equal(t, int64(2000), medianKeyframeGapMs(video(0, 2000, 4000, 4100, 6100, 8100)), "a scene cut does not move the median")
	assert.Equal(t, int64(0), medianKeyframeGapMs([]*domainlibrary.MediaStream{{StreamType: domainlibrary.StreamTypeAudio, Keyframes: []int64{0, 10, 20, 30}}}))
}

// The key pool is sized on the plan's own segment duration.
func TestRotationKeyCount_FollowsTheSegmentDuration(t *testing.T) {
	h := &hlsVODServe{hlsKeyRotateSegments: 10}
	item := &domainlibrary.MediaItem{File: &domainlibrary.MediaFile{Duration: durMs(600_000)}}
	assert.Equal(t, 11, h.rotationKeyCount(item, 6000))
	assert.Equal(t, 31, h.rotationKeyCount(item, 2000))
}

// The target is worked out once with the media lookup: a request that
// resolved the item and streams the lookup holds reads it from there, any
// other item or streams are worked out on their own.
func TestSegmentMs_IsReadFromTheMediaLookupThatHoldsTheSameStreams(t *testing.T) {
	item := fileAt(60_000_000)
	streams := keyframesEvery(2000, 7_200_000)
	want := copySegmentMs(item, streams)

	lookup, stop := pkgcache.New[cachedMediaLookup](time.Minute)
	defer stop()
	h := &hlsVODServe{mediaLookup: lookup}
	assert.Equal(t, want, h.segmentMs("m1", item, streams), "nothing cached yet")

	// A value no computation gives, to see where the answer comes from.
	const marked = int64(1234)
	h.mediaLookup.Set("m1", cachedMediaLookup{item: item, streams: streams, segmentMs: marked}, mediaLookupTTL)
	assert.Equal(t, marked, h.segmentMs("m1", item, streams))

	other := keyframesEvery(2000, 7_200_000)
	assert.Equal(t, want, h.segmentMs("m1", item, other), "streams the lookup does not hold")
	assert.Equal(t, want, h.segmentMs("m1", fileAt(60_000_000), streams), "an item the lookup does not hold")
	assert.Equal(t, want, h.segmentMs("m2", item, streams), "another title")
	assert.Equal(t, want, (&hlsVODServe{}).segmentMs("m1", item, streams), "no lookup at all")
}

// A long title asks for its segment target without allocating once the lookup
// holds it.
func TestSegmentMs_ACachedTargetAllocatesNothing(t *testing.T) {
	item := fileAt(60_000_000)
	streams := keyframesEvery(1000, 7_200_000)
	lookup, stop := pkgcache.New[cachedMediaLookup](time.Minute)
	defer stop()
	h := &hlsVODServe{mediaLookup: lookup}
	h.mediaLookup.Set("m1", cachedMediaLookup{item: item, streams: streams, segmentMs: copySegmentMs(item, streams)}, mediaLookupTTL)
	allocs := testing.AllocsPerRun(100, func() { _ = h.segmentMs("m1", item, streams) })
	assert.Zero(t, allocs)
}
