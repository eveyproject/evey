package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

const pluginColumns = `id, name, version, description, author, language, entrypoint, install_dir,
	 capabilities, permissions, config_schema, config, enabled, status, error_message, installed_at, updated_at, source_hash, analysis_report, signature, kind, frontend, external_fetch, web_root, publisher_key_fingerprint, publisher_key_pem, display_name, update_source, update_source_id, auto_update, update_state, lan_routes, sdui, preferred_ui, ui_mode`

type PluginRepository struct {
	db *sql.DB
}

func NewPluginRepository(db *sql.DB) *PluginRepository {
	return &PluginRepository{db: db}
}

func (r *PluginRepository) Create(ctx context.Context, p *plugin.Plugin) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.Create")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", p.ID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	capJSON, err := json.Marshal(p.Capabilities)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	permJSON, err := json.Marshal(p.Permissions)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	schemaJSON, err := json.Marshal(p.ConfigSchema)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	configJSON, err := json.Marshal(p.Config)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	var reportJSON []byte
	if p.AnalysisReport != nil {
		reportJSON, err = json.Marshal(p.AnalysisReport)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var sigJSON []byte
	if p.Signature != nil {
		sigJSON, err = json.Marshal(p.Signature)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var frontendJSON []byte
	if len(p.Frontend) > 0 {
		frontendJSON, err = json.Marshal(p.Frontend)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var extFetchJSON []byte
	if len(p.ExternalFetch) > 0 {
		extFetchJSON, err = json.Marshal(p.ExternalFetch)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	displayJSON, err := marshalDisplayName(p.DisplayName)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	updateStateJSON, err := json.Marshal(p.UpdateState)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	lanRoutesJSON, err := marshalLanRoutes(p.LanRoutes)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	sduiJSON, err := marshalSdui(p.Sdui)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	kind := p.Kind
	if kind == "" {
		kind = plugin.KindPlugin
	}
	_, err = txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO plugins (`+pluginColumns+`)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35)`,
		p.ID, p.Name, p.Version, p.Description, p.Author, p.Language, p.Entrypoint, p.InstallDir,
		capJSON, permJSON, schemaJSON, configJSON,
		p.Enabled, p.Status, p.ErrorMessage, p.InstalledAt, p.UpdatedAt, p.SourceHash, reportJSON, sigJSON,
		string(kind), frontendJSON, extFetchJSON, p.WebRoot,
		nullIfEmpty(p.PublisherKeyFingerprint), nullIfEmpty(p.PublisherKeyPEM), displayJSON,
		p.UpdateSource, p.UpdateSourceID, p.AutoUpdate, updateStateJSON, lanRoutesJSON, sduiJSON,
		string(p.PreferredUI), string(p.UIMode),
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

func (r *PluginRepository) GetByID(ctx context.Context, id string) (*plugin.Plugin, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.GetByID")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	p, err := r.scanPlugin(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT `+pluginColumns+` FROM plugins WHERE id = $1`, id))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return p, err
}

func (r *PluginRepository) GetByName(ctx context.Context, name string) (*plugin.Plugin, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.GetByName")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	p, err := r.scanPlugin(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT `+pluginColumns+` FROM plugins WHERE name = $1`, name))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return p, nil
}

func (r *PluginRepository) List(ctx context.Context) ([]*plugin.Plugin, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.List")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT `+pluginColumns+` FROM plugins ORDER BY name LIMIT 1000`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()

	var result []*plugin.Plugin
	for rows.Next() {
		p := &plugin.Plugin{}
		var capJSON, permJSON, schemaJSON, configJSON, reportJSON, sigJSON, frontendJSON, extFetchJSON, displayJSON, updateStateJSON, lanRoutesJSON, sduiJSON []byte
		var kindStr string
		var pubFP, pubPEM sql.NullString
		if err := rows.Scan(&p.ID, &p.Name, &p.Version, &p.Description, &p.Author, &p.Language,
			&p.Entrypoint, &p.InstallDir, &capJSON, &permJSON, &schemaJSON, &configJSON,
			&p.Enabled, &p.Status, &p.ErrorMessage, &p.InstalledAt, &p.UpdatedAt, &p.SourceHash, &reportJSON, &sigJSON,
			&kindStr, &frontendJSON, &extFetchJSON, &p.WebRoot, &pubFP, &pubPEM, &displayJSON, &p.UpdateSource, &p.UpdateSourceID, &p.AutoUpdate, &updateStateJSON, &lanRoutesJSON, &sduiJSON, &p.PreferredUI, &p.UIMode); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
		p.PublisherKeyFingerprint, p.PublisherKeyPEM = pubFP.String, pubPEM.String
		p.Kind = plugin.PluginKind(kindStr)
		if p.Kind == "" {
			if p.Language == "css" {
				p.Kind = plugin.KindTheme
			} else {
				p.Kind = plugin.KindPlugin
			}
		}
		unmarshalPluginJSON(p, capJSON, permJSON, schemaJSON, configJSON, reportJSON, sigJSON, frontendJSON, extFetchJSON, displayJSON, updateStateJSON, lanRoutesJSON, sduiJSON)
		result = append(result, p)
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

func (r *PluginRepository) Update(ctx context.Context, p *plugin.Plugin) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.Update")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", p.ID))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	capJSON, err := json.Marshal(p.Capabilities)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	permJSON, err := json.Marshal(p.Permissions)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	schemaJSON, err := json.Marshal(p.ConfigSchema)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	configJSON, err := json.Marshal(p.Config)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	var reportJSON []byte
	if p.AnalysisReport != nil {
		reportJSON, err = json.Marshal(p.AnalysisReport)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var sigJSON []byte
	if p.Signature != nil {
		sigJSON, err = json.Marshal(p.Signature)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var frontendJSON []byte
	if len(p.Frontend) > 0 {
		frontendJSON, err = json.Marshal(p.Frontend)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	var extFetchJSON []byte
	if len(p.ExternalFetch) > 0 {
		extFetchJSON, err = json.Marshal(p.ExternalFetch)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
	}
	displayJSON, err := marshalDisplayName(p.DisplayName)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	lanRoutesJSON, err := marshalLanRoutes(p.LanRoutes)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	sduiJSON, err := marshalSdui(p.Sdui)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	kind := p.Kind
	if kind == "" {
		kind = plugin.KindPlugin
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugins SET name=$1, version=$2, description=$3, author=$4, language=$5,
		 entrypoint=$6, install_dir=$7, capabilities=$8, permissions=$9, config_schema=$10, config=$11,
		 enabled=$12, status=$13, error_message=$14, updated_at=$15, source_hash=$16, analysis_report=$17,
		 signature=$18, kind=$19, frontend=$20, external_fetch=$21, web_root=$22,
		 publisher_key_fingerprint=$23, publisher_key_pem=$24, display_name=$25, lan_routes=$26, sdui=$27, preferred_ui=$28 WHERE id=$29`,
		p.Name, p.Version, p.Description, p.Author, p.Language,
		p.Entrypoint, p.InstallDir, capJSON, permJSON, schemaJSON, configJSON,
		p.Enabled, p.Status, p.ErrorMessage, p.UpdatedAt, p.SourceHash, reportJSON, sigJSON,
		string(kind), frontendJSON, extFetchJSON, p.WebRoot,
		nullIfEmpty(p.PublisherKeyFingerprint), nullIfEmpty(p.PublisherKeyPEM), displayJSON, lanRoutesJSON, sduiJSON, string(p.PreferredUI), p.ID,
	)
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

// UpdateConfig writes ONLY the config column, so a caller holding a stale
// snapshot cannot replay it over the columns it never touched. SetConfig - the
// one HostService RPC a plugin may call with NO permission - went through the
// blind 22-column Update, so a plugin looping on it restored a permission an
// admin had just revoked (external_fetch bit immediately: the broker re-reads
// it from the DB on every call).
// SetConfigValue sets one key with jsonb_set in a single UPDATE, so a
// concurrent write of another key (the admin's form) is kept; the key bound is
// checked in the same statement.
func (r *PluginRepository) SetConfigValue(ctx context.Context, id, key string, value any, maxKeys int) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.SetConfigValue")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	valueJSON, err := json.Marshal(value)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	q := txFromCtx(ctx, r.db)
	res, err := q.ExecContext(ctx,
		`UPDATE plugins SET config = jsonb_set(config, ARRAY[$2::text], $3::jsonb, true), updated_at = $4
		 WHERE id = $1 AND (config ? $2 OR (SELECT count(*) FROM jsonb_object_keys(config)) < $5)`,
		id, key, valueJSON, time.Now().UTC(), maxKeys,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var exists bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM plugins WHERE id = $1)`, id).Scan(&exists); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	if !exists {
		span.RecordError(shared.ErrNotFound)
		span.SetStatus(codes.Error, shared.ErrNotFound.Error())
		return shared.ErrNotFound
	}
	return plugin.ErrConfigFull
}

func (r *PluginRepository) UpdateConfig(ctx context.Context, id string, config map[string]any) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.UpdateConfig")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()

	configJSON, err := json.Marshal(config)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugins SET config=$1, updated_at=$2 WHERE id=$3`,
		configJSON, time.Now().UTC(), id,
	)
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

// SetUpdateFollow writes ONLY update_source, update_source_id and auto_update: the admin's
// choice, which the full Update never names.
func (r *PluginRepository) SetUpdateFollow(ctx context.Context, id, source string, sourceID int64, autoUpdate bool) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.SetUpdateFollow")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugins SET update_source=$1, update_source_id=$2, auto_update=$3 WHERE id=$4`, source, sourceID, autoUpdate, id)
	return r.affectedOne(span, res, err)
}

// SetUIMode writes ONLY ui_mode: the admin's choice between a plugin's web
// module and its native surface, which the full Update never names.
func (r *PluginRepository) SetUIMode(ctx context.Context, id string, mode plugin.UIMode) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.SetUIMode")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `UPDATE plugins SET ui_mode=$1 WHERE id=$2`, string(mode), id)
	return r.affectedOne(span, res, err)
}

// SetUpdateState writes ONLY update_state, the background check's record, so
// a check that ends while an admin edits the plugin overwrites nothing of
// theirs.
func (r *PluginRepository) SetUpdateState(ctx context.Context, id string, state plugin.UpdateState) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.SetUpdateState")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	stateJSON, err := json.Marshal(state)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE plugins SET update_state=$1 WHERE id=$2`, stateJSON, id)
	return r.affectedOne(span, res, err)
}

func (r *PluginRepository) affectedOne(span trace.Span, res sql.Result, err error) error {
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

func (r *PluginRepository) Delete(ctx context.Context, id string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.plugin.Delete")
	defer span.End()
	span.SetAttributes(attribute.String("plugin.id", id))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM plugins WHERE id = $1`, id)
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

func (r *PluginRepository) scanPlugin(row *sql.Row) (*plugin.Plugin, error) {
	p := &plugin.Plugin{}
	var capJSON, permJSON, schemaJSON, configJSON, reportJSON, sigJSON, frontendJSON, extFetchJSON, displayJSON, updateStateJSON, lanRoutesJSON, sduiJSON []byte
	var kindStr string
	var pubFP, pubPEM sql.NullString
	err := row.Scan(&p.ID, &p.Name, &p.Version, &p.Description, &p.Author, &p.Language,
		&p.Entrypoint, &p.InstallDir, &capJSON, &permJSON, &schemaJSON, &configJSON,
		&p.Enabled, &p.Status, &p.ErrorMessage, &p.InstalledAt, &p.UpdatedAt, &p.SourceHash, &reportJSON, &sigJSON,
		&kindStr, &frontendJSON, &extFetchJSON, &p.WebRoot, &pubFP, &pubPEM, &displayJSON, &p.UpdateSource, &p.UpdateSourceID, &p.AutoUpdate, &updateStateJSON, &lanRoutesJSON, &sduiJSON, &p.PreferredUI, &p.UIMode)
	if err != nil {
		return nil, err
	}
	p.PublisherKeyFingerprint, p.PublisherKeyPEM = pubFP.String, pubPEM.String
	p.Kind = plugin.PluginKind(kindStr)
	if p.Kind == "" {
		if p.Language == "css" {
			p.Kind = plugin.KindTheme
		} else {
			p.Kind = plugin.KindPlugin
		}
	}
	unmarshalPluginJSON(p, capJSON, permJSON, schemaJSON, configJSON, reportJSON, sigJSON, frontendJSON, extFetchJSON, displayJSON, updateStateJSON, lanRoutesJSON, sduiJSON)
	return p, nil
}

func unmarshalPluginJSON(p *plugin.Plugin, capJSON, permJSON, schemaJSON, configJSON, reportJSON, sigJSON, frontendJSON, extFetchJSON, displayJSON, updateStateJSON, lanRoutesJSON, sduiJSON []byte) {
	if err := json.Unmarshal(capJSON, &p.Capabilities); err != nil {
		slog.Warn("json unmarshal", slog.String("field", "capabilities"), slog.Any("err", err))
	}
	if err := json.Unmarshal(permJSON, &p.Permissions); err != nil {
		slog.Warn("json unmarshal", slog.String("field", "permissions"), slog.Any("err", err))
	}
	if err := json.Unmarshal(schemaJSON, &p.ConfigSchema); err != nil {
		slog.Warn("json unmarshal", slog.String("field", "config_schema"), slog.Any("err", err))
	}
	if err := json.Unmarshal(configJSON, &p.Config); err != nil {
		slog.Warn("json unmarshal", slog.String("field", "config"), slog.Any("err", err))
	}
	if len(reportJSON) > 0 {
		var rep plugin.AnalysisReport
		if err := json.Unmarshal(reportJSON, &rep); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "analysis_report"), slog.Any("err", err))
		} else {
			p.AnalysisReport = &rep
		}
	}
	if len(sigJSON) > 0 {
		var sig plugin.SignatureStatus
		if err := json.Unmarshal(sigJSON, &sig); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "signature"), slog.Any("err", err))
		} else {
			p.Signature = &sig
		}
	}
	if len(frontendJSON) > 0 {
		if err := json.Unmarshal(frontendJSON, &p.Frontend); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "frontend"), slog.Any("err", err))
		}
	}
	if len(extFetchJSON) > 0 {
		if err := json.Unmarshal(extFetchJSON, &p.ExternalFetch); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "external_fetch"), slog.Any("err", err))
		}
	}
	if len(displayJSON) > 0 {
		if err := json.Unmarshal(displayJSON, &p.DisplayName); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "display_name"), slog.Any("err", err))
		}
	}
	if len(updateStateJSON) > 0 {
		if err := json.Unmarshal(updateStateJSON, &p.UpdateState); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "update_state"), slog.Any("err", err))
		}
	}
	if len(lanRoutesJSON) > 0 {
		if err := json.Unmarshal(lanRoutesJSON, &p.LanRoutes); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "lan_routes"), slog.Any("err", err))
		}
	}
	if len(sduiJSON) > 0 {
		if err := json.Unmarshal(sduiJSON, &p.Sdui); err != nil {
			slog.Warn("json unmarshal", slog.String("field", "sdui"), slog.Any("err", err))
		}
	}
}

// marshalSdui stores a plugin without SDUI surfaces as SQL NULL.
func marshalSdui(surfaces []plugin.SduiSurface) ([]byte, error) {
	if len(surfaces) == 0 {
		return nil, nil
	}
	return json.Marshal(surfaces)
}

// marshalLanRoutes stores no route as SQL NULL, the column default.
func marshalLanRoutes(routes []string) ([]byte, error) {
	if len(routes) == 0 {
		return nil, nil
	}
	return json.Marshal(routes)
}

// marshalDisplayName stores a missing display name as {}, the column default.
func marshalDisplayName(d plugin.DisplayName) ([]byte, error) {
	if len(d) == 0 {
		return []byte("{}"), nil
	}
	return json.Marshal(d)
}

var _ plugin.PluginRepository = (*PluginRepository)(nil)
