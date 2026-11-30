package postgres_test

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func insertProfile206(t *testing.T, db *sql.DB, id, audio, subtitle, prefs string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO profiles (id, user_id, name, audio_languages, subtitle_languages, preferences)
		VALUES ($1, 'u206', $1, $2::text[], $3::text[], $4::jsonb)`, id, audio, subtitle, prefs)
	require.NoError(t, err, id)
}

func profileLanguages206(t *testing.T, db *sql.DB, id string) (audio, subtitle []string, prefs map[string]string) {
	t.Helper()
	var raw []byte
	require.NoError(t, db.QueryRow(`SELECT audio_languages, subtitle_languages, preferences FROM profiles WHERE id = $1`, id).
		Scan(pq.Array(&audio), pq.Array(&subtitle), &raw))
	require.NoError(t, json.Unmarshal(raw, &prefs), id)
	return audio, subtitle, prefs
}

// 000206 leaves one copy of a profile's languages, the columns playback reads:
// the values the settings pages wrote into preferences move onto an empty
// column, a column already set keeps its own, and the keys leave preferences.
// The down copies the columns back under the keys the previous code reads.
func TestMigration000206_ProfileLanguagesMoveToTheColumns(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	db := migrationDB(t)
	m := newMigrator(t, db)
	require.NoError(t, m.Migrate(205))

	_, err := db.Exec(`INSERT INTO users (id, username, email, password_hash) VALUES ('u206', 'u206', 'u206@example.invalid', 'x')`)
	require.NoError(t, err)
	insertProfile206(t, db, "prefs-only", "{}", "{}", `{"audio_languages":"fr","subtitle_languages":" en , fr ,en","theme":"dark"}`)
	insertProfile206(t, db, "column-set", "{de}", "{}", `{"audio_languages":"fr"}`)
	insertProfile206(t, db, "legacy-keys", "{}", "{}", `{"default_audio_language":"fre","default_subtitle_language":"xyz"}`)
	insertProfile206(t, db, "cleared", "{}", "{}", `{"audio_languages":""}`)
	insertProfile206(t, db, "untouched", "{it}", "{}", `{"theme":"light"}`)
	insertProfile206(t, db, "null-prefs", "{}", "{}", `null`)

	require.NoError(t, m.Migrate(206))

	audio, sub, prefs := profileLanguages206(t, db, "prefs-only")
	assert.Equal(t, []string{"fr"}, audio)
	assert.Equal(t, []string{"en", "fr"}, sub, "in order, blanks and repeats dropped")
	assert.Equal(t, map[string]string{"theme": "dark"}, prefs, "the other preferences stay")

	audio, _, prefs = profileLanguages206(t, db, "column-set")
	assert.Equal(t, []string{"de"}, audio, "a column already set is what the profile played: it wins")
	assert.Empty(t, prefs)

	audio, sub, prefs = profileLanguages206(t, db, "legacy-keys")
	assert.Equal(t, []string{"fr"}, audio, "the single ISO 639-2 code of older apps, as they read it")
	assert.Equal(t, []string{"xyz"}, sub, "a code the old apps did not map is kept as is")
	assert.Empty(t, prefs)

	audio, _, prefs = profileLanguages206(t, db, "cleared")
	assert.Empty(t, audio)
	assert.Empty(t, prefs)

	audio, _, prefs = profileLanguages206(t, db, "untouched")
	assert.Equal(t, []string{"it"}, audio)
	assert.Equal(t, map[string]string{"theme": "light"}, prefs)

	audio, _, prefs = profileLanguages206(t, db, "null-prefs")
	assert.Empty(t, audio)
	assert.Nil(t, prefs)

	require.NoError(t, m.Migrate(205))
	version, dirty, err := m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(205), version)
	assert.False(t, dirty)
	_, _, prefs = profileLanguages206(t, db, "prefs-only")
	assert.Equal(t, map[string]string{"theme": "dark", "audio_languages": "fr", "subtitle_languages": "en,fr"}, prefs)
	_, _, prefs = profileLanguages206(t, db, "untouched")
	assert.Equal(t, map[string]string{"theme": "light", "audio_languages": "it"}, prefs)
	_, _, prefs = profileLanguages206(t, db, "null-prefs")
	assert.Nil(t, prefs, "a profile without languages is left as it was")
}
