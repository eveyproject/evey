package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/music"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/mbid"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// mediaRequestAccessDefaultKey is the server_config key holding the global
// default (enabled/disabled) for users without an explicit override.
const mediaRequestAccessDefaultKey = "mediarequest.enabled_default"

// MediaRequestRepository persists media_requests (mediarequest.Repository)
// and the per-user access policy (mediarequest.Access) - the latter reads
// server_config for the global default and media_request_access for overrides.
type MediaRequestRepository struct {
	db *sql.DB
}

func NewMediaRequestRepository(db *sql.DB) *MediaRequestRepository {
	return &MediaRequestRepository{db: db}
}

func (r *MediaRequestRepository) Create(ctx context.Context, req *mediarequest.Request) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.Create")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", req.ID), attribute.String("profile.id", string(req.ProfileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	answeredBy := sql.NullString{String: string(req.AnsweredBy), Valid: req.AnsweredBy != ""}
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO media_requests (id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		req.ID, req.ProfileID, req.UserID, string(req.MediaType), req.Provider, req.ProviderID,
		req.Title, req.Year, req.PosterURL, string(req.Status), req.AdminNote, answeredBy,
		req.CreatedAt, req.UpdatedAt, req.AnsweredAt, req.Overview, req.ReleaseDate, req.Rating,
	)
	if err != nil {
		// The service checks for an existing open request before calling here,
		// but that check and this write are not atomic - two concurrent calls
		// (a double-click, a client retry) both pass it. The partial unique
		// index added in 000140 is what actually enforces the rule; translate
		// its violation into the domain error so the loser of the race gets the
		// same answer as someone who simply asked twice, rather than a 500.
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return mediarequest.ErrDuplicate
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *MediaRequestRepository) GetByID(ctx context.Context, id string) (*mediarequest.Request, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.GetByID")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	req, err := scanMediaRequestRow(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating,
		        COALESCE(automation_id, ''), automation_name, automation_status_code, automation_error, automation_sent_at, available_at, media_item_id
		 FROM media_requests WHERE id = $1`, id,
	))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, mediarequest.ErrNotFound
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return req, nil
}

func (r *MediaRequestRepository) Update(ctx context.Context, req *mediarequest.Request) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.Update")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", req.ID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	answeredBy := sql.NullString{String: string(req.AnsweredBy), Valid: req.AnsweredBy != ""}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE media_requests SET media_type=$1, provider=$2, provider_id=$3, title=$4, year=$5, poster_url=$6,
		 status=$7, admin_note=$8, answered_by=$9, updated_at=$10, answered_at=$11,
		 overview=$12, release_date=$13, rating=$14
		 WHERE id=$15`,
		string(req.MediaType), req.Provider, req.ProviderID, req.Title, req.Year, req.PosterURL,
		string(req.Status), req.AdminNote, answeredBy, req.UpdatedAt, req.AnsweredAt,
		req.Overview, req.ReleaseDate, req.Rating, req.ID,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	// An UPDATE that matched nothing is not a save. The caller reads a nil
	// here as "persisted" and goes on to publish RequestAnswered, so a row
	// deleted between its GetByID and this write would tell the requester
	// their request was approved while the decision was written nowhere.
	// Same RowsAffected discipline as every other mutation in this package.
	if n, _ := res.RowsAffected(); n == 0 {
		span.RecordError(mediarequest.ErrNotFound)
		span.SetStatus(codes.Error, mediarequest.ErrNotFound.Error())
		return mediarequest.ErrNotFound
	}
	return nil
}

func (r *MediaRequestRepository) Delete(ctx context.Context, id string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.Delete")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM media_requests WHERE id = $1`, id)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *MediaRequestRepository) ListByProfile(ctx context.Context, profileID string, limit, offset int) ([]*mediarequest.Request, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.ListByProfile")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", profileID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating,
		        COALESCE(automation_id, ''), automation_name, automation_status_code, automation_error, automation_sent_at, available_at, media_item_id
		 FROM media_requests WHERE profile_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`,
		profileID, limit, offset,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	result, err := scanMediaRequestRows(rows)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

func (r *MediaRequestRepository) ListAll(ctx context.Context, statuses []mediarequest.Status, limit, offset int) ([]*mediarequest.Request, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.ListAll")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	var rows *sql.Rows
	var err error
	if len(statuses) == 0 {
		rows, err = txFromCtx(ctx, r.db).QueryContext(ctx,
			`SELECT id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating,
		        COALESCE(automation_id, ''), automation_name, automation_status_code, automation_error, automation_sent_at, available_at, media_item_id
			 FROM media_requests ORDER BY created_at DESC, id DESC LIMIT $1 OFFSET $2`,
			limit, offset,
		)
	} else {
		statusStrs := make([]string, len(statuses))
		for i, s := range statuses {
			statusStrs[i] = string(s)
		}
		rows, err = txFromCtx(ctx, r.db).QueryContext(ctx,
			`SELECT id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating,
		        COALESCE(automation_id, ''), automation_name, automation_status_code, automation_error, automation_sent_at, available_at, media_item_id
			 FROM media_requests WHERE status = ANY($1) ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`,
			pq.Array(statusStrs), limit, offset,
		)
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	result, err := scanMediaRequestRows(rows)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

func (r *MediaRequestRepository) HasOpenRequest(ctx context.Context, profileID string, mediaType mediarequest.MediaType, providerID string) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.HasOpenRequest")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", profileID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	var exists bool
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM media_requests WHERE profile_id = $1 AND media_type = $2 AND provider_id = $3 AND status <> 'rejected')`,
		profileID, string(mediaType), providerID,
	).Scan(&exists)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	return exists, nil
}

// OpenByProviderIDs maps the provider ids that have an open request, whoever
// asked, to its status; approved wins when several profiles asked.
func (r *MediaRequestRepository) OpenByProviderIDs(ctx context.Context, mediaType mediarequest.MediaType, provider string, providerIDs []string) (map[string]mediarequest.Status, error) {
	out := map[string]mediarequest.Status{}
	if len(providerIDs) == 0 {
		return out, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.OpenByProviderIDs")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT provider_id, status FROM media_requests
		  WHERE media_type = $1 AND provider = $2 AND provider_id = ANY($3)
		    AND status IN ('pending', 'approved', 'later')`,
		string(mediaType), provider, pq.Array(providerIDs))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
		if out[id] != mediarequest.StatusApproved {
			out[id] = mediarequest.Status(status)
		}
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return out, nil
}

// CreateOrReopenApproved stores an approved request under a lock on its
// title. The unique index is per profile: without the lock two operators
// asking for one film at the same moment would both store it, and the
// automations would forward it twice.
func (r *MediaRequestRepository) CreateOrReopenApproved(ctx context.Context, req *mediarequest.Request) (*mediarequest.Request, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.CreateOrReopenApproved")
	defer span.End()
	span.SetAttributes(attribute.String("media_request.id", req.ID), attribute.String("profile.id", string(req.ProfileID)))
	// A free-text request names no title to lock or to find again.
	if req.ProviderID == "" {
		return req, r.Create(ctx, req)
	}
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	stored := req
	err := NewTxUnit(r.db).Do(ctx, func(ctx context.Context) error {
		ex := txFromCtx(ctx, r.db)
		if _, err := ex.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			"media_requests."+string(req.MediaType)+":"+req.Provider+":"+req.ProviderID); err != nil {
			return err
		}
		var open bool
		if err := ex.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM media_requests
			  WHERE media_type = $1 AND provider = $2 AND provider_id = $3
			    AND status IN ('pending', 'approved', 'later'))`,
			string(req.MediaType), req.Provider, req.ProviderID).Scan(&open); err != nil {
			return err
		}
		if open {
			return mediarequest.ErrDuplicate
		}
		// The row the unique index (000140) would refuse the insert for.
		own, err := scanMediaRequestRow(ex.QueryRowContext(ctx,
			`SELECT id, profile_id, user_id, media_type, provider, provider_id, title, year, poster_url, status, admin_note, answered_by, created_at, updated_at, answered_at, overview, release_date, rating,
			        COALESCE(automation_id, ''), automation_name, automation_status_code, automation_error, automation_sent_at, available_at, media_item_id
			   FROM media_requests
			  WHERE profile_id = $1 AND media_type = $2 AND provider_id = $3 AND status <> 'rejected'
			    FOR UPDATE`,
			req.ProfileID, string(req.MediaType), req.ProviderID))
		if errors.Is(err, sql.ErrNoRows) {
			return r.Create(ctx, req)
		}
		if err != nil {
			return err
		}
		if err := own.Reopen(req.AnsweredBy); err != nil {
			if errors.Is(err, mediarequest.ErrNotReopenable) {
				return mediarequest.ErrDuplicate
			}
			return err
		}
		if _, err := ex.ExecContext(ctx,
			`UPDATE media_requests SET status = $2, admin_note = $3, answered_by = $4, answered_at = $5, updated_at = $6,
			        available_at = NULL, media_item_id = ''
			  WHERE id = $1`,
			own.ID, string(own.Status), own.AdminNote, sql.NullString{String: string(own.AnsweredBy), Valid: own.AnsweredBy != ""},
			own.AnsweredAt, own.UpdatedAt); err != nil {
			return err
		}
		stored = own
		return nil
	})
	if err != nil {
		if !errors.Is(err, mediarequest.ErrDuplicate) {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		return nil, err
	}
	return stored, nil
}

func scanMediaRequestRow(row *sql.Row) (*mediarequest.Request, error) {
	req := &mediarequest.Request{}
	var mediaType, status string
	var answeredBy sql.NullString
	if err := row.Scan(
		&req.ID, &req.ProfileID, &req.UserID, &mediaType, &req.Provider, &req.ProviderID,
		&req.Title, &req.Year, &req.PosterURL, &status, &req.AdminNote, &answeredBy,
		&req.CreatedAt, &req.UpdatedAt, &req.AnsweredAt, &req.Overview, &req.ReleaseDate, &req.Rating,
		&req.AutomationID, &req.AutomationName, &req.AutomationStatusCode, &req.AutomationError, &req.AutomationSentAt,
		&req.AvailableAt, &req.MediaItemID,
	); err != nil {
		return nil, err
	}
	req.MediaType = mediarequest.MediaType(mediaType)
	req.Status = mediarequest.Status(status)
	if answeredBy.Valid {
		req.AnsweredBy = shared.ProfileID(answeredBy.String)
	}
	return req, nil
}

func scanMediaRequestRows(rows *sql.Rows) ([]*mediarequest.Request, error) {
	var result []*mediarequest.Request
	for rows.Next() {
		req := &mediarequest.Request{}
		var mediaType, status string
		var answeredBy sql.NullString
		if err := rows.Scan(
			&req.ID, &req.ProfileID, &req.UserID, &mediaType, &req.Provider, &req.ProviderID,
			&req.Title, &req.Year, &req.PosterURL, &status, &req.AdminNote, &answeredBy,
			&req.CreatedAt, &req.UpdatedAt, &req.AnsweredAt, &req.Overview, &req.ReleaseDate, &req.Rating,
			&req.AutomationID, &req.AutomationName, &req.AutomationStatusCode, &req.AutomationError, &req.AutomationSentAt,
			&req.AvailableAt, &req.MediaItemID,
		); err != nil {
			return nil, err
		}
		req.MediaType = mediarequest.MediaType(mediaType)
		req.Status = mediarequest.Status(status)
		if answeredBy.Valid {
			req.AnsweredBy = shared.ProfileID(answeredBy.String)
		}
		result = append(result, req)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

var _ mediarequest.Repository = (*MediaRequestRepository)(nil)

// SetOutcome records the automation a request was last sent to.
func (r *MediaRequestRepository) SetOutcome(ctx context.Context, requestID string, o mediarequest.Outcome) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.SetOutcome")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE media_requests SET automation_id = (SELECT id FROM automations WHERE id = $2), automation_name = $3,
		 automation_status_code = $4, automation_error = $5, automation_sent_at = $6
		 WHERE id = $1`,
		requestID, o.AutomationID, o.AutomationName, o.StatusCode, o.Error, o.SentAt)
	if err != nil {
		span.RecordError(err)
	}
	return err
}

// MarkAvailable moves an open request to available, once.
func (r *MediaRequestRepository) MarkAvailable(ctx context.Context, requestID, mediaItemID string, at time.Time) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.MarkAvailable")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE media_requests SET status = 'available', available_at = $3, media_item_id = $2, updated_at = $3
		 WHERE id = $1 AND status IN ('pending', 'approved', 'later')`,
		requestID, mediaItemID, at)
	if err != nil {
		span.RecordError(err)
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

var _ mediarequest.FollowUp = (*MediaRequestRepository)(nil)

// MediaRequestAccessRepository implements mediarequest.Access: a global
// default stored in server_config, overridable per user in
// media_request_access.
type MediaRequestAccessRepository struct {
	db *sql.DB
}

func NewMediaRequestAccessRepository(db *sql.DB) *MediaRequestAccessRepository {
	return &MediaRequestAccessRepository{db: db}
}

func (r *MediaRequestAccessRepository) GlobalDefault(ctx context.Context) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.GlobalDefault")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	value, found, err := configValue(ctx, txFromCtx(ctx, r.db), mediaRequestAccessDefaultKey)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	if !found {
		return true, nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	return enabled, nil
}

func (r *MediaRequestAccessRepository) SetGlobalDefault(ctx context.Context, enabled bool) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.SetGlobalDefault")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	err := putConfigValue(ctx, txFromCtx(ctx, r.db), mediaRequestAccessDefaultKey, strconv.FormatBool(enabled))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *MediaRequestAccessRepository) Override(ctx context.Context, userID string) (bool, bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.Override")
	defer span.End()
	span.SetAttributes(attribute.String("user.id", userID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	var enabled bool
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT enabled FROM media_request_access WHERE user_id = $1`, userID,
	).Scan(&enabled)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, false, nil
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, false, err
	}
	return enabled, true, nil
}

func (r *MediaRequestAccessRepository) SetOverride(ctx context.Context, userID string, enabled bool) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.SetOverride")
	defer span.End()
	span.SetAttributes(attribute.String("user.id", userID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO media_request_access (user_id, enabled, updated_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (user_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_at = NOW()`,
		userID, enabled,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *MediaRequestAccessRepository) ClearOverride(ctx context.Context, userID string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.ClearOverride")
	defer span.End()
	span.SetAttributes(attribute.String("user.id", userID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM media_request_access WHERE user_id = $1`, userID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *MediaRequestAccessRepository) ListOverrides(ctx context.Context) (map[string]bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request_access.ListOverrides")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT user_id, enabled FROM media_request_access`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]bool)
	for rows.Next() {
		var userID string
		var enabled bool
		if err := rows.Scan(&userID, &enabled); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
		result[userID] = enabled
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

var _ mediarequest.Access = (*MediaRequestAccessRepository)(nil)

// LibraryLookupRepository answers the media-request search's "do we already
// hold this?" question against the catalogue's provider ids.
type LibraryLookupRepository struct{ db *sql.DB }

func NewLibraryLookupRepository(db *sql.DB) *LibraryLookupRepository {
	return &LibraryLookupRepository{db: db}
}

// itemTypeForRequest maps the request vocabulary onto media_items.type. "tv"
// resolves to the SERIES row, never an episode: a request is for the show.
func itemTypeForRequest(mediaType string) (string, bool) {
	switch mediaType {
	case "movie":
		return "movie", true
	case "tv":
		return "series", true
	default:
		return "", false
	}
}

// FindByProviderIDs returns the subset of "<provider>:<id>" keys the server
// already holds, mapped to their media item id.
//
// Matching is on the provider id alone - never the title. A title match would
// flag remakes and same-name releases as already-held and silently block a
// legitimate request, which is exactly the kind of wrong answer that is worse
// than no answer.
func (r *LibraryLookupRepository) FindByProviderIDs(ctx context.Context, mediaType string, keys []string) (map[string]string, error) {
	if mediaType == "music" {
		return r.findReleaseGroups(ctx, keys)
	}
	itemType, ok := itemTypeForRequest(mediaType)
	if !ok || len(keys) == 0 {
		return nil, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.FindByProviderIDs")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	// One jsonb containment probe per key, matched by the jsonb_path_ops GIN
	// index (migration 000138). Sending them as an array keeps this a single
	// round trip whatever the result count.
	probes := make([]string, 0, len(keys))
	for _, k := range keys {
		provider, id, found := strings.Cut(k, ":")
		if !found || provider == "" || id == "" {
			continue
		}
		b, err := json.Marshal(map[string]string{provider: id})
		if err != nil {
			continue
		}
		probes = append(probes, string(b))
	}
	if len(probes) == 0 {
		return nil, nil
	}

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mc.provider_ids
		   FROM media_catalog mc
		   JOIN media_items mi ON mi.id = mc.media_item_id
		  WHERE mi.type = $1
		    AND mc.provider_ids @> ANY($2::jsonb[])`,
		itemType, pq.Array(probes))
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	defer rows.Close()

	wanted := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		wanted[k] = struct{}{}
	}
	out := make(map[string]string)
	for rows.Next() {
		var itemID string
		var raw []byte
		if err := rows.Scan(&itemID, &raw); err != nil {
			span.RecordError(err)
			return nil, err
		}
		var ids map[string]string
		if err := json.Unmarshal(raw, &ids); err != nil {
			continue
		}
		// A row can carry several provider ids; credit only the ones asked for,
		// so an unrelated id on the same item never flags a different candidate.
		for provider, id := range ids {
			k := provider + ":" + id
			if _, ok := wanted[k]; ok {
				out[k] = itemID
			}
		}
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		return nil, err
	}
	return out, nil
}

// findReleaseGroups answers a music lookup. A music request names a MusicBrainz
// release group, so only "musicbrainz:<id>" keys are matched, and only against
// the release group the tracks are tagged with: the release, recording and
// track ids of the same tags name other entities. A release group is held when
// one of its editions is complete (music.CompleteReleaseGroups); an album has
// no media item, so its value is "".
func (r *LibraryLookupRepository) findReleaseGroups(ctx context.Context, keys []string) (map[string]string, error) {
	var groups []string
	for _, k := range keys {
		provider, id, found := strings.Cut(k, ":")
		if found && provider == "musicbrainz" && mbid.Valid(id) {
			groups = append(groups, id)
		}
	}
	if len(groups) == 0 {
		return nil, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.media_request.FindReleaseGroups")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mt.mb_release_group_id, mt.mb_release_id, mt.album_folder,
		        mt.disk_number, mt.disk_total, mt.track_number, mt.track_total
		   FROM music_tracks mt
		   JOIN libraries l ON l.id = mt.library_id
		  WHERE l.type = 'music' AND mt.mb_release_group_id = ANY($1)`,
		pq.Array(groups))
	if err != nil {
		span.RecordError(err)
		return nil, err
	}
	defer rows.Close()
	var tracks []music.ReleaseTrack
	for rows.Next() {
		var t music.ReleaseTrack
		if err := rows.Scan(&t.ReleaseGroupID, &t.ReleaseID, &t.AlbumFolder,
			&t.DiscNumber, &t.DiscTotal, &t.TrackNumber, &t.TrackTotal); err != nil {
			span.RecordError(err)
			return nil, err
		}
		tracks = append(tracks, t)
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		return nil, err
	}
	out := map[string]string{}
	for g := range music.CompleteReleaseGroups(tracks) {
		out["musicbrainz:"+g] = ""
	}
	return out, nil
}
