package postgres_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 000210 adds the records of trashed files: one row a trashed path, tied to
// its library, with a reason and an item type the table itself keeps to the
// known ones. The up replays, and the down removes the table and nothing
// else.
func TestMigration000210_TrashedMedia(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	db := migrationDB(t)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(209))
	require.NoError(t, m.Migrate(210))

	_, err := db.Exec(`INSERT INTO libraries (id, name, type, paths) VALUES ('lib-t', 'Films', 'movie', '["/media"]')`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO trashed_media (trashed_path, library_id) VALUES ('/media/.evey-trash/a.mkv', 'lib-t')`)
	require.NoError(t, err, "every other column has a default")
	var itemType, reason, kept string
	var year int
	require.NoError(t, db.QueryRow(`SELECT item_type, reason, kept_path, year FROM trashed_media`).Scan(&itemType, &reason, &kept, &year))
	assert.Equal(t, []any{"", "", "", 0}, []any{itemType, reason, kept, year})

	_, err = db.Exec(`INSERT INTO trashed_media (trashed_path, library_id) VALUES ('/media/.evey-trash/a.mkv', 'lib-t')`)
	require.Error(t, err, "one row a trashed path")
	_, err = db.Exec(`INSERT INTO trashed_media (trashed_path, library_id, reason) VALUES ('/media/.evey-trash/b.mkv', 'lib-t', 'because')`)
	require.Error(t, err, "an unknown reason is refused")
	_, err = db.Exec(`INSERT INTO trashed_media (trashed_path, library_id, item_type) VALUES ('/media/.evey-trash/c.mkv', 'lib-t', 'album')`)
	require.Error(t, err, "an unknown item type is refused")
	_, err = db.Exec(`INSERT INTO trashed_media (trashed_path, library_id) VALUES ('/media/.evey-trash/d.mkv', 'no-such-library')`)
	require.Error(t, err, "a record belongs to a library")

	up, err := os.ReadFile("migrations/000210_trashed_media.up.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(up))
	require.NoError(t, err, "the up replays")
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM trashed_media`).Scan(&n))
	assert.Equal(t, 1, n, "replaying keeps the rows")

	_, err = db.Exec(`DELETE FROM libraries WHERE id = 'lib-t'`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM trashed_media`).Scan(&n))
	assert.Zero(t, n, "the records of a library go with it")

	require.NoError(t, m.Migrate(209))
	var exists bool
	require.NoError(t, db.QueryRow(`SELECT to_regclass('public.trashed_media') IS NOT NULL`).Scan(&exists))
	assert.False(t, exists, "the down removes the table")
	require.NoError(t, m.Migrate(210), "and the up applies again after it")
}
