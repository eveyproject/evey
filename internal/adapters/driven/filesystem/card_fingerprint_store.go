package filesystem

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
)

const cardMagic = "EVFC"

// cardValueSize is one keyframe: time u32 (ms) | fingerprint u64 | deviation u8.
const cardValueSize = 4 + 8 + 1

// CardFingerprintStore keeps title-card fingerprints on disk, in the same file
// layout as the other fingerprint stores. It implements
// library.IntroCardFingerprintCacheRepository.
type CardFingerprintStore struct{ d fingerprintDir }

// NewCardFingerprintStore stores under root/card.
func NewCardFingerprintStore(root string) *CardFingerprintStore {
	return &CardFingerprintStore{d: fingerprintDir{dir: filepath.Join(root, "card"), magic: cardMagic}}
}

func (s *CardFingerprintStore) Get(_ context.Context, mediaItemID string) (*library.IntroCardFingerprintCacheEntry, error) {
	buf, err := s.d.read(mediaItemID)
	if err != nil {
		return nil, err
	}
	h, count, raw, err := s.d.decode(buf)
	if err != nil || len(raw) != cardValueSize*count {
		return nil, shared.ErrNotFound
	}
	e := &library.IntroCardFingerprintCacheEntry{
		MediaItemID: mediaItemID, FileFingerprint: h.fileFingerprint, WindowSec: int(h.window), AlgoVersion: h.algo,
		ExtractedAt: h.extractedAt,
		PtsMs:       make([]int64, count), Hashes: make([]uint64, count), Std: make([]uint8, count),
	}
	for i := range count {
		v := raw[i*cardValueSize:]
		e.PtsMs[i] = int64(binary.LittleEndian.Uint32(v))
		e.Hashes[i] = binary.LittleEndian.Uint64(v[4:])
		e.Std[i] = v[12]
	}
	return e, nil
}

func (s *CardFingerprintStore) Upsert(_ context.Context, entry *library.IntroCardFingerprintCacheEntry) error {
	n := len(entry.PtsMs)
	if len(entry.Hashes) != n || len(entry.Std) != n {
		return fmt.Errorf("card store: %d times, %d fingerprints, %d deviations", n, len(entry.Hashes), len(entry.Std))
	}
	if entry.WindowSec < 0 || entry.WindowSec > math.MaxInt32 {
		return fmt.Errorf("card store: window %d out of range", entry.WindowSec)
	}
	at := entry.ExtractedAt
	if at.IsZero() {
		at = time.Now()
	}
	raw := make([]byte, cardValueSize*n)
	for i := range n {
		if entry.PtsMs[i] < 0 || entry.PtsMs[i] > math.MaxUint32 {
			return fmt.Errorf("card store: keyframe time %d out of range", entry.PtsMs[i])
		}
		v := raw[i*cardValueSize:]
		binary.LittleEndian.PutUint32(v, uint32(entry.PtsMs[i]))
		binary.LittleEndian.PutUint64(v[4:], entry.Hashes[i])
		v[12] = entry.Std[i]
	}
	blob, err := s.d.encode(fingerprintHeader{
		algo: entry.AlgoVersion, window: int32(entry.WindowSec), extractedAt: at, fileFingerprint: entry.FileFingerprint,
	}, raw, n)
	if err != nil {
		return err
	}
	return s.d.write(entry.MediaItemID, blob)
}

func (s *CardFingerprintStore) Delete(_ context.Context, mediaItemID string) error {
	return s.d.remove(mediaItemID)
}

// MediaItemIDs lists the ids that have an entry file.
func (s *CardFingerprintStore) MediaItemIDs(ctx context.Context) ([]string, error) {
	return s.d.ids(ctx)
}
