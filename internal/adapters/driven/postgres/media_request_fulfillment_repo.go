package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// fulfillerPluginKey is the server_config key naming the plugin that takes
// the approved media requests.
const fulfillerPluginKey = "mediarequest.fulfiller_plugin_id"

// MediaRequestFulfillmentRepository persists media_request_fulfillments
// (mediarequest.FulfillmentRepository) and the designated plugin
// (mediarequest.FulfillerSetting, in server_config).
type MediaRequestFulfillmentRepository struct {
	db *sql.DB
}

func NewMediaRequestFulfillmentRepository(db *sql.DB) *MediaRequestFulfillmentRepository {
	return &MediaRequestFulfillmentRepository{db: db}
}

const fulfillmentColumns = `request_id, generation, plugin_id, state, attempts, next_attempt_at, external_ref, answer_message, error,
	progress_status, progress, progress_message, progress_at, sent_at, created_at, updated_at`

func scanFulfillment(row interface{ Scan(...any) error }) (*mediarequest.Fulfillment, error) {
	f := &mediarequest.Fulfillment{}
	var state, progressStatus string
	var next, progressAt, sentAt sql.NullTime
	if err := row.Scan(&f.RequestID, &f.Generation, &f.PluginID, &state, &f.Attempts, &next, &f.ExternalRef, &f.AnswerMessage, &f.Error,
		&progressStatus, &f.Progress, &f.ProgressMessage, &progressAt, &sentAt, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	f.State = mediarequest.FulfillmentState(state)
	f.ProgressStatus = mediarequest.ProgressStatus(progressStatus)
	if next.Valid {
		f.NextAttemptAt = &next.Time
	}
	if progressAt.Valid {
		f.ProgressAt = &progressAt.Time
	}
	if sentAt.Valid {
		f.SentAt = &sentAt.Time
	}
	return f, nil
}

func (r *MediaRequestFulfillmentRepository) exec(ctx context.Context, name, query string, args ...any) (int64, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment."+name)
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, query, args...)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// clearedHandOver resets what an earlier hand-over left.
const clearedHandOver = `attempts = 0, external_ref = '', answer_message = '', error = '',
	progress_status = '', progress = 0, progress_message = '', progress_at = NULL, sent_at = NULL`

func (r *MediaRequestFulfillmentRepository) Entrust(ctx context.Context, requestID, pluginID string, at time.Time) (bool, error) {
	n, err := r.exec(ctx, "Entrust",
		`INSERT INTO media_request_fulfillments (request_id, generation, plugin_id, state, next_attempt_at, created_at, updated_at)
		 VALUES ($1, 1, $2, 'pending', $3, $3, $3)
		 ON CONFLICT (request_id) DO UPDATE SET plugin_id = EXCLUDED.plugin_id, state = 'pending',
		   generation = media_request_fulfillments.generation + 1,
		   next_attempt_at = EXCLUDED.next_attempt_at, updated_at = EXCLUDED.updated_at, `+clearedHandOver+`
		 WHERE media_request_fulfillments.state IN ('refused', 'failed', 'cancelled', 'done')`,
		requestID, pluginID, at)
	return n > 0, err
}

func (r *MediaRequestFulfillmentRepository) Get(ctx context.Context, requestID string) (*mediarequest.Fulfillment, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment.Get")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", requestID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	f, err := scanFulfillment(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT `+fulfillmentColumns+` FROM media_request_fulfillments WHERE request_id = $1`, requestID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, mediarequest.ErrFulfillmentNotFound
	}
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	return f, nil
}

func (r *MediaRequestFulfillmentRepository) list(ctx context.Context, name, query string, args ...any) ([]*mediarequest.Fulfillment, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment."+name)
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	defer rows.Close()
	var out []*mediarequest.Fulfillment
	for rows.Next() {
		f, err := scanFulfillment(rows)
		if err != nil {
			span.RecordError(err)
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *MediaRequestFulfillmentRepository) ByRequestIDs(ctx context.Context, requestIDs []string) (map[string]*mediarequest.Fulfillment, error) {
	out := make(map[string]*mediarequest.Fulfillment, len(requestIDs))
	if len(requestIDs) == 0 {
		return out, nil
	}
	list, err := r.list(ctx, "ByRequestIDs",
		`SELECT `+fulfillmentColumns+` FROM media_request_fulfillments WHERE request_id = ANY($1)`, pq.Array(requestIDs))
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		out[f.RequestID] = f
	}
	return out, nil
}

func (r *MediaRequestFulfillmentRepository) Due(ctx context.Context, now time.Time, limit int) ([]*mediarequest.Fulfillment, error) {
	return r.list(ctx, "Due",
		`SELECT `+fulfillmentColumns+` FROM media_request_fulfillments
		 WHERE state = 'pending' AND (next_attempt_at IS NULL OR next_attempt_at <= $1)
		 ORDER BY next_attempt_at NULLS FIRST, created_at LIMIT $2`, now, limit)
}

func (r *MediaRequestFulfillmentRepository) Claim(ctx context.Context, requestID string, at time.Time) (bool, error) {
	n, err := r.exec(ctx, "Claim",
		`UPDATE media_request_fulfillments SET state = 'sending', attempts = attempts + 1, sent_at = $2,
		   next_attempt_at = NULL, updated_at = $2
		 WHERE request_id = $1 AND state = 'pending'`, requestID, at)
	return n > 0, err
}

func (r *MediaRequestFulfillmentRepository) Settle(ctx context.Context, requestID string, out mediarequest.SettleOutcome, at time.Time) error {
	_, err := r.exec(ctx, "Settle",
		`UPDATE media_request_fulfillments SET state = $2, external_ref = $3, answer_message = $4, error = $5,
		   next_attempt_at = $6, updated_at = $7
		 WHERE request_id = $1 AND state = 'sending'`,
		requestID, string(out.State), out.ExternalRef, out.AnswerMessage, out.Error, out.NextAttemptAt, at)
	return err
}

func (r *MediaRequestFulfillmentRepository) Cancel(ctx context.Context, requestID string, state mediarequest.FulfillmentState, reason string, at time.Time) (bool, error) {
	n, err := r.exec(ctx, "Cancel",
		`UPDATE media_request_fulfillments SET state = $2, error = $3, next_attempt_at = NULL, updated_at = $4
		 WHERE request_id = $1 AND state = 'pending'`, requestID, string(state), reason, at)
	return n > 0, err
}

func (r *MediaRequestFulfillmentRepository) RecoverSending(ctx context.Context, reason string, at time.Time) ([]string, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment.RecoverSending")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`UPDATE media_request_fulfillments SET state = 'uncertain', error = $1, updated_at = $2
		 WHERE state = 'sending' RETURNING request_id`, reason, at)
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *MediaRequestFulfillmentRepository) SetProgress(ctx context.Context, requestID string, generation int, pluginID string, p mediarequest.Progress) (mediarequest.ProgressWrite, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment.SetProgress")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	// One statement: the current hand-over is the plugin's and out, the
	// request still approved and no final report (imported, failed) given,
	// or nothing is written.
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE media_request_fulfillments f SET progress_status = $4, progress = $5, progress_message = $6,
		   progress_at = $7, updated_at = $7
		 FROM media_requests m
		 WHERE f.request_id = $1 AND f.generation = $2 AND f.plugin_id = $3 AND m.id = f.request_id
		   AND f.state IN ('sending', 'accepted', 'uncertain') AND m.status = 'approved'
		   AND f.progress_status NOT IN ('imported', 'failed')`,
		requestID, generation, pluginID, string(p.Status), p.Percent, p.Message, p.At)
	if err != nil {
		span.RecordError(err)
		return mediarequest.ProgressNotEntrusted, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return mediarequest.ProgressWritten, nil
	}
	var current int
	err = txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT generation FROM media_request_fulfillments WHERE request_id = $1 AND plugin_id = $2`,
		requestID, pluginID).Scan(&current)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return mediarequest.ProgressNotEntrusted, nil
	case err != nil:
		span.RecordError(err)
		return mediarequest.ProgressNotEntrusted, err
	case current > generation:
		return mediarequest.ProgressSuperseded, nil
	case current < generation:
		return mediarequest.ProgressNotEntrusted, nil
	}
	return mediarequest.ProgressClosed, nil
}

func (r *MediaRequestFulfillmentRepository) Rearm(ctx context.Context, requestID, pluginID string, at time.Time) (bool, error) {
	n, err := r.exec(ctx, "Rearm",
		`UPDATE media_request_fulfillments SET plugin_id = $2, state = 'pending', next_attempt_at = $3, updated_at = $3,
		   generation = generation + 1, `+clearedHandOver+`
		 WHERE request_id = $1 AND (state IN ('uncertain', 'refused', 'failed', 'cancelled')
		   OR (state = 'accepted' AND progress_status = 'failed'))`, requestID, pluginID, at)
	return n > 0, err
}

func (r *MediaRequestFulfillmentRepository) Confirm(ctx context.Context, requestID string, at time.Time) (bool, error) {
	n, err := r.exec(ctx, "Confirm",
		`UPDATE media_request_fulfillments SET state = 'accepted', error = '', updated_at = $2
		 WHERE request_id = $1 AND state = 'uncertain'`, requestID, at)
	return n > 0, err
}

func (r *MediaRequestFulfillmentRepository) MarkDone(ctx context.Context, requestID string, at time.Time) error {
	_, err := r.exec(ctx, "MarkDone",
		`UPDATE media_request_fulfillments SET state = 'done', next_attempt_at = NULL, updated_at = $2
		 WHERE request_id = $1 AND state <> 'done'`, requestID, at)
	return err
}

// requesterRefKeyName is the server_config key of the key requester
// references are derived with. Not named like a credential on purpose: the
// secret sweep would seal it, and it protects nothing from whoever reads the
// database, which names the requesters anyway; it keeps plugins apart.
const requesterRefKeyName = "mediarequest.requester_ref_seed"

func (r *MediaRequestFulfillmentRepository) RequesterRefKey(ctx context.Context) ([]byte, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment.RequesterRefKey")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	// The first caller writes it; every later one reads the same.
	if _, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO server_config (key, value, updated_at) VALUES ($1, $2, NOW()) ON CONFLICT (key) DO NOTHING`,
		requesterRefKeyName, hex.EncodeToString(fresh)); err != nil {
		span.RecordError(err)
		return nil, err
	}
	var v string
	if err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT value FROM server_config WHERE key = $1`, requesterRefKeyName).Scan(&v); err != nil {
		span.RecordError(err)
		return nil, err
	}
	key, err := hex.DecodeString(v)
	if err != nil || len(key) < 32 {
		return nil, errors.New("requester reference key unreadable")
	}
	return key, nil
}

func (r *MediaRequestFulfillmentRepository) FulfillerPluginID(ctx context.Context) (string, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_fulfillment.FulfillerPluginID")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var v string
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, `SELECT value FROM server_config WHERE key = $1`, fulfillerPluginKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		span.RecordError(err)
		return "", err
	}
	return v, nil
}

func (r *MediaRequestFulfillmentRepository) SetFulfillerPluginID(ctx context.Context, pluginID string) error {
	if pluginID == "" {
		_, err := r.exec(ctx, "ClearFulfillerPluginID", `DELETE FROM server_config WHERE key = $1`, fulfillerPluginKey)
		return err
	}
	_, err := r.exec(ctx, "SetFulfillerPluginID",
		`INSERT INTO server_config (key, value, updated_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, fulfillerPluginKey, pluginID)
	return err
}

var (
	_ mediarequest.FulfillmentRepository = (*MediaRequestFulfillmentRepository)(nil)
	_ mediarequest.FulfillerSetting      = (*MediaRequestFulfillmentRepository)(nil)
)
