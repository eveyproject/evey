package plugin

// sdui_assets.go - the files behind the pictures of a native surface.
//
// A document names an image or a video by a path under the plugin's
// web_root; the clients fetch it from the plugin asset route. Before the
// document leaves, the file is measured here: a client must never be sent
// to download a picture that is missing, too heavy for a slot drawn while a
// screen opens, or in a format one of the clients cannot decode.

import (
	"bytes"
	"path/filepath"
	"strings"

	"github.com/eveyproject/evey/internal/domain/sdui"
	"github.com/eveyproject/evey/internal/pkg/safefs"
)

// SduiAssetDir checks pictures under the directory the plugins are
// installed in.
type SduiAssetDir struct {
	pluginDir string
}

// NewSduiAssetDir builds the checker over pluginDir, the parent of each
// plugin's install directory.
func NewSduiAssetDir(pluginDir string) *SduiAssetDir {
	return &SduiAssetDir{pluginDir: pluginDir}
}

// Check implements SduiAssets. The file is read beneath the plugin
// directory without following a link, as the asset route reads it.
func (d *SduiAssetDir) Check(pluginID, webRoot, kind, path string) bool {
	if pluginID == "" || strings.ContainsAny(pluginID, `/\`) || strings.Contains(pluginID, "..") ||
		strings.Contains(webRoot, "..") || filepath.IsAbs(webRoot) {
		return false
	}
	limit := int64(sdui.MaxImageBytes)
	if kind == sdui.AssetVideo {
		limit = sdui.MaxVideoBytes
	}
	rel := filepath.ToSlash(filepath.Join(pluginID, webRoot, path))
	data, _, err := safefs.ReadFile(d.pluginDir, rel, limit)
	if err != nil {
		return false
	}
	if kind == sdui.AssetVideo {
		return isH264MP4(data)
	}
	return isImage(data)
}

// isImage reports whether data starts like a PNG, a JPEG or a WebP.
func isImage(data []byte) bool {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return true
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return true
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return true
	}
	return false
}

// isH264MP4 reports whether data is an MP4 whose every video track is
// H.264, the one codec every client decodes. It walks the boxes of an ISO
// base media file down to the sample descriptions (moov, trak, mdia, minf,
// stbl, stsd) and reads the codec each track declares. A file with no video
// track, or with one of another codec, is refused; an audio track is let
// through, the clients play the loop muted.
func isH264MP4(data []byte) bool {
	if len(data) < 12 || !bytes.Equal(data[4:8], []byte("ftyp")) {
		return false
	}
	moov, ok := mp4Box(data, "moov")
	if !ok {
		return false
	}
	video := 0
	for rest := moov; ; {
		trak, after, found := mp4Next(rest, "trak")
		if !found {
			break
		}
		rest = after
		codec, isVideo := mp4TrackCodec(trak)
		if !isVideo {
			continue
		}
		if codec != "avc1" && codec != "avc3" {
			return false
		}
		video++
	}
	return video > 0
}

// mp4TrackCodec reads a track's handler and the four-character code of its
// first sample description.
func mp4TrackCodec(trak []byte) (codec string, isVideo bool) {
	mdia, ok := mp4Box(trak, "mdia")
	if !ok {
		return "", false
	}
	// hdlr: version and flags (4), pre_defined (4), then the handler type.
	hdlr, ok := mp4Box(mdia, "hdlr")
	if !ok || len(hdlr) < 12 || string(hdlr[8:12]) != "vide" {
		return "", false
	}
	stsd := mdia
	for _, name := range []string{"minf", "stbl", "stsd"} {
		if stsd, ok = mp4Box(stsd, name); !ok {
			return "", true
		}
	}
	// stsd: version and flags (4), entry count (4), then the entries, each
	// a box named by its codec.
	if len(stsd) < 16 {
		return "", true
	}
	return string(stsd[12:16]), true
}

// mp4Box returns the body of the first box called name in data.
func mp4Box(data []byte, name string) ([]byte, bool) {
	body, _, ok := mp4Next(data, name)
	return body, ok
}

// mp4Next returns the body of the next box called name in data, and what
// follows that box.
func mp4Next(data []byte, name string) (body, after []byte, ok bool) {
	for len(data) >= 8 {
		size := int(data[0])<<24 | int(data[1])<<16 | int(data[2])<<8 | int(data[3])
		header := 8
		switch {
		case size == 0:
			size = len(data) // the box runs to the end
		case size == 1:
			// A 64-bit size: more than this check ever reads.
			return nil, nil, false
		}
		if size < header || size > len(data) {
			return nil, nil, false
		}
		if string(data[4:8]) == name {
			return data[header:size], data[size:], true
		}
		data = data[size:]
	}
	return nil, nil, false
}
