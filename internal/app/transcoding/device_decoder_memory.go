package transcoding

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
)

// DeviceDecoderMemory remembers, per user and device, the audio codecs the
// app's own decoder (ac3go) passed its launch check for, as the app reports it
// in its ac3go_check beacon. A TV app checks that decoder in the background
// when its player opens, and its first stream negotiation after a cold start
// can leave before the check ends: it then declares the baseline only, and
// an AC-3 film it plays as it is gets its audio transcoded. The app builds in
// the store cannot be changed for days, so the server completes that first
// declaration from what the same device reported before.
//
// Only the stream verdict reads it (GetStreamInfo), never the HLS URLs: a
// master and its segments re-derive one decision from their own query, and a
// memory that moved between two of them would split it.
//
// With a repo it is written through and reloaded at boot (Load): held in
// memory alone, every restart sent each device's next title back to the
// baseline.
type DeviceDecoderMemory struct {
	// wmu orders the writes: a passed check and a failure of the same device
	// arriving together reach the repo in the order the memory took them, so
	// the repo never keeps a check the memory already forgot.
	wmu  sync.Mutex
	mu   sync.Mutex
	m    map[deviceKey]rememberedDecoders
	now  func() time.Time
	repo domaintranscoding.DecoderCheckRepo
}

type deviceKey struct{ userID, device string }

// maxDeviceKeyLen bounds the device name a check is kept under: it is the
// client's own User-Agent, which nothing else bounds.
const maxDeviceKeyLen = 256

func keyOf(userID, device string) deviceKey {
	if len(device) > maxDeviceKeyLen {
		device = device[:maxDeviceKeyLen]
	}
	return deviceKey{userID, device}
}

type rememberedDecoders struct {
	codecs []string
	at     time.Time
}

// deviceDecoderTTL bounds how long a check is trusted without a new one.
const deviceDecoderTTL = 30 * 24 * time.Hour

// maxRememberedDevices bounds the map: past it the oldest entry goes.
const maxRememberedDevices = 4096

// NewDeviceDecoderMemory returns an empty memory.
func NewDeviceDecoderMemory() *DeviceDecoderMemory {
	return &DeviceDecoderMemory{m: make(map[deviceKey]rememberedDecoders), now: time.Now}
}

// WithRepo makes the memory keep its checks in repo. Call Load once after.
func (d *DeviceDecoderMemory) WithRepo(repo domaintranscoding.DecoderCheckRepo) *DeviceDecoderMemory {
	d.repo = repo
	return d
}

// Load fills the memory with the checks the repo kept, the expired ones left
// out. Its error leaves the memory as it was: the beacons refill it.
func (d *DeviceDecoderMemory) Load(ctx context.Context) error {
	if d == nil || d.repo == nil {
		return nil
	}
	checks, err := d.repo.LoadDecoderChecks(ctx, d.now().Add(-deviceDecoderTTL))
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range checks {
		codecs := splitCodecs(strings.Join(c.Codecs, ","))
		if c.UserID == "" || c.Device == "" || len(codecs) == 0 {
			continue
		}
		key := keyOf(c.UserID, c.Device)
		if cur, ok := d.m[key]; ok && cur.at.After(c.At) {
			continue
		}
		if _, ok := d.m[key]; !ok && len(d.m) >= maxRememberedDevices {
			d.evictOldestLocked()
		}
		d.m[key] = rememberedDecoders{codecs: codecs, at: c.At}
	}
	return nil
}

// persistTimeout bounds a write-through: the beacon that carries it must not
// wait on a slow database.
const persistTimeout = 3 * time.Second

func (d *DeviceDecoderMemory) persist(key deviceKey, codecs []string, at time.Time) {
	if d.repo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()
	if err := d.repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: key.userID, Device: key.device, Codecs: codecs, At: at}); err != nil {
		slog.WarnContext(ctx, "device decoder check not kept, lost at the next restart", slog.String("user_id", key.userID), slog.Any("err", err))
	}
}

// ObservePlayerEvent records what a player beacon says about the app's
// decoder. A passed check is remembered; a blocked check, a decoder that fell
// behind, played silence or died while decoding is forgotten at once.
func (d *DeviceDecoderMemory) ObservePlayerEvent(userID, device, eventType, details string) {
	if d == nil || userID == "" || device == "" {
		return
	}
	key := keyOf(userID, device)
	switch eventType {
	case "ac3go_check":
		fields := beaconFields(details)
		codecs := splitCodecs(fields["declared"])
		if fields["blocked"] != "no" || len(codecs) == 0 {
			d.forget(key)
			return
		}
		d.wmu.Lock()
		defer d.wmu.Unlock()
		at := d.now()
		d.mu.Lock()
		if _, ok := d.m[key]; !ok && len(d.m) >= maxRememberedDevices {
			d.evictOldestLocked()
		}
		d.m[key] = rememberedDecoders{codecs: codecs, at: at}
		d.mu.Unlock()
		d.persist(key, codecs, at)
	case "ac3go_too_slow_error", "ac3go_silence_error", "ac3go_abnormal_exit":
		d.forget(key)
	}
}

// Complete returns declared with the remembered codecs of this device added,
// and the codecs it added. It adds nothing when the device already declares
// one of them: that declaration came after its check, and whatever it left
// out it left out on purpose.
func (d *DeviceDecoderMemory) Complete(userID, device string, declared []string) (out, added []string) {
	if d == nil || userID == "" || device == "" || len(declared) == 0 {
		return declared, nil
	}
	d.mu.Lock()
	entry, ok := d.m[keyOf(userID, device)]
	if ok && d.now().Sub(entry.at) > deviceDecoderTTL {
		delete(d.m, keyOf(userID, device))
		ok = false
	}
	d.mu.Unlock()
	if !ok {
		return declared, nil
	}
	for _, c := range entry.codecs {
		if slices.Contains(declared, c) {
			return declared, nil
		}
	}
	out = append(slices.Clone(declared), entry.codecs...)
	return out, slices.Clone(entry.codecs)
}

func (d *DeviceDecoderMemory) forget(key deviceKey) {
	d.wmu.Lock()
	defer d.wmu.Unlock()
	d.mu.Lock()
	_, had := d.m[key]
	delete(d.m, key)
	d.mu.Unlock()
	// The memory holds what the repo holds (Load): nothing to drop there for
	// a device it never had, which is every blocked check of a slow box.
	if d.repo == nil || !had {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), persistTimeout)
	defer cancel()
	if err := d.repo.DeleteDecoderCheck(ctx, key.userID, key.device); err != nil {
		// Left in the repo, the check would come back at the next restart
		// for a decoder that has since failed.
		slog.WarnContext(ctx, "device decoder check not dropped from the repo", slog.String("user_id", key.userID), slog.Any("err", err))
	}
}

func (d *DeviceDecoderMemory) evictOldestLocked() {
	var oldest deviceKey
	var at time.Time
	first := true
	for k, v := range d.m {
		if first || v.at.Before(at) {
			oldest, at, first = k, v.at, false
		}
	}
	delete(d.m, oldest)
}

// beaconFields reads the "key=value key=value" details of a beacon.
func beaconFields(details string) map[string]string {
	out := make(map[string]string)
	for f := range strings.FieldsSeq(details) {
		if k, v, ok := strings.Cut(f, "="); ok {
			out[k] = v
		}
	}
	return out
}

func splitCodecs(v string) []string {
	var out []string
	for c := range strings.SplitSeq(v, ",") {
		if c = strings.TrimSpace(strings.ToLower(c)); c != "" && c != "none" {
			out = append(out, c)
		}
	}
	return out
}
