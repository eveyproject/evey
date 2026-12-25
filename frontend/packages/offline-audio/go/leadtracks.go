package offlineaudio

// An MP4 track plays only when its header marks it enabled. The Matroska to
// MP4 repackaging enables a track its source flags as default, and many
// muxers flag none: Apple players then show a disabled video track as a
// black picture and play a disabled audio track as silence. enableLeadTracks
// enables the first video and the first audio track of a file where no track
// of that kind is enabled. It changes one flag bit per track, in place.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// maxMoovBytes bounds the movie header read in memory; a feature film's is a
// few megabytes.
const maxMoovBytes = 512 << 20

const tkhdEnabled = 0x01

type leadBox struct {
	typ        string
	start, end int64 // payload bounds
}

// readBoxHeader reads the box header at off in a region ending at limit.
func readBoxHeader(r io.ReaderAt, off, limit int64) (leadBox, int64, error) {
	var h [16]byte
	if limit-off < 8 {
		return leadBox{}, 0, io.ErrUnexpectedEOF
	}
	if _, err := r.ReadAt(h[:8], off); err != nil {
		return leadBox{}, 0, err
	}
	size := int64(binary.BigEndian.Uint32(h[:4]))
	header := int64(8)
	switch size {
	case 0:
		size = limit - off
	case 1:
		if limit-off < 16 {
			return leadBox{}, 0, io.ErrUnexpectedEOF
		}
		if _, err := r.ReadAt(h[8:16], off+8); err != nil {
			return leadBox{}, 0, err
		}
		size = int64(binary.BigEndian.Uint64(h[8:16])) //nolint:gosec // checked against the region below
		header = 16
	}
	if size < header || off+size > limit {
		return leadBox{}, 0, fmt.Errorf("mp4: box %q at %d overruns its parent", h[4:8], off)
	}
	return leadBox{typ: string(h[4:8]), start: off + header, end: off + size}, off + size, nil
}

// findBox returns the first child box of type typ in [start, end).
func findBox(r io.ReaderAt, start, end int64, typ string) (leadBox, bool, error) {
	for off := start; off < end; {
		b, next, err := readBoxHeader(r, off, end)
		if err != nil {
			return leadBox{}, false, err
		}
		if b.typ == typ {
			return b, true, nil
		}
		off = next
	}
	return leadBox{}, false, nil
}

type leadTrack struct {
	handler string
	flagOff int64 // offset of the low byte of the tkhd flags
	enabled bool
}

func enableLeadTracks(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // a file this process has just written
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	moov, ok, err := findBox(f, 0, fi.Size(), "moov")
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("mp4: no movie header")
	}
	if moov.end-moov.start > maxMoovBytes {
		return errors.New("mp4: movie header too large")
	}

	var tracks []leadTrack
	for off := moov.start; off < moov.end; {
		b, next, err := readBoxHeader(f, off, moov.end)
		if err != nil {
			return err
		}
		off = next
		if b.typ != "trak" {
			continue
		}
		t, ok, err := readTrackFlags(f, b)
		if err != nil {
			return err
		}
		if ok {
			tracks = append(tracks, t)
		}
	}

	for _, kind := range []string{"vide", "soun"} {
		first, enabled := -1, false
		for i, t := range tracks {
			if t.handler != kind {
				continue
			}
			if first < 0 {
				first = i
			}
			enabled = enabled || t.enabled
		}
		if first < 0 || enabled {
			continue
		}
		var b [1]byte
		if _, err := f.ReadAt(b[:], tracks[first].flagOff); err != nil {
			return err
		}
		b[0] |= tkhdEnabled
		if _, err := f.WriteAt(b[:], tracks[first].flagOff); err != nil {
			return err
		}
	}
	return nil
}

// readTrackFlags reads a track's enabled flag and its handler type; ok is
// false for a track that carries neither where expected.
func readTrackFlags(r io.ReaderAt, trak leadBox) (leadTrack, bool, error) {
	tkhd, ok, err := findBox(r, trak.start, trak.end, "tkhd")
	if err != nil || !ok || tkhd.end-tkhd.start < 4 {
		return leadTrack{}, false, err
	}
	mdia, ok, err := findBox(r, trak.start, trak.end, "mdia")
	if err != nil || !ok {
		return leadTrack{}, false, err
	}
	hdlr, ok, err := findBox(r, mdia.start, mdia.end, "hdlr")
	// version and flags, pre_defined, then the handler type
	if err != nil || !ok || hdlr.end-hdlr.start < 12 {
		return leadTrack{}, false, err
	}
	var handler [4]byte
	if _, err := r.ReadAt(handler[:], hdlr.start+8); err != nil {
		return leadTrack{}, false, err
	}
	var flag [1]byte
	flagOff := tkhd.start + 3
	if _, err := r.ReadAt(flag[:], flagOff); err != nil {
		return leadTrack{}, false, err
	}
	return leadTrack{handler: string(handler[:]), flagOff: flagOff, enabled: flag[0]&tkhdEnabled != 0}, true, nil
}
