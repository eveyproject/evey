package mkvgo

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func testBox(typ string, payload ...[]byte) []byte {
	var body []byte
	for _, p := range payload {
		body = append(body, p...)
	}
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out, uint32(8+len(body))) //nolint:gosec // test sizes
	copy(out[4:], typ)
	return append(out, body...)
}

// testTrak is a track reduced to what the reader looks at: its header flags
// and its handler type.
func testTrak(handler string, flags byte) []byte {
	tkhd := testBox("tkhd", []byte{0, 0, 0, flags}, make([]byte, 80))
	hdlr := testBox("hdlr", make([]byte, 8), []byte(handler), make([]byte, 13))
	return testBox("trak", tkhd, testBox("mdia", testBox("mdhd", make([]byte, 24)), hdlr))
}

// trackFlags returns the low flag byte of every track header, in file order.
func trackFlags(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var flags []byte
	for i := 0; i+12 <= len(data); i++ {
		if string(data[i:i+4]) == "tkhd" {
			flags = append(flags, data[i+7])
		}
	}
	return flags
}

func writeTestMP4(t *testing.T, traks ...[]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "film.mp4")
	file := append(testBox("ftyp", []byte("isom"), make([]byte, 4)), testBox("moov", append([][]byte{testBox("mvhd", make([]byte, 100))}, traks...)...)...)
	file = append(file, testBox("mdat", make([]byte, 64))...)
	if err := os.WriteFile(path, file, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

func TestEnableLeadTracks(t *testing.T) {
	cases := []struct {
		name string
		in   [][]byte
		want []byte
	}{
		{"no track enabled: the first of each kind is", [][]byte{testTrak("vide", 6), testTrak("soun", 6), testTrak("soun", 6), testTrak("text", 6)}, []byte{7, 7, 6, 6}},
		{"a kind with an enabled track keeps its order", [][]byte{testTrak("vide", 7), testTrak("soun", 6), testTrak("soun", 7)}, []byte{7, 6, 7}},
		{"only the silent kind is touched", [][]byte{testTrak("vide", 7), testTrak("soun", 6)}, []byte{7, 7}},
		{"no audio at all", [][]byte{testTrak("vide", 6)}, []byte{7}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTestMP4(t, tc.in...)
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if leadErr := enableLeadTracks(path); leadErr != nil {
				t.Fatalf("enableLeadTracks: %v", leadErr)
			}
			got := trackFlags(t, path)
			if string(got) != string(tc.want) {
				t.Errorf("track flags %v, want %v", got, tc.want)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if after.Size() != before.Size() {
				t.Errorf("the file changed size: %d then %d", before.Size(), after.Size())
			}
		})
	}
}

func TestEnableLeadTracksRefusesAFileWithoutAMovieHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "junk.mp4")
	if err := os.WriteFile(path, testBox("mdat", make([]byte, 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := enableLeadTracks(path); err == nil {
		t.Error("a file with no movie header was accepted")
	}
}
