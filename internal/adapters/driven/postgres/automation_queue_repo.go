package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/eveyproject/evey/internal/domain/automation"
)

// AutomationQueue is the durable send queue of the automations.
type AutomationQueue struct{ db *sql.DB }

func NewAutomationQueue(db *sql.DB) *AutomationQueue { return &AutomationQueue{db: db} }

const queueColumns = `id, automation_id, event, request_id, payload, vars, state, attempts, next_attempt_at, created_at`

func scanQueued(rows *sql.Rows) ([]*automation.QueuedSend, error) {
	defer rows.Close()
	out := []*automation.QueuedSend{}
	for rows.Next() {
		q := &automation.QueuedSend{}
		var vars string
		if err := rows.Scan(&q.ID, &q.AutomationID, &q.Event, &q.RequestID, &q.Payload, &vars, &q.State,
			&q.Attempts, &q.NextAttemptAt, &q.CreatedAt); err != nil {
			return nil, err
		}
		q.Vars = automation.Vars{}
		if err := json.Unmarshal([]byte(vars), &q.Vars); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// Enqueue adds a pending send unless the queue already holds max of them.
func (r *AutomationQueue) Enqueue(ctx context.Context, q *automation.QueuedSend, maxRows int) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	vars, err := json.Marshal(q.Vars)
	if err != nil {
		return false, err
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		INSERT INTO automation_queue (id, automation_id, event, request_id, payload, vars, state, attempts, next_attempt_at, created_at, updated_at)
		SELECT $1, $2, $3, $4, $5, $6, 'pending', 0, $7, $8, $8
		WHERE (SELECT count(*) FROM automation_queue) < $9
		ON CONFLICT (id) DO NOTHING`,
		q.ID, q.AutomationID, q.Event, q.RequestID, q.Payload, string(vars), q.NextAttemptAt, q.CreatedAt, maxRows)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// Claim moves up to limit due pending sends to sending, oldest first.
func (r *AutomationQueue) Claim(ctx context.Context, now time.Time, limit int) ([]*automation.QueuedSend, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `
		UPDATE automation_queue SET state = 'sending', updated_at = $1
		WHERE id IN (SELECT id FROM automation_queue WHERE state = 'pending' AND next_attempt_at <= $1
			ORDER BY next_attempt_at, created_at LIMIT $2 FOR UPDATE SKIP LOCKED)
		RETURNING `+queueColumns, now, limit)
	if err != nil {
		return nil, err
	}
	return scanQueued(rows)
}

func (r *AutomationQueue) SetState(ctx context.Context, id, state string, attempts int, next time.Time) error {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		UPDATE automation_queue SET state = $2, attempts = $3, next_attempt_at = $4, updated_at = now() WHERE id = $1`,
		id, state, attempts, next)
	return err
}

// Next is when the earliest pending send is due.
func (r *AutomationQueue) Next(ctx context.Context) (time.Time, bool, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var next sql.NullTime
	if err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT min(next_attempt_at) FROM automation_queue WHERE state = 'pending'`).Scan(&next); err != nil {
		return time.Time{}, false, err
	}
	return next.Time, next.Valid, nil
}

// MarkSent records that a connection was established for the claimed send.
func (r *AutomationQueue) MarkSent(ctx context.Context, id string) error {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		UPDATE automation_queue SET state = 'sent', updated_at = now() WHERE id = $1 AND state IN ('sending', 'sent')`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return automation.ErrNotFound
	}
	return nil
}

func (r *AutomationQueue) Delete(ctx context.Context, id string) error {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM automation_queue WHERE id = $1`, id)
	return err
}

// Requeue moves a held send of the automation back to pending, due now.
func (r *AutomationQueue) Requeue(ctx context.Context, automationID, id string, now time.Time) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		UPDATE automation_queue SET state = 'pending', attempts = 0, next_attempt_at = $3, updated_at = $3
		WHERE id = $1 AND automation_id = $2 AND state = 'held'`, id, automationID, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// Recover runs at start: a send claimed but never connected goes back to
// pending; the ones a connection was made for are returned as they are.
func (r *AutomationQueue) Recover(ctx context.Context) ([]*automation.QueuedSend, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	db := txFromCtx(ctx, r.db)
	if _, err := db.ExecContext(ctx, `UPDATE automation_queue SET state = 'pending', updated_at = now() WHERE state = 'sending'`); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT `+queueColumns+` FROM automation_queue WHERE state = 'sent' ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return scanQueued(rows)
}

// Prune drops the held sends last changed before heldBefore, the pending
// ones created and last changed before pendingBefore, and the connected ones
// nothing settled since pendingBefore, which it returns: a send the
// administrator resent is not dropped for its age.
func (r *AutomationQueue) Prune(ctx context.Context, heldBefore, pendingBefore time.Time) ([]*automation.QueuedSend, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	db := txFromCtx(ctx, r.db)
	if _, err := db.ExecContext(ctx, `DELETE FROM automation_queue WHERE state = 'held' AND updated_at < $1`, heldBefore); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		DELETE FROM automation_queue WHERE (state = 'pending' AND created_at < $1 AND updated_at < $1)
			OR (state = 'sent' AND updated_at < $1) RETURNING `+queueColumns, pendingBefore)
	if err != nil {
		return nil, err
	}
	return scanQueued(rows)
}

var _ automation.Queue = (*AutomationQueue)(nil)
