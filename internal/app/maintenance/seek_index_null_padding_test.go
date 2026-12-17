package maintenance_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmaintenance "github.com/eveyproject/evey/internal/app/maintenance"
	"github.com/eveyproject/evey/internal/domain/mkv"
)

type paddingLibrary struct {
	padded, truncated, healthy string
	reidx                      *fakeReindexer
	diag                       fakeDiagnoser
	rec                        *fakeDamageRecorder
	svc                        *appmaintenance.SeekIndexService
}

// A usable index and null bytes in the head, the same with a missing tail,
// and a clean file. Once rewritten, the padded file diagnoses clean.
func newPaddingLibrary(t *testing.T) *paddingLibrary {
	t.Helper()
	dir := t.TempDir()
	l := &paddingLibrary{
		padded:    filepath.Join(dir, "padded.mkv"),
		truncated: filepath.Join(dir, "truncated.mkv"),
		healthy:   filepath.Join(dir, "healthy.mkv"),
	}
	for _, p := range []string{l.padded, l.truncated, l.healthy} {
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
	}
	pad := mkv.DiagnosisFinding{Kind: "null-padding", Detail: "5 null byte(s) between elements ahead of the first Cluster"}
	padded := &mkv.Diagnosis{Findings: []mkv.DiagnosisFinding{pad}}
	l.diag = fakeDiagnoser{byPath: map[string]*mkv.Diagnosis{
		l.padded:    padded,
		l.truncated: {Findings: []mkv.DiagnosisFinding{pad, {Kind: "truncated"}}, Truncated: true},
		l.healthy:   {Healthy: true},
	}}
	l.reidx = &fakeReindexer{
		hasIndex:    map[string]bool{l.padded: true, l.truncated: true, l.healthy: true},
		onReindexed: func(p string) { *l.diag.byPath[p] = mkv.Diagnosis{Healthy: true} },
	}
	l.rec = &fakeDamageRecorder{}
	cat := fakeCatalog{files: []appmaintenance.MediaRef{
		{MediaID: "m1", Path: l.padded}, {MediaID: "m2", Path: l.truncated}, {MediaID: "m3", Path: l.healthy},
	}}
	l.svc = appmaintenance.NewSeekIndexService(l.reidx, cat, nil).WithDiagnoser(l.diag).WithContainerDamageRecorder(l.rec)
	require.NoError(t, l.svc.StartScan(context.Background(), ""))
	waitIdle(t, l.svc)
	return l
}

func (l *paddingLibrary) status(t *testing.T, path string) appmaintenance.SeekStatus {
	t.Helper()
	res, _, ok := l.svc.CachedScan("")
	require.True(t, ok)
	for _, it := range res.Items {
		if it.Path == path {
			return it
		}
	}
	t.Fatalf("no status for %s", path)
	return appmaintenance.SeekStatus{}
}

// Null padding is repairable and keeps the file from direct play, without
// counting as damage or as an index defect.
func TestNullPadding_ScanFlagsItRepairableAndKeepsItFromDirectPlay(t *testing.T) {
	l := newPaddingLibrary(t)
	st := l.status(t, l.padded)
	assert.True(t, st.NullPadding)
	assert.True(t, st.HasIndex, "its index is usable")
	assert.Zero(t, st.DamagedBytes, "no media is lost")
	assert.Equal(t, appmaintenance.VerdictRepairable, st.Verdict())
	assert.Equal(t, appmaintenance.VerdictInformational, l.status(t, l.truncated).Verdict(), "an incomplete download waits for its source")
	res, _, _ := l.svc.CachedScan("")
	assert.Equal(t, 2, res.NullPadding)
	assert.Equal(t, 0, res.Damaged)
	assert.Equal(t, map[string]int64{l.padded: 1, l.truncated: 1, l.healthy: 0}, l.rec.set)
}

// "Repair all" rewrites the padded file's head, lossless whatever the run
// asked, and hands it back to direct play once it diagnoses clean.
func TestNullPadding_RepairAllRewritesTheHead(t *testing.T) {
	for _, run := range []appmaintenance.ReindexRunOptions{{}, {Mode: mkv.ModeInPlace}, {Resync: true}} {
		l := newPaddingLibrary(t)
		require.NoError(t, l.svc.StartRepairLibrary(context.Background(), "", run))
		waitIdle(t, l.svc)
		assert.Equal(t, []string{l.padded}, l.reidx.reindexed, "only the padded file, never the truncated one: %+v", run)
		opts := l.reidx.opts[l.padded]
		assert.True(t, opts.NullPadding, "a usable index alone would skip it")
		assert.False(t, opts.Resync, "the repair loses nothing: never the resync")
		if run.Mode == mkv.ModeInPlace {
			assert.Equal(t, mkv.ModeInPlace, opts.Mode, "the operator's mode is kept")
		}
		st := l.status(t, l.padded)
		assert.False(t, st.NullPadding)
		assert.Equal(t, appmaintenance.VerdictHealthy, st.Verdict())
		assert.Zero(t, l.rec.set[l.padded], "handed over whole again")
	}
}

// The repair of one file asks for the head rewrite when its status carries
// null padding, and only then.
func TestNullPadding_RepairOfOneFile(t *testing.T) {
	l := newPaddingLibrary(t)
	require.NoError(t, l.svc.StartReindexMedia(context.Background(), "m1", appmaintenance.ReindexRunOptions{}))
	waitIdle(t, l.svc)
	require.NoError(t, l.svc.StartReindexMedia(context.Background(), "m3", appmaintenance.ReindexRunOptions{}))
	waitIdle(t, l.svc)
	assert.True(t, l.reidx.opts[l.padded].NullPadding)
	assert.False(t, l.reidx.opts[l.healthy].NullPadding)
}
