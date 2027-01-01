package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driven/postgres/testhelpers"
)

// The dump taken before a migration comes back over the schema the migration
// left: a table it added, with a key into one of the dump, made PostgreSQL
// refuse the dump's own drops and the rollback with them.
func TestWriteSchemaRestore_OverATableALaterVersionAdded(t *testing.T) {
	db, cleanup := testhelpers.StartPostgres(t)
	defer cleanup()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }() // the shared schema stays as it is

	_, err = tx.ExecContext(ctx, `CREATE TABLE later_feature (user_id text REFERENCES users(id))`)
	require.NoError(t, err)

	dump := "SET client_encoding = 'UTF8';\n" +
		"ALTER TABLE IF EXISTS ONLY public.users DROP CONSTRAINT IF EXISTS users_pkey;\n" +
		"DROP TABLE IF EXISTS public.users;\n" +
		"CREATE TABLE public.users (id text PRIMARY KEY);\n" +
		"INSERT INTO public.users VALUES ('from-the-dump');\n"
	var sql strings.Builder
	require.NoError(t, postgres.WriteSchemaRestore(&sql, strings.NewReader(dump)))
	_, err = tx.ExecContext(ctx, sql.String())
	require.NoError(t, err)

	var id string
	var later *string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT id, to_regclass('public.later_feature')::text FROM public.users`).Scan(&id, &later))
	require.Equal(t, "from-the-dump", id)
	require.Nil(t, later, "the migration that adds it back must find the place free")
}
