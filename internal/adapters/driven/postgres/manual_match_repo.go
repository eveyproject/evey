package postgres

import (
	"context"
	"database/sql"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// ManualMatchRepository stores which titles were identified by hand.
type ManualMatchRepository struct {
	db *sql.DB
}

func NewManualMatchRepository(db *sql.DB) *ManualMatchRepository {
	return &ManualMatchRepository{db: db}
}

func (r *ManualMatchRepository) exec(ctx context.Context, op, query, mediaItemID string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.manual_match."+op)
	defer span.End()
	span.SetAttributes(attribute.String("media_item.id", mediaItemID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	if _, err := txFromCtx(ctx, r.db).ExecContext(ctx, query, mediaItemID); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *ManualMatchRepository) Mark(ctx context.Context, mediaItemID string) error {
	return r.exec(ctx, "Mark",
		`INSERT INTO metadata_manual_matches (media_item_id) VALUES ($1) ON CONFLICT DO NOTHING`, mediaItemID)
}

func (r *ManualMatchRepository) Clear(ctx context.Context, mediaItemID string) error {
	return r.exec(ctx, "Clear", `DELETE FROM metadata_manual_matches WHERE media_item_id = $1`, mediaItemID)
}

func (r *ManualMatchRepository) IsManual(ctx context.Context, mediaItemID string) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.manual_match.IsManual")
	defer span.End()
	span.SetAttributes(attribute.String("media_item.id", mediaItemID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var found bool
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM metadata_manual_matches WHERE media_item_id = $1)`, mediaItemID).Scan(&found)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	return found, nil
}
