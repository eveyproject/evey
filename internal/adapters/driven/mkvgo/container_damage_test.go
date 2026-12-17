package mkvgo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/domain/mkv"
)

// withHeadJunk copies a fixture whose last element ahead of the first Cluster
// is a Void and turns that Void's last n bytes into junk: the Void is declared
// n bytes shorter, so a reader lands on bytes that do not parse before the
// Cluster. Nothing moves, every offset in the file stays true. It is the shape
// of a library file a television refused: "0000" and two NULs between a Void
// and the first Cluster, left by an in-place tag edit.
func withHeadJunk(t *testing.T, src string, n int) string {
	t.Helper()
	return withHeadBytes(t, src, []byte("0000\x00\x00\x00\x00\x00\x00")[:n])
}

// withHeadBytes is withHeadJunk with the bytes given: null bytes alone are
// the null padding an element that declares less than it holds leaves.
func withHeadBytes(t *testing.T, src string, junk []byte) string {
	t.Helper()
	n := len(junk)
	b, err := os.ReadFile(src)
	require.NoError(t, err)
	vint := func(p int) (v, l int) {
		for l = 1; b[p]&(0x80>>(l-1)) == 0; l++ {
		}
		v = int(b[p]) & (0x80>>(l-1) - 1)
		for i := 1; i < l; i++ {
			v = v<<8 | int(b[p+i])
		}
		return v, l
	}
	id := func(p int) (v, l int) {
		for l = 1; b[p]&(0x80>>(l-1)) == 0; l++ {
		}
		for i := range l {
			v = v<<8 | int(b[p+i])
		}
		return v, l
	}
	_, il := id(0)
	s, sl := vint(il)
	p := il + sl + s // past the EBML header
	_, il = id(p)
	_, sl = vint(p + il)
	p += il + sl // into the Segment
	voidAt, voidIDLen, voidSizeLen, voidSize := -1, 0, 0, 0
	for {
		eid, il := id(p)
		s, sl := vint(p + il)
		if eid == 0x1F43B675 {
			break
		}
		if eid == 0xEC {
			voidAt, voidIDLen, voidSizeLen, voidSize = p, il, sl, s
		} else {
			voidAt = -1
		}
		p += il + sl + s
	}
	require.NotEqual(t, -1, voidAt, "the fixture must carry a Void right before its first Cluster")
	require.Equal(t, 1, voidSizeLen, "a one-byte Void size is rewritten in place")
	require.GreaterOrEqual(t, voidSize, n)
	b[voidAt+voidIDLen] = byte(0x80 | (voidSize - n))
	end := voidAt + voidIDLen + voidSizeLen + voidSize
	copy(b[end-n:end], junk)
	out := filepath.Join(t.TempDir(), "head-junk.mkv")
	require.NoError(t, os.WriteFile(out, b, 0o600))
	return out
}

// The head junk is counted: mkvgo raises a damaged finding for it without a
// tolerant walk, so the byte count came back 0 and the file read as clean to
// the playback gate and to the resync repair.
func TestProbeContainerDamage_CountsHeadJunk(t *testing.T) {
	a := New()
	clean := filepath.Join("testdata", "two_editions.mkv")
	n, err := a.ProbeContainerDamage(t.Context(), clean)
	require.NoError(t, err)
	require.Zero(t, n, "the untouched fixture is clean")

	damaged := withHeadJunk(t, clean, 6)
	n, err = a.ProbeContainerDamage(t.Context(), damaged)
	require.NoError(t, err)
	require.EqualValues(t, 6, n)

	d, err := a.Diagnose(t.Context(), damaged)
	require.NoError(t, err)
	require.True(t, d.Damaged())
	require.EqualValues(t, 6, d.DamagedBytes, "the media-health scan sees the same count")
}

func TestProbeContainerDamage_IgnoresOtherContainers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.mp4")
	require.NoError(t, os.WriteFile(p, []byte("not matroska"), 0o600))
	n, err := New().ProbeContainerDamage(t.Context(), p)
	require.NoError(t, err)
	require.Zero(t, n)
}

// Null bytes in the head lose no media, but a demuxer that resynchronizes
// there can misread the file: it is kept out of direct play like a damaged
// one, never reported as damage, and the reindex rewrites its head over them
// once asked to, even though its index is usable.
func TestNullPadding_KeptFromDirectPlayAndRepairedByTheReindex(t *testing.T) {
	a := New()
	clean := filepath.Join("testdata", "two_editions.mkv")
	for _, mode := range []string{mkv.ModeInPlace, mkv.ModeRewrite} {
		t.Run(mode, func(t *testing.T) {
			padded := withHeadBytes(t, clean, make([]byte, 5))
			d, err := a.Diagnose(t.Context(), padded)
			require.NoError(t, err)
			require.True(t, d.NullPadding(), "findings %+v", d.Findings)
			require.False(t, d.Damaged(), "no media is lost")
			require.Zero(t, d.DamagedBytes)
			n, err := a.ProbeContainerDamage(t.Context(), padded)
			require.NoError(t, err)
			require.EqualValues(t, 1, n, "kept from direct play")

			res, err := a.ReindexInPlace(t.Context(), padded, mkv.ReindexOptions{Mode: mode})
			require.NoError(t, err)
			require.True(t, res.Skipped, "without the flag a usable index means nothing to do")

			res, err = a.ReindexInPlace(t.Context(), padded, mkv.ReindexOptions{Mode: mode, NullPadding: true, DeepVerify: true})
			require.NoError(t, err)
			require.False(t, res.Skipped)
			d, err = a.Diagnose(t.Context(), padded)
			require.NoError(t, err)
			require.True(t, d.Healthy, "findings after the repair %+v", d.Findings)
			n, err = a.ProbeContainerDamage(t.Context(), padded)
			require.NoError(t, err)
			require.Zero(t, n, "handed over whole again")
		})
	}
}
