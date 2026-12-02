package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// PluginLanDestinationRepository keeps the LAN grants of each plugin, one row
// per source (plugin_lan_destinations).
type PluginLanDestinationRepository struct {
	db *sql.DB
}

func NewPluginLanDestinationRepository(db *sql.DB) *PluginLanDestinationRepository {
	return &PluginLanDestinationRepository{db: db}
}

var _ plugin.LanDestinationRepository = (*PluginLanDestinationRepository)(nil)

const lanDestinationColumns = `plugin_id, id, label, server_kind, scheme, host, port, pinned_ip, dynamic_dns, cert_sha256,
		       inject_mode, inject_name, inject_template, secret, granted_by, granted_at, base_path`

func scanLanDestination(sc interface{ Scan(...any) error }) (*plugin.LanDestination, error) {
	var (
		d         plugin.LanDestination
		grantedBy sql.NullString
	)
	if err := sc.Scan(&d.PluginID, &d.SourceID, &d.Label, &d.ServerKind, &d.Scheme, &d.Host, &d.Port, &d.PinnedIP,
		&d.DynamicDNS, &d.CertSHA256, &d.InjectMode, &d.InjectName, &d.InjectTemplate, &d.Secret,
		&grantedBy, &d.GrantedAt, &d.BasePath); err != nil {
		return nil, err
	}
	d.GrantedBy = grantedBy.String
	return &d, nil
}

func (r *PluginLanDestinationRepository) List(ctx context.Context, pluginID string) ([]*plugin.LanDestination, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.List")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `
		SELECT `+lanDestinationColumns+`
		FROM plugin_lan_destinations WHERE plugin_id = $1
		ORDER BY lower(label), id
	`, pluginID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	out := []*plugin.LanDestination{}
	for rows.Next() {
		d, err := scanLanDestination(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *PluginLanDestinationRepository) Get(ctx context.Context, pluginID, sourceID string) (*plugin.LanDestination, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Get")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID), attribute.String("plugin.source_id", sourceID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	d, err := scanLanDestination(txFromCtx(ctx, r.db).QueryRowContext(ctx, `
		SELECT `+lanDestinationColumns+`
		FROM plugin_lan_destinations WHERE plugin_id = $1 AND id = $2
	`, pluginID, sourceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return d, nil
}

func (r *PluginLanDestinationRepository) Upsert(ctx context.Context, d *plugin.LanDestination) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Upsert")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", d.PluginID), attribute.String("plugin.source_id", d.SourceID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var grantedBy any
	if d.GrantedBy != "" {
		grantedBy = d.GrantedBy
	}
	injectTemplate := d.InjectTemplate
	if injectTemplate == "" {
		injectTemplate = plugin.LanInjectKeyPlaceholder
	}
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `
		INSERT INTO plugin_lan_destinations
			(plugin_id, id, label, server_kind, scheme, host, port, pinned_ip, dynamic_dns, cert_sha256,
			 inject_mode, inject_name, inject_template, secret, granted_by, granted_at, base_path)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		ON CONFLICT (plugin_id, id) DO UPDATE SET
			label = EXCLUDED.label, server_kind = EXCLUDED.server_kind,
			scheme = EXCLUDED.scheme, host = EXCLUDED.host, port = EXCLUDED.port, base_path = EXCLUDED.base_path,
			pinned_ip = EXCLUDED.pinned_ip, dynamic_dns = EXCLUDED.dynamic_dns,
			cert_sha256 = EXCLUDED.cert_sha256, inject_mode = EXCLUDED.inject_mode,
			inject_name = EXCLUDED.inject_name, inject_template = EXCLUDED.inject_template,
			secret = EXCLUDED.secret,
			granted_by = EXCLUDED.granted_by, granted_at = EXCLUDED.granted_at
	`, d.PluginID, d.SourceID, d.Label, d.ServerKind, d.Scheme, d.Host, d.Port, d.PinnedIP, d.DynamicDNS, d.CertSHA256,
		d.InjectMode, d.InjectName, injectTemplate, d.Secret, grantedBy, d.GrantedAt, d.BasePath)
	if err != nil {
		// Two admins adding the same label at once: the index decides.
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == "idx_plugin_lan_destinations_label" {
			return plugin.ErrLanLabelTaken
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *PluginLanDestinationRepository) Delete(ctx context.Context, pluginID, sourceID string) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Delete")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID), attribute.String("plugin.source_id", sourceID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`DELETE FROM plugin_lan_destinations WHERE plugin_id = $1 AND id = $2`, pluginID, sourceID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListSecrets returns every grant's plugin id, source id, label and stored
// key, for the boot sweep that encrypts them.
func (r *PluginLanDestinationRepository) ListSecrets(ctx context.Context) ([]plugin.LanStoredSecret, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.ListSecrets")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT plugin_id, id, label, secret FROM plugin_lan_destinations ORDER BY plugin_id, id`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	var out []plugin.LanStoredSecret
	for rows.Next() {
		var s plugin.LanStoredSecret
		if err := rows.Scan(&s.PluginID, &s.SourceID, &s.Label, &s.Secret); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetSecret replaces the stored key of a grant and nothing else.
func (r *PluginLanDestinationRepository) SetSecret(ctx context.Context, pluginID, sourceID, secret string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.SetSecret")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID), attribute.String("plugin.source_id", sourceID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugin_lan_destinations SET secret = $3 WHERE plugin_id = $1 AND id = $2`, pluginID, sourceID, secret)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}
