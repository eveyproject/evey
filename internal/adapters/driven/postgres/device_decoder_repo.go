package postgres

import (
	"context"
	"database/sql"
	"strings"
	"time"

	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// DeviceDecoderRepository keeps the decoder checks of DeviceDecoderMemory
// across restarts.
type DeviceDecoderRepository struct{ db *sql.DB }

func NewDeviceDecoderRepository(db *sql.DB) *DeviceDecoderRepository {
	return &DeviceDecoderRepository{db: db}
}

func (r *DeviceDecoderRepository) SaveDecoderCheck(ctx context.Context, c domaintranscoding.DecoderCheck) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.device_decoder.Save")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO device_decoder_checks (user_id, device, codecs, checked_at)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (user_id, device) DO UPDATE SET codecs = EXCLUDED.codecs, checked_at = EXCLUDED.checked_at
		 WHERE device_decoder_checks.checked_at <= EXCLUDED.checked_at`,
		c.UserID, c.Device, strings.Join(c.Codecs, ","), c.At.UTC(),
	)
	if err != nil {
		return err
	}
	// The device is the client's User-Agent: one that keeps changing it would
	// otherwise add a row per value. Its most recent devices are kept.
	_, err = txFromCtx(ctx, r.db).ExecContext(ctx,
		`DELETE FROM device_decoder_checks WHERE user_id = $1 AND device NOT IN (
		   SELECT device FROM device_decoder_checks WHERE user_id = $1 ORDER BY checked_at DESC LIMIT $2)`,
		c.UserID, maxDecoderChecksPerUser,
	)
	return err
}

// maxDecoderChecksPerUser bounds one user's rows: a household's devices.
const maxDecoderChecksPerUser = 32

func (r *DeviceDecoderRepository) DeleteDecoderCheck(ctx context.Context, userID, device string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.device_decoder.Delete")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM device_decoder_checks WHERE user_id = $1 AND device = $2`, userID, device)
	return err
}

// maxLoadedDecoderChecks matches the memory's own bound: the most recent ones.
const maxLoadedDecoderChecks = 4096

// LoadDecoderChecks returns the most recent checks made since `since`, and
// deletes the older ones, which no negotiation trusts any more.
func (r *DeviceDecoderRepository) LoadDecoderChecks(ctx context.Context, since time.Time) ([]domaintranscoding.DecoderCheck, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.device_decoder.Load")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	if _, err := txFromCtx(ctx, r.db).ExecContext(ctx, `DELETE FROM device_decoder_checks WHERE checked_at < $1`, since.UTC()); err != nil {
		return nil, err
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT user_id, device, codecs, checked_at FROM device_decoder_checks ORDER BY checked_at DESC LIMIT $1`, maxLoadedDecoderChecks)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domaintranscoding.DecoderCheck
	for rows.Next() {
		var c domaintranscoding.DecoderCheck
		var codecs string
		if err := rows.Scan(&c.UserID, &c.Device, &codecs, &c.At); err != nil {
			return nil, err
		}
		c.Codecs = strings.Split(codecs, ",")
		out = append(out, c)
	}
	return out, rows.Err()
}
