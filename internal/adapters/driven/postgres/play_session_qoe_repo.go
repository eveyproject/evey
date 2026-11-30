package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/playback"
	"github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// PlaySessionQoERepo reads a play session back with its quality (CMCD records
// joined by sid = play session id, player marks, recorded decision) and writes
// the decision and the marks.
type PlaySessionQoERepo struct {
	db *sql.DB
}

func NewPlaySessionQoERepo(db *sql.DB) *PlaySessionQoERepo {
	return &PlaySessionQoERepo{db: db}
}

var _ qoe.SessionReader = (*PlaySessionQoERepo)(nil)
var _ qoe.SessionRecorder = (*PlaySessionQoERepo)(nil)

// qoeMaxDecisions bounds the decisions one session keeps (the most recent).
const qoeMaxDecisions = 20

// qoeMaxMarks bounds the marks one session takes: past it, a player that
// stalls or fails in a loop adds nothing more (its first marks tell the
// story).
const qoeMaxMarks = 500

// RecordDecision appends the decision to the newest live session of (profile,
// media), unless it repeats the last one (a master asked again for the same
// playback, the time aside).
func (r *PlaySessionQoERepo) RecordDecision(ctx context.Context, profileID, mediaItemID string, d qoe.Decision) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.qoesession.RecordDecision")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	raw, err := json.Marshal(d)
	if err != nil {
		return false, fmt.Errorf("qoe session decision: %w", err)
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE play_sessions ps SET decisions = (
		     SELECT COALESCE(jsonb_agg(e ORDER BY i), '[]'::jsonb) FROM (
		         SELECT e, i, COUNT(*) OVER () AS n
		         FROM jsonb_array_elements(
		             CASE WHEN jsonb_typeof(ps.decisions) = 'array'
		                       AND jsonb_array_length(ps.decisions) > 0
		                       AND (ps.decisions -> -1) - 'at' = $3::jsonb - 'at'
		                  THEN ps.decisions
		                  ELSE COALESCE(CASE WHEN jsonb_typeof(ps.decisions) = 'array' THEN ps.decisions END, '[]'::jsonb) || jsonb_build_array($3::jsonb)
		             END) WITH ORDINALITY AS t(e, i)
		     ) x WHERE i > n - $4)
		 WHERE ps.id = (SELECT id FROM play_sessions
		                WHERE profile_id = $1 AND media_item_id = $2 AND ended_at IS NULL
		                ORDER BY started_at DESC LIMIT 1)`,
		profileID, mediaItemID, raw, qoeMaxDecisions)
	if err != nil {
		span.RecordError(err)
		return false, fmt.Errorf("qoe session decision: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RecordMark appends a mark when the session is the caller's own playback of
// that media, live or ended a few minutes ago (the last stall is reported as
// the player stops), and holds fewer than qoeMaxMarks marks: a player can
// only write onto its own session, and only so much.
func (r *PlaySessionQoERepo) RecordMark(ctx context.Context, profileID, mediaItemID, sessionID string, m qoe.Mark) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.qoesession.RecordMark")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO play_session_marks (session_id, kind, at, duration_ms, position_ms, code)
		 SELECT id, $4, $5, $6, $7, $8 FROM play_sessions
		 WHERE id = $1 AND profile_id = $2 AND media_item_id = $3
		   AND (ended_at IS NULL OR ended_at > NOW() - INTERVAL '5 minutes')
		   AND (SELECT COUNT(*) FROM play_session_marks WHERE session_id = $1) < $9`,
		sessionID, profileID, mediaItemID, string(m.Kind), m.At, m.DurationMs, m.PositionMs, m.Code, qoeMaxMarks)
	if err != nil {
		span.RecordError(err)
		return false, fmt.Errorf("qoe session mark: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// qoeVideoRow is the predicate of a video segment request: buffer, bitrate
// and rung figures are read from those only (a playlist or an init carries
// no rung, an audio segment another buffer).
const qoeVideoRow = `(e.segment_idx IS NOT NULL AND e.object_type IN ('v', 'av'))`

// qoeSessionSelect is one session with its aggregates; the caller appends the
// WHERE clause.
const qoeSessionSelect = `
SELECT ps.id, p.user_id, COALESCE(u.username, ''), ps.profile_id, p.name,
       ps.device_name, ps.device_type,
       ps.media_item_id, mi.title, mi.type,
       COALESCE(series.title, ''), COALESCE(season.index_number, 0), COALESCE(mi.index_number, 0),
       ps.started_at, ps.ended_at, COALESCE(ps.position_ms, 0), COALESCE(mf.duration_ms, 0),
       ps.play_method, ps.served, ps.decisions,
       COALESCE(q.samples, 0), COALESCE(q.starved, 0), q.first_at, q.last_at,
       q.buf_min, q.buf_avg, q.buf_max, q.enc_avg, q.enc_min, q.enc_max,
       q.mtp_avg, q.mtp_min, q.tb, COALESCE(q.switches, 0), COALESCE(q.device_class, ''),
       m.startup_ms, COALESCE(m.stalls, 0), COALESCE(m.stall_ms, 0), COALESCE(m.stall_max, 0),
       COALESCE(m.fatals, 0), COALESCE(m.fatal_code, '')
FROM play_sessions ps
JOIN profiles p ON p.id = ps.profile_id
LEFT JOIN users u ON u.id = p.user_id
JOIN media_items mi ON mi.id = ps.media_item_id
LEFT JOIN media_items season ON mi.parent_id = season.id AND mi.type = 'episode'
LEFT JOIN media_items series ON season.parent_id = series.id AND season.type = 'season'
LEFT JOIN LATERAL (SELECT duration_ms FROM media_files WHERE media_item_id = mi.id LIMIT 1) mf ON TRUE
LEFT JOIN LATERAL (
    SELECT COUNT(*) AS samples,
           COUNT(*) FILTER (WHERE x.buffer_starved) AS starved,
           MIN(x.ts) AS first_at, MAX(x.ts) AS last_at,
           MIN(x.buffer_length_ms) FILTER (WHERE x.vid) AS buf_min,
           ROUND(AVG(x.buffer_length_ms) FILTER (WHERE x.vid))::int AS buf_avg,
           MAX(x.buffer_length_ms) FILTER (WHERE x.vid) AS buf_max,
           ROUND(AVG(x.encoded_kbps) FILTER (WHERE x.vid))::int AS enc_avg,
           MIN(x.encoded_kbps) FILTER (WHERE x.vid) AS enc_min,
           MAX(x.encoded_kbps) FILTER (WHERE x.vid) AS enc_max,
           ROUND(AVG(x.measured_kbps))::int AS mtp_avg,
           MIN(x.measured_kbps) AS mtp_min,
           MAX(x.top_bitrate_kbps) AS tb,
           COUNT(*) FILTER (WHERE x.vid AND x.prev_variant IS NOT NULL AND x.prev_variant <> x.variant_idx) AS switches,
           MODE() WITHIN GROUP (ORDER BY x.device_class) AS device_class
    FROM (
        SELECT e.*, ` + qoeVideoRow + ` AS vid,
               LAG(e.variant_idx) OVER (PARTITION BY ` + qoeVideoRow + ` ORDER BY e.ts, e.id) AS prev_variant
        FROM playback_qoe_events e
        WHERE e.session_id = ps.id
    ) x
) q ON TRUE
LEFT JOIN LATERAL (
    SELECT (ARRAY_AGG(duration_ms ORDER BY at) FILTER (WHERE kind = 'startup'))[1] AS startup_ms,
           COUNT(*) FILTER (WHERE kind = 'stall') AS stalls,
           SUM(duration_ms) FILTER (WHERE kind = 'stall') AS stall_ms,
           MAX(duration_ms) FILTER (WHERE kind = 'stall') AS stall_max,
           COUNT(*) FILTER (WHERE kind = 'fatal') AS fatals,
           (ARRAY_AGG(code ORDER BY at DESC, id DESC) FILTER (WHERE kind = 'fatal'))[1] AS fatal_code
    FROM play_session_marks WHERE session_id = ps.id
) m ON TRUE
`

// qoeMaxListLimit bounds one page of the recent-sessions list.
const qoeMaxListLimit = 200

// ListSessions returns the sessions started since f.Since, newest first.
func (r *PlaySessionQoERepo) ListSessions(ctx context.Context, f qoe.ListFilter) ([]qoe.Summary, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.qoesession.ListSessions")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = 50
	case limit > qoeMaxListLimit:
		limit = qoeMaxListLimit
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		qoeSessionSelect+`WHERE ps.started_at >= $1 AND ($3 = '' OR p.user_id = $3)
		 ORDER BY ps.started_at DESC LIMIT $2`,
		f.Since, limit, f.UserID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("qoe sessions: %w", err)
	}
	defer rows.Close()
	out := []qoe.Summary{}
	for rows.Next() {
		s, err := scanQoESummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetSession returns one session with its marks, its rung changes and its
// most recent maxSamples CMCD records; nil, nil when the id is unknown.
func (r *PlaySessionQoERepo) GetSession(ctx context.Context, sessionID string, maxSamples int) (*qoe.Detail, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.qoesession.GetSession")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	db := txFromCtx(ctx, r.db)

	rows, err := db.QueryContext(ctx, qoeSessionSelect+`WHERE ps.id = $1`, sessionID)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("qoe session: %w", err)
	}
	sum, err := func() (*qoe.Summary, error) {
		defer rows.Close()
		var found *qoe.Summary
		for rows.Next() {
			s, scanErr := scanQoESummary(rows)
			if scanErr != nil {
				return nil, scanErr
			}
			found = &s
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			return nil, fmt.Errorf("qoe session: %w", rowsErr)
		}
		return found, nil
	}()
	if err != nil {
		return nil, err
	}
	if sum == nil {
		return nil, nil
	}
	d := &qoe.Detail{Summary: *sum, Marks: []qoe.Mark{}, QualityChanges: []qoe.QualityChange{}, Samples: []qoe.Sample{}}
	if err := r.loadMarks(ctx, db, sessionID, d); err != nil {
		return nil, err
	}
	if err := r.loadQualityChanges(ctx, db, sessionID, d); err != nil {
		return nil, err
	}
	if err := r.loadSamples(ctx, db, sessionID, maxSamples, d); err != nil {
		return nil, err
	}
	return d, nil
}

func (r *PlaySessionQoERepo) loadMarks(ctx context.Context, db dbExecutor, sessionID string, d *qoe.Detail) error {
	rows, err := db.QueryContext(ctx,
		`SELECT kind, at, duration_ms, position_ms, code FROM play_session_marks
		 WHERE session_id = $1 ORDER BY at, id LIMIT 1000`, sessionID)
	if err != nil {
		return fmt.Errorf("qoe session marks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m qoe.Mark
		var kind string
		if err := rows.Scan(&kind, &m.At, &m.DurationMs, &m.PositionMs, &m.Code); err != nil {
			return fmt.Errorf("qoe session marks scan: %w", err)
		}
		m.Kind = qoe.MarkKind(kind)
		d.Marks = append(d.Marks, m)
	}
	return rows.Err()
}

func (r *PlaySessionQoERepo) loadQualityChanges(ctx context.Context, db dbExecutor, sessionID string, d *qoe.Detail) error {
	rows, err := db.QueryContext(ctx,
		`SELECT ts, prev_variant, variant_idx, encoded_kbps FROM (
		     SELECT e.ts, e.id, e.variant_idx, e.encoded_kbps,
		            LAG(e.variant_idx) OVER (ORDER BY e.ts, e.id) AS prev_variant
		     FROM playback_qoe_events e
		     WHERE e.session_id = $1 AND `+qoeVideoRow+`
		 ) x
		 WHERE prev_variant IS NOT NULL AND prev_variant <> variant_idx
		 ORDER BY ts, id LIMIT 1000`, sessionID)
	if err != nil {
		return fmt.Errorf("qoe session quality changes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c qoe.QualityChange
		var enc sql.NullInt64
		if err := rows.Scan(&c.At, &c.FromVariant, &c.ToVariant, &enc); err != nil {
			return fmt.Errorf("qoe session quality changes scan: %w", err)
		}
		c.EncodedKbps = intPtrOf(enc)
		d.QualityChanges = append(d.QualityChanges, c)
	}
	return rows.Err()
}

func (r *PlaySessionQoERepo) loadSamples(ctx context.Context, db dbExecutor, sessionID string, maxSamples int, d *qoe.Detail) error {
	if maxSamples <= 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx,
		`SELECT ts, COALESCE(object_type, ''), variant_idx, segment_idx, buffer_length_ms,
		        encoded_kbps, measured_kbps, top_bitrate_kbps, buffer_starved, startup
		 FROM (SELECT * FROM playback_qoe_events WHERE session_id = $1
		       ORDER BY ts DESC, id DESC LIMIT $2) e
		 ORDER BY ts, id`, sessionID, maxSamples+1)
	if err != nil {
		return fmt.Errorf("qoe session samples: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var s qoe.Sample
		var variant, segment, buf, enc, mtp, tb sql.NullInt64
		if err := rows.Scan(&s.At, &s.ObjectType, &variant, &segment, &buf, &enc, &mtp, &tb, &s.Starved, &s.Startup); err != nil {
			return fmt.Errorf("qoe session samples scan: %w", err)
		}
		s.Variant, s.Segment, s.BufferMs = intPtrOf(variant), intPtrOf(segment), intPtrOf(buf)
		s.EncodedKbps, s.MeasuredKbps, s.TopKbps = intPtrOf(enc), intPtrOf(mtp), intPtrOf(tb)
		d.Samples = append(d.Samples, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// One more than asked was read: its presence says the list was cut. The
	// oldest goes, the most recent stay.
	if len(d.Samples) > maxSamples {
		d.Samples = d.Samples[1:]
		d.SamplesTruncated = true
	}
	return nil
}

func scanQoESummary(rows *sql.Rows) (qoe.Summary, error) {
	var (
		s                                  qoe.Summary
		ses                                = &s.Session
		st                                 = &s.Stats
		ended                              sql.NullTime
		servedRaw, decisionRaw             []byte
		firstAt, lastAt                    sql.NullTime
		bufMin, bufAvg, bufMax             sql.NullInt64
		encAvg, encMin, encMax             sql.NullInt64
		mtpAvg, mtpMin, tb                 sql.NullInt64
		startup                            sql.NullInt64
		seasonNum, episodeNum              int
		seriesTitle, mediaType, mediaTitle string
	)
	if err := rows.Scan(
		&ses.ID, &ses.UserID, &ses.Username, &ses.ProfileID, &ses.ProfileName,
		&ses.DeviceName, &ses.DeviceType,
		&ses.MediaItemID, &mediaTitle, &mediaType,
		&seriesTitle, &seasonNum, &episodeNum,
		&ses.StartedAt, &ended, &ses.PositionMs, &ses.DurationMs,
		&ses.PlayMethod, &servedRaw, &decisionRaw,
		&st.Samples, &st.StarvedSamples, &firstAt, &lastAt,
		&bufMin, &bufAvg, &bufMax, &encAvg, &encMin, &encMax,
		&mtpAvg, &mtpMin, &tb, &st.QualityChanges, &ses.DeviceClass,
		&startup, &st.Stalls, &st.StallTotalMs, &st.StallLongestMs,
		&st.Fatals, &st.FatalCode,
	); err != nil {
		return s, fmt.Errorf("qoe session scan: %w", err)
	}
	ses.MediaTitle, ses.MediaType = mediaTitle, mediaType
	if mediaType == string(library.Episode) {
		ses.SeriesTitle, ses.SeasonNumber, ses.EpisodeNumber = seriesTitle, seasonNum, episodeNum
	}
	if ended.Valid {
		ses.EndedAt = &ended.Time
	}
	ses.Served = qoeServed(scanServed(ses.ID, servedRaw))
	if len(decisionRaw) > 0 {
		if err := json.Unmarshal(decisionRaw, &ses.Decisions); err != nil {
			slog.Warn("invalid decisions in play_sessions row", slog.String("sessionID", ses.ID), slog.Any("err", err))
			ses.Decisions = nil
		}
	}
	if firstAt.Valid {
		st.FirstSampleAt = &firstAt.Time
	}
	if lastAt.Valid {
		st.LastSampleAt = &lastAt.Time
	}
	st.BufferMinMs, st.BufferAvgMs, st.BufferMaxMs = intPtrOf(bufMin), intPtrOf(bufAvg), intPtrOf(bufMax)
	st.EncodedAvgKbps, st.EncodedMinKbps, st.EncodedMaxKbps = intPtrOf(encAvg), intPtrOf(encMin), intPtrOf(encMax)
	st.MeasuredAvgKbps, st.MeasuredMinKbps, st.TopKbps = intPtrOf(mtpAvg), intPtrOf(mtpMin), intPtrOf(tb)
	if startup.Valid {
		v := startup.Int64
		st.StartupMs = &v
	}
	return s, nil
}

func intPtrOf(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

// qoeServed hands the playback context's served legs to the qoe context,
// which keeps its own copy of the type (ADR-0001: no cross-context import).
func qoeServed(s playback.Served) qoe.Served {
	return qoe.Served{
		Video: (*qoe.ServedLeg)(s.Video),
		Audio: (*qoe.ServedLeg)(s.Audio),
	}
}
