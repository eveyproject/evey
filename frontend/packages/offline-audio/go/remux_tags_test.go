package offlineaudio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/gravity-zero/mkvgo/matroska"
	"github.com/gravity-zero/mkvgo/mkv"
	"github.com/gravity-zero/mkvgo/mkv/writer"
)

const (
	taggedAudioUID = 7001
	taggedSubUID   = 7002
)

// taggedFixtureMKV is the 5.1 tone and a subtitle track, with a chapter, a
// font, and tags on the film and on both tracks.
func taggedFixtureMKV(t *testing.T) string {
	t.Helper()
	frames := ac3Frames(t, filepath.Join("testdata", "tone_48k_5p1_448k.ac3"))
	audio := audioTrack(1, "ac3", "fre", true, 6, 48000)
	audio.UID = taggedAudioUID
	sub := mkv.Track{ID: 2, UID: taggedSubUID, Type: mkv.SubtitleTrack, Codec: "srt", Language: "fre"}
	tracks := []mkv.Track{audio, sub}
	durationMs := int64(len(frames)) * 32

	path := filepath.Join(t.TempDir(), "tagged.mkv")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := &mkv.Container{
		Info:        mkv.SegmentInfo{TimecodeScale: 1_000_000, Title: "The Film", MuxingApp: "fixture", WritingApp: "fixture"},
		Tracks:      tracks,
		Chapters:    []mkv.Chapter{{ID: 1, Title: "Opening", StartMs: 0, EndMs: durationMs}},
		Attachments: []mkv.Attachment{{ID: 9, Name: "font.ttf", MIMEType: "font/ttf", Data: []byte("glyphs"), Size: 6}},
	}
	mw := writer.NewMKVWriter(f)
	if err := mw.WriteStart(); err != nil {
		t.Fatal(err)
	}
	if err := mw.WriteMetadata(c, tracks, durationMs); err != nil {
		t.Fatal(err)
	}
	for start := int64(0); start < durationMs; start += 1000 {
		var batch []mkv.Block
		if start == 0 {
			batch = append(batch, mkv.Block{TrackNumber: 2, Timecode: 0, Keyframe: true, Data: []byte("bonjour"), Duration: 100})
		}
		for i, frame := range frames {
			if ts := int64(i) * 32; ts >= start && ts < start+1000 {
				batch = append(batch, mkv.Block{TrackNumber: 1, Timecode: ts, Keyframe: true, Data: frame})
			}
		}
		if err := mw.WriteClusterWithCues(start, 1_000_000, batch); err != nil {
			t.Fatal(err)
		}
	}
	tags := []mkv.Tag{
		{TargetTypeValue: 50, TargetType: "MOVIE", SimpleTags: []mkv.SimpleTag{{Name: "DIRECTOR", Value: "Someone"}}},
		{TargetID: taggedAudioUID, SimpleTags: []mkv.SimpleTag{
			{Name: "COMMENT", Value: "French dub"},
			{Name: "ENCODER", Value: "an AC-3 encoder"},
			{Name: "BPS", Value: "448000"},
			{Name: "_STATISTICS_TAGS", Value: "BPS"},
		}},
		{TargetID: taggedSubUID, SimpleTags: []mkv.SimpleTag{
			{Name: "SOURCE", Value: "disc"},
			{Name: "ENCODER", Value: "a subtitle tool"},
		}},
	}
	if err := mw.WriteTagsElement(tags); err != nil {
		t.Fatal(err)
	}
	if err := mw.Finalize(); err != nil {
		t.Fatal(err)
	}
	return path
}

func tagValues(c *mkv.Container, uid uint64, name string) []string {
	var out []string
	for _, tag := range c.Tags {
		if tag.TargetID != uid {
			continue
		}
		for _, st := range tag.SimpleTags {
			if st.Name == name {
				out = append(out, st.Value)
			}
		}
	}
	return out
}

func TestRemuxKeepsTheFilmsMetadata(t *testing.T) {
	path := taggedFixtureMKV(t)
	tmp := t.TempDir()
	s, err := Open(path, tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var samples int64
	for {
		chunk, err := s.ReadPCM()
		if err != nil {
			t.Fatal(err)
		}
		if len(chunk) == 0 {
			break
		}
		samples += int64(len(chunk)) / 4
	}
	if err := s.BeginAAC(ascAACLC48kStereo); err != nil {
		t.Fatal(err)
	}
	for range (samples + aacFrameSamples - 1) / aacFrameSamples {
		if err := s.WriteAAC(bytes.Repeat([]byte{0xA5}, 64)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.FinishAAC(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "out.mkv")
	if err := s.Remux(out); err != nil {
		t.Fatal(err)
	}

	c, err := matroska.Open(context.Background(), out)
	if err != nil {
		t.Fatal(err)
	}
	if c.Info.Title != "The Film" || len(c.Chapters) != 1 {
		t.Errorf("title %q with %d chapters, want The Film with 1", c.Info.Title, len(c.Chapters))
	}
	if len(c.Attachments) != 1 || string(c.Attachments[0].Data) != "glyphs" {
		t.Errorf("attachments = %+v, want the font with its data", c.Attachments)
	}
	if len(c.Tracks) != 2 || c.Tracks[0].Codec != "aac" {
		t.Fatalf("tracks = %+v, want the AAC track then the subtitles", c.Tracks)
	}
	audioUID, subUID := c.Tracks[0].UID, c.Tracks[1].UID
	for _, want := range []struct {
		what, name string
		uid        uint64
		value      string
	}{
		{"film", "DIRECTOR", 0, "Someone"},
		{"audio", "COMMENT", audioUID, "French dub"},
		{"subtitles", "SOURCE", subUID, "disc"},
		{"subtitles", "ENCODER", subUID, "a subtitle tool"},
	} {
		if got := tagValues(c, want.uid, want.name); len(got) != 1 || got[0] != want.value {
			t.Errorf("%s tag %s = %q, want %q once", want.what, want.name, got, want.value)
		}
	}
	// What described the AC-3 stream must not be said of the AAC one.
	if got := tagValues(c, audioUID, "ENCODER"); len(got) != 0 {
		t.Errorf("audio ENCODER = %q, want none", got)
	}
	if got := tagValues(c, audioUID, "BPS"); len(got) != 1 || got[0] == "448000" {
		t.Errorf("audio BPS = %q, want the converted track's own rate once", got)
	}
}
