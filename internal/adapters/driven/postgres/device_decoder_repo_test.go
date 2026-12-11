package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeviceDecoderRepo_SaveLoadDelete(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO users (id, username, email, password_hash) VALUES ('udec', 'udec', 'udec@example.invalid', 'x')`)
	require.NoError(t, err)

	repo := postgres.NewDeviceDecoderRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec", Device: "tv-a", Codecs: []string{"ac3"}, At: now.Add(-time.Hour)}))
	// A new check of the same device replaces the old one.
	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec", Device: "tv-a", Codecs: []string{"ac3", "eac3"}, At: now}))
	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec", Device: "tv-old", Codecs: []string{"ac3"}, At: now.Add(-60 * 24 * time.Hour)}))

	checks, err := repo.LoadDecoderChecks(ctx, now.Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Len(t, checks, 1, "the expired check is left out")
	assert.Equal(t, "tv-a", checks[0].Device)
	assert.Equal(t, []string{"ac3", "eac3"}, checks[0].Codecs)
	assert.True(t, checks[0].At.Equal(now))

	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM device_decoder_checks WHERE device = 'tv-old'`).Scan(&n))
	assert.Zero(t, n, "the expired check is dropped from the table")

	require.NoError(t, repo.DeleteDecoderCheck(ctx, "udec", "tv-a"))
	checks, err = repo.LoadDecoderChecks(ctx, now.Add(-30*24*time.Hour))
	require.NoError(t, err)
	assert.Empty(t, checks)

	// The user gone, their devices' checks go with them.
	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec", Device: "tv-b", Codecs: []string{"ac3"}, At: now}))
	_, err = db.Exec(`DELETE FROM users WHERE id = 'udec'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM device_decoder_checks`).Scan(&n))
	assert.Zero(t, n)
}

// Two saves of one device reaching the database out of order: the older check
// must not overwrite the newer one. And one user's rows stay bounded however
// many device names they send.
func TestDeviceDecoderRepo_StaleSaveAndPerUserCap(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO users (id, username, email, password_hash) VALUES ('udec2', 'udec2', 'udec2@example.invalid', 'x')`)
	require.NoError(t, err)
	repo := postgres.NewDeviceDecoderRepository(db)
	now := time.Now().UTC().Truncate(time.Second)

	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec2", Device: "tv", Codecs: []string{"ac3", "eac3"}, At: now}))
	require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{UserID: "udec2", Device: "tv", Codecs: []string{"ac3"}, At: now.Add(-time.Minute)}))
	checks, err := repo.LoadDecoderChecks(ctx, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, checks, 1)
	assert.Equal(t, []string{"ac3", "eac3"}, checks[0].Codecs, "the newer check stays")

	for i := range 40 {
		require.NoError(t, repo.SaveDecoderCheck(ctx, domaintranscoding.DecoderCheck{
			UserID: "udec2", Device: "ua-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Codecs: []string{"ac3"}, At: now.Add(time.Duration(i) * time.Second),
		}))
	}
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM device_decoder_checks WHERE user_id = 'udec2'`).Scan(&n))
	assert.Equal(t, 32, n)
}
