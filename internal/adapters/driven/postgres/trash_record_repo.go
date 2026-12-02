package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// TrashRecordRepository stores what the server knew of each trashed file.
type TrashRecordRepository struct {
	db *sql.DB
}

func NewTrashRecordRepository(db *sql.DB) *TrashRecordRepository {
	return &TrashRecordRepository{db: db}
}

const trashRecordColumns = `trashed_path, library_id, original_path, media_item_id, item_type, title, year,
	series_title, season, episode, tmdb_id, imdb_id, reason, kept_path, trashed_by_id, trashed_by, plugin_id,
	poster_path, poster_url, trashed_at`

func (r *TrashRecordRepository) Save(ctx context.Context, rec *library.TrashRecord) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.trashrecord.Save")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		INSERT INTO trashed_media (`+trashRecordColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		ON CONFLICT (trashed_path) DO UPDATE SET
			library_id = EXCLUDED.library_id, original_path = EXCLUDED.original_path,
			media_item_id = EXCLUDED.media_item_id, item_type = EXCLUDED.item_type,
			title = EXCLUDED.title, year = EXCLUDED.year, series_title = EXCLUDED.series_title,
			season = EXCLUDED.season, episode = EXCLUDED.episode, tmdb_id = EXCLUDED.tmdb_id,
			imdb_id = EXCLUDED.imdb_id, reason = EXCLUDED.reason, kept_path = EXCLUDED.kept_path,
			trashed_by_id = EXCLUDED.trashed_by_id, trashed_by = EXCLUDED.trashed_by,
			plugin_id = EXCLUDED.plugin_id, poster_path = EXCLUDED.poster_path,
			poster_url = EXCLUDED.poster_url, trashed_at = EXCLUDED.trashed_at`,
		rec.TrashedPath, rec.LibraryID, rec.OriginalPath, rec.MediaItemID, rec.ItemType, rec.Title, rec.Year,
		rec.SeriesTitle, rec.Season, rec.Episode, rec.TmdbID, rec.ImdbID, rec.Reason, rec.KeptPath,
		rec.TrashedByID, rec.TrashedBy, rec.PluginID, rec.PosterPath, rec.PosterURL, rec.TrashedAt)
	if err != nil {
		return fmt.Errorf("TrashRecordRepo.Save: %w", err)
	}
	return nil
}

type trashRecordScanner interface{ Scan(dest ...any) error }

func scanTrashRecord(row trashRecordScanner) (*library.TrashRecord, error) {
	var rec library.TrashRecord
	err := row.Scan(&rec.TrashedPath, &rec.LibraryID, &rec.OriginalPath, &rec.MediaItemID, &rec.ItemType, &rec.Title, &rec.Year,
		&rec.SeriesTitle, &rec.Season, &rec.Episode, &rec.TmdbID, &rec.ImdbID, &rec.Reason, &rec.KeptPath,
		&rec.TrashedByID, &rec.TrashedBy, &rec.PluginID, &rec.PosterPath, &rec.PosterURL, &rec.TrashedAt)
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *TrashRecordRepository) Get(ctx context.Context, trashedPath string) (*library.TrashRecord, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.trashrecord.Get")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rec, err := scanTrashRecord(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT `+trashRecordColumns+` FROM trashed_media WHERE trashed_path = $1`, trashedPath))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("TrashRecordRepo.Get: %w", err)
	}
	return rec, nil
}

func (r *TrashRecordRepository) List(ctx context.Context) ([]*library.TrashRecord, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.trashrecord.List")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT `+trashRecordColumns+` FROM trashed_media ORDER BY trashed_path`)
	if err != nil {
		return nil, fmt.Errorf("TrashRecordRepo.List: %w", err)
	}
	defer rows.Close()
	var out []*library.TrashRecord
	for rows.Next() {
		rec, err := scanTrashRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("TrashRecordRepo.List scan: %w", err)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("TrashRecordRepo.List rows: %w", err)
	}
	return out, nil
}

func (r *TrashRecordRepository) Delete(ctx context.Context, trashedPaths []string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.trashrecord.Delete")
	defer span.End()
	if len(trashedPaths) == 0 {
		return nil
	}
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	if _, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`DELETE FROM trashed_media WHERE trashed_path = ANY($1)`, pq.Array(trashedPaths)); err != nil {
		return fmt.Errorf("TrashRecordRepo.Delete: %w", err)
	}
	return nil
}
