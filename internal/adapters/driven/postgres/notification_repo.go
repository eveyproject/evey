package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/notification"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type NotificationRepository struct {
	db *sql.DB
}

func NewNotificationRepository(db *sql.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

func (r *NotificationRepository) Create(ctx context.Context, n *notification.Notification) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.Create")
	defer span.End()
	span.SetAttributes(attribute.String("notification.id", n.ID), attribute.String("profile.id", string(n.ProfileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	relatedMediaID := sql.NullString{String: string(n.SeriesKey), Valid: n.SeriesKey != ""}
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO notifications (id, profile_id, type, title, subject, message, media_item_id, related_media_id, season_count, episode_count, level, created_at, expires_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		n.ID, n.ProfileID, string(n.Type), n.Title, n.Subject, n.Message, n.MediaItemID,
		relatedMediaID, n.SeasonCount, n.EpisodeCount,
		string(n.Level), n.CreatedAt, n.ExpiresAt,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// mediaStillExistsClause hides a notification whose subject left the library.
// media_item_id carries no foreign key (a batched "3 new episodes" line points
// at a season; the item may be re-imported under a new id), so a deleted or
// re-scanned title left its notifications behind: tapping one opened a media
// page that answers 404 and offers a "retry" that can never succeed (prod,
// 2026-09-03). The daily CleanupExpired sweeps the orphans out for good.
const mediaStillExistsClause = ` AND (media_item_id = '' OR EXISTS (SELECT 1 FROM media_items m WHERE m.id = notifications.media_item_id))`

func (r *NotificationRepository) ListByProfile(ctx context.Context, profileID shared.ProfileID, unreadOnly bool, limit, offset int) ([]*notification.Notification, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.ListByProfile")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	q := `SELECT id, profile_id, type, title, subject, message, media_item_id, related_media_id, season_count, episode_count, level, created_at, expires_at, read_at
	      FROM notifications WHERE profile_id = $1` + mediaStillExistsClause
	if unreadOnly {
		q += ` AND read_at IS NULL`
	}
	q += ` ORDER BY created_at DESC, id DESC`
	if limit <= 0 {
		limit = 200
	}
	q += ` LIMIT $2 OFFSET $3`
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, q, string(profileID), limit, offset)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	result, err := scanNotifications(rows)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

// FindRecentByProfilesTypeAndSeries is the batched form used during episode
// notification fan-out: one query for every profile in the fan-out instead of
// one query per profile, which was the O(profiles) round-trip on library scans
// with many series x many profiles.
func (r *NotificationRepository) FindRecentByProfilesTypeAndSeries(ctx context.Context, profileIDs []shared.ProfileID, types []notification.Type, seriesKey notification.SeriesKey, since time.Time) (map[shared.ProfileID][]*notification.Notification, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.FindRecentByProfilesTypeAndSeries")
	defer span.End()
	span.SetAttributes(attribute.Int("profile.count", len(profileIDs)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	if len(profileIDs) == 0 {
		return map[shared.ProfileID][]*notification.Notification{}, nil
	}

	strProfileIDs := make([]string, len(profileIDs))
	for i, id := range profileIDs {
		strProfileIDs[i] = string(id)
	}

	placeholders := make([]string, len(types))
	args := make([]interface{}, 0, len(types)+3)
	args = append(args, pq.Array(strProfileIDs), string(seriesKey), since)
	for i, t := range types {
		placeholders[i] = fmt.Sprintf("$%d", i+4)
		args = append(args, string(t))
	}
	q := `SELECT id, profile_id, type, title, subject, message, media_item_id, related_media_id, season_count, episode_count, level, created_at, expires_at, read_at
	      FROM notifications
	      WHERE profile_id = ANY($1)
	        AND related_media_id = $2
	        AND created_at >= $3
	        AND type IN (` + strings.Join(placeholders, ",") + `)
	      ORDER BY created_at DESC, id DESC`

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, q, args...)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	result, err := scanNotifications(rows)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	byProfile := make(map[shared.ProfileID][]*notification.Notification, len(profileIDs))
	for _, n := range result {
		byProfile[n.ProfileID] = append(byProfile[n.ProfileID], n)
	}
	return byProfile, nil
}

func (r *NotificationRepository) Update(ctx context.Context, n *notification.Notification) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.Update")
	defer span.End()
	span.SetAttributes(attribute.String("notification.id", n.ID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE notifications SET title = $1, subject = $2, season_count = $3, episode_count = $4 WHERE id = $5 AND profile_id = $6`,
		n.Title, n.Subject, n.SeasonCount, n.EpisodeCount, n.ID, n.ProfileID,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func scanNotifications(rows *sql.Rows) ([]*notification.Notification, error) {
	var result []*notification.Notification
	for rows.Next() {
		n := &notification.Notification{}
		var typ, lvl string
		var relatedMediaID sql.NullString
		if err := rows.Scan(&n.ID, &n.ProfileID, &typ, &n.Title, &n.Subject, &n.Message, &n.MediaItemID,
			&relatedMediaID, &n.SeasonCount, &n.EpisodeCount, &lvl,
			&n.CreatedAt, &n.ExpiresAt, &n.ReadAt); err != nil {
			return nil, err
		}
		n.Type = notification.Type(typ)
		n.Level = notification.Level(lvl)
		if relatedMediaID.Valid {
			n.SeriesKey = notification.SeriesKey(relatedMediaID.String)
		}
		result = append(result, n)
	}
	return result, rows.Err()
}

func (r *NotificationRepository) MarkRead(ctx context.Context, id string, profileID shared.ProfileID) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.MarkRead")
	defer span.End()
	span.SetAttributes(attribute.String("notification.id", id), attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	now := time.Now()
	// COALESCE rather than a `read_at IS NULL` filter, so that "already read"
	// still matches its row. With the filter in the WHERE clause, zero rows
	// meant either "already read" (a fine no-op) or "no such notification / not
	// yours" (the caller's mistake) - indistinguishable, so the result was
	// dropped and every caller got a success. Marking someone else's
	// notification, or a typo'd id, answered 200 and changed nothing.
	//
	// Keeping the original timestamp makes re-marking idempotent, which is what
	// lets zero rows now mean exactly one thing.
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `UPDATE notifications SET read_at = COALESCE(read_at, $1) WHERE id = $2 AND profile_id = $3`, now, id, string(profileID))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		span.RecordError(shared.ErrNotFound)
		span.SetStatus(codes.Error, shared.ErrNotFound.Error())
		return shared.ErrNotFound
	}
	return nil
}

func (r *NotificationRepository) MarkAllRead(ctx context.Context, profileID shared.ProfileID) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.MarkAllRead")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	now := time.Now()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `UPDATE notifications SET read_at = $1 WHERE profile_id = $2 AND read_at IS NULL`, now, string(profileID))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// UnreadCount leaves out plugin_error: every client hides those rows from the
// list (the plugin dashboard shows them), so counting them lit a badge over an
// empty list.
func (r *NotificationRepository) UnreadCount(ctx context.Context, profileID shared.ProfileID) (int, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.UnreadCount")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var count int
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notifications WHERE profile_id = $1 AND read_at IS NULL AND type <> $2`+mediaStillExistsClause,
		string(profileID), string(notification.TypePluginError),
	).Scan(&count)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}
	return count, nil
}

func (r *NotificationRepository) DeleteAll(ctx context.Context, profileID shared.ProfileID) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.DeleteAll")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM notifications WHERE profile_id = $1`, string(profileID))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *NotificationRepository) DeleteByMediaItem(ctx context.Context, mediaItemID shared.MediaItemID) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.DeleteByMediaItem")
	defer span.End()
	span.SetAttributes(attribute.String("media_item.id", string(mediaItemID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM notifications WHERE media_item_id = $1`, string(mediaItemID))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *NotificationRepository) CleanupExpired(ctx context.Context) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.notification.CleanupExpired")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM notifications WHERE (expires_at IS NOT NULL AND expires_at < NOW())
	   OR (media_item_id <> '' AND NOT EXISTS (SELECT 1 FROM media_items m WHERE m.id = notifications.media_item_id))`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

var _ notification.Repository = (*NotificationRepository)(nil)
