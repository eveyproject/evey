package transcoding

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// aBox is a television app's User-Agent, the device a check is kept under.
const aBox = "EveyTV/0.2.0 (Android TV 9; Box)"

type fakeDecoderRepo struct {
	mu   sync.Mutex
	rows map[deviceKey]domaintranscoding.DecoderCheck
}

func newFakeDecoderRepo() *fakeDecoderRepo {
	return &fakeDecoderRepo{rows: map[deviceKey]domaintranscoding.DecoderCheck{}}
}

func (f *fakeDecoderRepo) SaveDecoderCheck(_ context.Context, c domaintranscoding.DecoderCheck) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[deviceKey{c.UserID, c.Device}] = c
	return nil
}

func (f *fakeDecoderRepo) DeleteDecoderCheck(_ context.Context, userID, device string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, deviceKey{userID, device})
	return nil
}

func (f *fakeDecoderRepo) LoadDecoderChecks(_ context.Context, since time.Time) ([]domaintranscoding.DecoderCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domaintranscoding.DecoderCheck
	for k, c := range f.rows {
		if c.At.Before(since) {
			delete(f.rows, k)
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// The restart that sent a TV's next title to a transcode it did not need:
// the check the box reported before is still there after it.
func TestDeviceDecoderMemory_SurvivesARestart(t *testing.T) {
	repo := newFakeDecoderRepo()
	before := NewDeviceDecoderMemory().WithRepo(repo)
	before.ObservePlayerEvent("usr-1", aBox, "ac3go_check", "declared=ac3,eac3 blocked=no")

	after := NewDeviceDecoderMemory().WithRepo(repo)
	require.NoError(t, after.Load(context.Background()))
	_, added := after.Complete("usr-1", aBox, baseline)
	assert.Equal(t, []string{"ac3", "eac3"}, added)
}

// A decoder that broke down must not come back with the restart.
func TestDeviceDecoderMemory_AFailureIsForgottenAcrossARestart(t *testing.T) {
	repo := newFakeDecoderRepo()
	before := NewDeviceDecoderMemory().WithRepo(repo)
	before.ObservePlayerEvent("usr-1", aBox, "ac3go_check", "declared=ac3,eac3 blocked=no")
	before.ObservePlayerEvent("usr-1", aBox, "ac3go_abnormal_exit", "")

	after := NewDeviceDecoderMemory().WithRepo(repo)
	require.NoError(t, after.Load(context.Background()))
	_, added := after.Complete("usr-1", aBox, baseline)
	assert.Empty(t, added)
}

// A check older than the trust window stays out.
func TestDeviceDecoderMemory_LoadLeavesExpiredChecksOut(t *testing.T) {
	repo := newFakeDecoderRepo()
	old := time.Now().Add(-deviceDecoderTTL - time.Hour)
	require.NoError(t, repo.SaveDecoderCheck(context.Background(), domaintranscoding.DecoderCheck{UserID: "usr-1", Device: aBox, Codecs: []string{"ac3"}, At: old}))

	d := NewDeviceDecoderMemory().WithRepo(repo)
	require.NoError(t, d.Load(context.Background()))
	_, added := d.Complete("usr-1", aBox, baseline)
	assert.Empty(t, added)
}

type countingDecoderRepo struct {
	*fakeDecoderRepo
	deletes int
}

func (c *countingDecoderRepo) DeleteDecoderCheck(ctx context.Context, userID, device string) error {
	c.deletes++
	return c.fakeDecoderRepo.DeleteDecoderCheck(ctx, userID, device)
}

// A slow box's blocked check comes at every launch: nothing to drop in the
// repo for a device the memory never held.
func TestDeviceDecoderMemory_BlockedCheckOfAnUnknownDeviceWritesNothing(t *testing.T) {
	repo := &countingDecoderRepo{fakeDecoderRepo: newFakeDecoderRepo()}
	d := NewDeviceDecoderMemory().WithRepo(repo)
	d.ObservePlayerEvent("usr-1", aBox, "ac3go_check", "declared=ac3,eac3 blocked=bench")
	assert.Zero(t, repo.deletes)
	d.ObservePlayerEvent("usr-1", aBox, "ac3go_check", "declared=ac3,eac3 blocked=no")
	d.ObservePlayerEvent("usr-1", aBox, "ac3go_check", "declared=ac3,eac3 blocked=bench")
	assert.Equal(t, 1, repo.deletes)
}

// The device is the client's User-Agent: an endless one is kept under a
// bounded key, and still matched.
func TestDeviceDecoderMemory_BoundsTheDeviceKey(t *testing.T) {
	repo := newFakeDecoderRepo()
	d := NewDeviceDecoderMemory().WithRepo(repo)
	long := aBox + strings.Repeat("x", 4000)
	d.ObservePlayerEvent("usr-1", long, "ac3go_check", "declared=ac3 blocked=no")
	for k := range repo.rows {
		assert.LessOrEqual(t, len(k.device), maxDeviceKeyLen)
	}
	_, added := d.Complete("usr-1", long, baseline)
	assert.Equal(t, []string{"ac3"}, added)
}
