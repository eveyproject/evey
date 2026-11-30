package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/eveyproject/evey/internal/domain/automation"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// AutomationRepository stores automations and their send history.
type AutomationRepository struct{ db *sql.DB }

func NewAutomationRepository(db *sql.DB) *AutomationRepository {
	return &AutomationRepository{db: db}
}

const automationColumns = `id, name, enabled, trigger_event, filter_media_type, filter_library_id, filter_user_id,
	action_kind, method, scheme, host, port, path_template, network, pinned_ip, dynamic_dns, cert_sha256,
	headers, body_template, inject_mode, inject_name, inject_template, secret, COALESCE(created_by, ''),
	created_at, updated_at`

func scanAutomation(sc interface{ Scan(...any) error }) (*automation.Automation, error) {
	a := &automation.Automation{}
	var headers []byte
	if err := sc.Scan(&a.ID, &a.Name, &a.Enabled, &a.Trigger, &a.Filter.MediaType, &a.Filter.LibraryID, &a.Filter.UserID,
		&a.Action, &a.Method, &a.Scheme, &a.Host, &a.Port, &a.PathTemplate, &a.Network, &a.PinnedIP, &a.DynamicDNS, &a.CertSHA256,
		&headers, &a.BodyTemplate, &a.InjectMode, &a.InjectName, &a.InjectTemplate, &a.Secret, &a.CreatedBy,
		&a.CreatedAt, &a.UpdatedAt); err != nil {
		return nil, err
	}
	a.Headers = map[string]string{}
	if len(headers) > 0 {
		if err := json.Unmarshal(headers, &a.Headers); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func (r *AutomationRepository) List(ctx context.Context) ([]*automation.Automation, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.automation.List")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT `+automationColumns+` FROM automations ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*automation.Automation{}
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *AutomationRepository) Get(ctx context.Context, id string) (*automation.Automation, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.automation.Get")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	a, err := scanAutomation(txFromCtx(ctx, r.db).QueryRowContext(ctx, `SELECT `+automationColumns+` FROM automations WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, automation.ErrNotFound
	}
	return a, err
}

func (r *AutomationRepository) Upsert(ctx context.Context, a *automation.Automation) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.automation.Upsert")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	headers, err := json.Marshal(a.Headers)
	if err != nil {
		return err
	}
	createdBy := sql.NullString{String: a.CreatedBy, Valid: a.CreatedBy != ""}
	_, err = txFromCtx(ctx, r.db).ExecContext(ctx, `
		INSERT INTO automations (id, name, enabled, trigger_event, filter_media_type, filter_library_id, filter_user_id,
			action_kind, method, scheme, host, port, path_template, network, pinned_ip, dynamic_dns, cert_sha256,
			headers, body_template, inject_mode, inject_name, inject_template, secret, created_by, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,
			(SELECT id FROM users WHERE id = $24),$25,$26)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, enabled = EXCLUDED.enabled,
			trigger_event = EXCLUDED.trigger_event, filter_media_type = EXCLUDED.filter_media_type,
			filter_library_id = EXCLUDED.filter_library_id, filter_user_id = EXCLUDED.filter_user_id,
			action_kind = EXCLUDED.action_kind, method = EXCLUDED.method, scheme = EXCLUDED.scheme,
			host = EXCLUDED.host, port = EXCLUDED.port, path_template = EXCLUDED.path_template,
			network = EXCLUDED.network, pinned_ip = EXCLUDED.pinned_ip, dynamic_dns = EXCLUDED.dynamic_dns,
			cert_sha256 = EXCLUDED.cert_sha256, headers = EXCLUDED.headers, body_template = EXCLUDED.body_template,
			inject_mode = EXCLUDED.inject_mode, inject_name = EXCLUDED.inject_name,
			inject_template = EXCLUDED.inject_template, secret = EXCLUDED.secret, updated_at = EXCLUDED.updated_at`,
		a.ID, a.Name, a.Enabled, a.Trigger, a.Filter.MediaType, a.Filter.LibraryID, a.Filter.UserID,
		a.Action, a.Method, a.Scheme, a.Host, a.Port, a.PathTemplate, a.Network, a.PinnedIP, a.DynamicDNS, a.CertSHA256,
		headers, a.BodyTemplate, a.InjectMode, a.InjectName, a.InjectTemplate, a.Secret, createdBy, a.CreatedAt, a.UpdatedAt)
	return err
}

func (r *AutomationRepository) SetEnabled(ctx context.Context, id string, enabled bool) error {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `UPDATE automations SET enabled = $2, updated_at = now() WHERE id = $1`, id, enabled)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return automation.ErrNotFound
	}
	return nil
}

func (r *AutomationRepository) Delete(ctx context.Context, id string) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM automations WHERE id = $1`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Create stores one outcome, replacing an earlier outcome of the same send;
// the automation's newest 500 are kept.
func (r *AutomationRepository) Create(ctx context.Context, d *automation.Delivery) error {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	db := txFromCtx(ctx, r.db)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO automation_deliveries (id, automation_id, event, request_id, test, status_code, error, outcome, attempts, sent_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10 WHERE EXISTS (SELECT 1 FROM automations WHERE id = $2)
		ON CONFLICT (id) DO UPDATE SET status_code = EXCLUDED.status_code, error = EXCLUDED.error,
			outcome = EXCLUDED.outcome, attempts = EXCLUDED.attempts, sent_at = EXCLUDED.sent_at`,
		d.ID, d.AutomationID, d.Event, d.RequestID, d.Test, d.StatusCode, d.Error, d.Outcome, d.Attempts, d.SentAt); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
		DELETE FROM automation_deliveries WHERE automation_id = $1 AND id NOT IN (
			SELECT id FROM automation_deliveries WHERE automation_id = $1 ORDER BY sent_at DESC LIMIT 500)`, d.AutomationID)
	return err
}

func (r *AutomationRepository) ListByAutomation(ctx context.Context, automationID string, limit int) ([]*automation.Delivery, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `
		SELECT d.id, d.automation_id, d.event, d.request_id, d.test, d.status_code, d.error, d.outcome, d.attempts, d.sent_at,
			q.id IS NOT NULL
		FROM automation_deliveries d
		LEFT JOIN automation_queue q ON q.id = d.id AND q.state = 'held'
		WHERE d.automation_id = $1 ORDER BY d.sent_at DESC LIMIT $2`, automationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*automation.Delivery{}
	for rows.Next() {
		d := &automation.Delivery{}
		if err := rows.Scan(&d.ID, &d.AutomationID, &d.Event, &d.RequestID, &d.Test, &d.StatusCode, &d.Error,
			&d.Outcome, &d.Attempts, &d.SentAt, &d.Resendable); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

var (
	_ automation.Repository         = (*AutomationRepository)(nil)
	_ automation.DeliveryRepository = (*AutomationRepository)(nil)
)
