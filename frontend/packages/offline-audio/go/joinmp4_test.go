package offlineaudio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/gravity-zero/mkvgo/mp4"
)

func TestJoinSlicesMP4WritesAPlayableMP4(t *testing.T) {
	dir := t.TempDir()
	const slices, blocksPer, totalMs = 3, 10, 1200
	for i := range slices {
		writeSyntheticSlice(t, filepath.Join(dir, SliceName(i)), blocksPer)
	}

	out := filepath.Join(dir, "film.mp4")
	if err := JoinSlicesMP4(dir, slices, out, totalMs); err != nil {
		t.Fatalf("JoinSlicesMP4: %v", err)
	}
	if JoinPermille() != 1000 {
		t.Errorf("progress ends at %d, want 1000", JoinPermille())
	}

	meta, _, err := mp4.OpenMeta(context.Background(), out)
	if err != nil {
		t.Fatalf("the output is not an MP4: %v", err)
	}
	if len(meta.Tracks) != 1 {
		t.Fatalf("the MP4 holds %d tracks, want the film's one", len(meta.Tracks))
	}
	// The slices flag no default track; a disabled video track would be a
	// black picture.
	if flags := trackFlags(t, out); len(flags) != 1 || flags[0]&tkhdEnabled == 0 {
		t.Errorf("the film's video track is disabled (track header flags %v)", flags)
	}

	// Nothing of the intermediate work is left beside the film, and the
	// slices survive, as they do after JoinSlices.
	for _, leftover := range []string{out + ".joined.mkv", out + ".remuxing"} {
		if _, err := os.Stat(leftover); err == nil {
			t.Errorf("%s was left behind", filepath.Base(leftover))
		}
	}
	if _, err := os.Stat(filepath.Join(dir, SliceName(0))); err != nil {
		t.Errorf("the slices were removed by the join: %v", err)
	}
}

func TestJoinSlicesMP4LeavesNothingAfterAFailure(t *testing.T) {
	dir := t.TempDir()
	writeSyntheticSlice(t, filepath.Join(dir, SliceName(0)), 10)

	out := filepath.Join(dir, "film.mp4")
	if err := JoinSlicesMP4(dir, 2, out, 800); err == nil {
		t.Fatal("a missing slice was accepted")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("%d entries left, want only the slice that was there", len(entries))
	}
}
