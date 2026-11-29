package postgres

import (
	"context"
	"database/sql"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// PluginLanDestinationRepository keeps the LAN grant of each plugin
// (plugin_lan_destinations).
type PluginLanDestinationRepository struct {
	db *sql.DB
}

func NewPluginLanDestinationRepository(db *sql.DB) *PluginLanDestinationRepository {
	return &PluginLanDestinationRepository{db: db}
}

var _ plugin.LanDestinationRepository = (*PluginLanDestinationRepository)(nil)

func (r *PluginLanDestinationRepository) Get(ctx context.Context, pluginID string) (*plugin.LanDestination, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Get")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var (
		d         plugin.LanDestination
		grantedBy sql.NullString
	)
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, `
		SELECT plugin_id, scheme, host, port, pinned_ip, dynamic_dns, cert_sha256,
		       inject_mode, inject_name, inject_template, secret, granted_by, granted_at
		FROM plugin_lan_destinations WHERE plugin_id = $1
	`, pluginID).Scan(&d.PluginID, &d.Scheme, &d.Host, &d.Port, &d.PinnedIP, &d.DynamicDNS, &d.CertSHA256,
		&d.InjectMode, &d.InjectName, &d.InjectTemplate, &d.Secret, &grantedBy, &d.GrantedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, shared.ErrNotFound
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	d.GrantedBy = grantedBy.String
	return &d, nil
}

func (r *PluginLanDestinationRepository) Upsert(ctx context.Context, d *plugin.LanDestination) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Upsert")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", d.PluginID))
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
			(plugin_id, scheme, host, port, pinned_ip, dynamic_dns, cert_sha256,
			 inject_mode, inject_name, inject_template, secret, granted_by, granted_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (plugin_id) DO UPDATE SET
			scheme = EXCLUDED.scheme, host = EXCLUDED.host, port = EXCLUDED.port,
			pinned_ip = EXCLUDED.pinned_ip, dynamic_dns = EXCLUDED.dynamic_dns,
			cert_sha256 = EXCLUDED.cert_sha256, inject_mode = EXCLUDED.inject_mode,
			inject_name = EXCLUDED.inject_name, inject_template = EXCLUDED.inject_template,
			secret = EXCLUDED.secret,
			granted_by = EXCLUDED.granted_by, granted_at = EXCLUDED.granted_at
	`, d.PluginID, d.Scheme, d.Host, d.Port, d.PinnedIP, d.DynamicDNS, d.CertSHA256,
		d.InjectMode, d.InjectName, injectTemplate, d.Secret, grantedBy, d.GrantedAt)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *PluginLanDestinationRepository) Delete(ctx context.Context, pluginID string) (bool, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.Delete")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM plugin_lan_destinations WHERE plugin_id = $1`, pluginID)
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

// ListSecrets returns every grant's plugin id and stored key, for the boot
// sweep that encrypts them.
func (r *PluginLanDestinationRepository) ListSecrets(ctx context.Context) (map[string]string, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.ListSecrets")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT plugin_id, secret FROM plugin_lan_destinations`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, secret string
		if err := rows.Scan(&id, &secret); err != nil {
			return nil, err
		}
		out[id] = secret
	}
	return out, rows.Err()
}

// SetSecret replaces the stored key of a grant and nothing else.
func (r *PluginLanDestinationRepository) SetSecret(ctx context.Context, pluginID, secret string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin_lan_destination.SetSecret")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", pluginID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugin_lan_destinations SET secret = $2 WHERE plugin_id = $1`, pluginID, secret)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}
