package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

type ServerConfigRepository struct {
	db *sql.DB
	// seal encrypts a secret key's value on its way in, for every writer.
	seal func(key, value string) (string, error)
}

// WithSecretSealer makes Set store the value seal returns. Wired once at boot.
func (r *ServerConfigRepository) WithSecretSealer(seal func(key, value string) (string, error)) *ServerConfigRepository {
	r.seal = seal
	return r
}

func NewServerConfigRepository(db *sql.DB) *ServerConfigRepository {
	return &ServerConfigRepository{db: db}
}

// Get reads a setting. A declared secret is refused (shared.ErrSecretRead):
// its stored value is sealed, and only appconfig.OpenSecret reads it.
func (r *ServerConfigRepository) Get(ctx context.Context, key string) (*shared.ServerConfigEntry, error) {
	if shared.IsSecretKey(key) {
		return nil, fmt.Errorf("%w: %s", shared.ErrSecretRead, key)
	}
	return r.get(ctx, key)
}

// GetSealedSecret returns the stored, sealed value of a declared secret, for
// appconfig.OpenSecret and the secrets sweep alone (a guard test refuses any
// other caller).
func (r *ServerConfigRepository) GetSealedSecret(ctx context.Context, key string) (*shared.ServerConfigEntry, error) {
	if !shared.IsSecretKey(key) {
		return nil, fmt.Errorf("%s is not a declared secret", key)
	}
	return r.get(ctx, key)
}

func (r *ServerConfigRepository) get(ctx context.Context, key string) (*shared.ServerConfigEntry, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.server_config.Get")
	defer span.End()
	span.SetAttributes(attribute.String("server_config.key", key))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	e := &shared.ServerConfigEntry{}
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT key, value, updated_at FROM server_config WHERE key = $1`, key,
	).Scan(&e.Key, &e.Value, &e.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, shared.ErrNotFound
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return e, nil
}

func (r *ServerConfigRepository) Set(ctx context.Context, key, value string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.server_config.Set")
	defer span.End()
	span.SetAttributes(attribute.String("server_config.key", key))
	if r.seal != nil {
		sealed, err := r.seal(key, value)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return err
		}
		value = sealed
	}
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO server_config (key, value, updated_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		key, value,
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *ServerConfigRepository) Delete(ctx context.Context, key string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.server_config.Delete")
	defer span.End()
	span.SetAttributes(attribute.String("server_config.key", key))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM server_config WHERE key = $1`, key)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

func (r *ServerConfigRepository) List(ctx context.Context) ([]*shared.ServerConfigEntry, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.server_config.List")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT key, value, updated_at FROM server_config ORDER BY key`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	defer rows.Close()

	var result []*shared.ServerConfigEntry
	for rows.Next() {
		e := &shared.ServerConfigEntry{}
		if err := rows.Scan(&e.Key, &e.Value, &e.UpdatedAt); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
		// A declared secret is listed, never its value.
		e.Value = shared.ListedValue(e.Key, e.Value)
		result = append(result, e)
	}
	if err := rows.Err(); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	return result, nil
}

var (
	_ shared.ServerConfigRepository   = (*ServerConfigRepository)(nil)
	_ shared.ServerConfigSecretReader = (*ServerConfigRepository)(nil)
)

// The other repositories of this package reach server_config through these
// alone (a guard test refuses SQL on the table anywhere else), and they
// refuse a declared secret: a secret is read with appconfig.OpenSecret and
// written through ServerConfigRepository.Set, which seals it.

func refuseSecret(key string) error {
	if shared.IsSecretKey(key) {
		return fmt.Errorf("%w: %s", shared.ErrSecretRead, key)
	}
	return nil
}

// configValue reads one setting; found is false when none is stored.
func configValue(ctx context.Context, q dbExecutor, key string) (value string, found bool, err error) {
	if rerr := refuseSecret(key); rerr != nil {
		return "", false, rerr
	}
	err = q.QueryRowContext(ctx, `SELECT value FROM server_config WHERE key = $1`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// putConfigValue stores one setting, replacing it.
func putConfigValue(ctx context.Context, q dbExecutor, key, value string) error {
	if err := refuseSecret(key); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO server_config (key, value, updated_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, value)
	return err
}

// putConfigValueIfAbsent stores a setting unless one is stored already.
func putConfigValueIfAbsent(ctx context.Context, q dbExecutor, key, value string) error {
	if err := refuseSecret(key); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx,
		`INSERT INTO server_config (key, value, updated_at) VALUES ($1, $2, NOW()) ON CONFLICT (key) DO NOTHING`, key, value)
	return err
}

// deleteConfigValue removes one setting.
func deleteConfigValue(ctx context.Context, q dbExecutor, key string) error {
	if err := refuseSecret(key); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `DELETE FROM server_config WHERE key = $1`, key)
	return err
}
