package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/filesystem"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
)

// fingerprintRoot is where the intro-detection fingerprints live, beside the
// other derived per-media stores of the data directory.
const fingerprintRoot = "/data/fingerprints"

const (
	fingerprintPruneBatch = 1000
	fingerprintPruneEvery = 24 * time.Hour
)

// startFingerprintHousekeeping sweeps the files of media items that no longer
// exist, at boot and once a day.
func startFingerprintHousekeeping(ctx context.Context, db *sql.DB, audio *filesystem.AudioFingerprintStore, phash *filesystem.PhashFingerprintStore, card *filesystem.CardFingerprintStore) {
	go func() {
		t := time.NewTicker(fingerprintPruneEvery)
		defer t.Stop()
		for {
			pruneFingerprintOrphans(ctx, db, "audio", audio.MediaItemIDs, audio.Delete)
			pruneFingerprintOrphans(ctx, db, "phash", phash.MediaItemIDs, phash.Delete)
			pruneFingerprintOrphans(ctx, db, "card", card.MediaItemIDs, card.Delete)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// pruneFingerprintOrphans removes the files of media items that are gone.
// Any database error stops the sweep without removing anything more: deleting
// on a failed lookup would empty the store.
func pruneFingerprintOrphans(ctx context.Context, db *sql.DB, kind string, list func(context.Context) ([]string, error), remove func(context.Context, string) error) {
	ids, err := list(ctx)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			slog.WarnContext(ctx, "fingerprints: list files", slog.String("kind", kind), slog.Any("err", err))
		}
		return
	}
	removed := 0
	for start := 0; start < len(ids) && ctx.Err() == nil; start += fingerprintPruneBatch {
		batch := ids[start:min(start+fingerprintPruneBatch, len(ids))]
		live, err := postgres.ExistingMediaItemIDs(ctx, db, batch)
		if err != nil {
			slog.WarnContext(ctx, "fingerprints: look up media items", slog.String("kind", kind), slog.Any("err", err))
			return
		}
		for _, id := range batch {
			if _, ok := live[id]; ok {
				continue
			}
			if err := remove(ctx, id); err == nil {
				removed++
			}
		}
	}
	if removed > 0 {
		slog.InfoContext(ctx, "fingerprints: removed files of deleted media", slog.String("kind", kind), slog.Int("count", removed))
	}
}
