package postgres

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A dump taken by a PostgreSQL 17 client restores into a PostgreSQL 16
// server: the one setting that server does not have is applied only where it
// exists, every other line goes to psql as it was written.
func TestServerPortableLine_ASettingTheServerMayNotHaveIsAppliedOnlyWhereItExists(t *testing.T) {
	for _, line := range []string{
		"SET transaction_timeout = 0;",
		"set transaction_timeout to 0;",
		"SET transaction_timeout = 0;\r",
	} {
		got := serverPortableLine(line)
		assert.Equal(t, transactionTimeoutIfKnown, got, line)
		assert.True(t, allowedDumpLine("SET transaction_timeout = 0;"), "the dump line itself stays an allowed one")
	}
	for _, line := range []string{
		"SET statement_timeout = 0;",
		"SET lock_timeout = 0;",
		"SET client_encoding = 'UTF8';",
		"COPY public.users (id, name) FROM stdin;",
		"1\tSET transaction_timeout = 0;",
		"",
	} {
		assert.Equal(t, line, serverPortableLine(line))
	}
}

func TestWritePortableDump_RewritesTheOpeningSettingsOnly(t *testing.T) {
	row := strings.Repeat("x", 200_000)
	in := "--\n-- PostgreSQL database dump\n--\n\n\\restrict k3y\n\nSET statement_timeout = 0;\r\nSET transaction_timeout = 0;\n" +
		"SELECT pg_catalog.set_config('search_path', '', false);\n\n" +
		"DROP TABLE IF EXISTS public.t;\nCOPY public.t (v) FROM stdin;\nSET transaction_timeout = 0;\n" + row + "\n\\.\n-- no trailing newline"
	var out strings.Builder
	require.NoError(t, WritePortableDump(&out, strings.NewReader(in)))

	want := strings.Replace(in, "SET transaction_timeout = 0;", transactionTimeoutIfKnown, 1)
	assert.Equal(t, want, out.String(), "only the opening setting changes, a data row that reads the same stays as it is")
}

func TestWritePortableDump_ADumpOfSettingsAlone(t *testing.T) {
	var out strings.Builder
	require.NoError(t, WritePortableDump(&out, strings.NewReader("SET transaction_timeout = 0;")))
	assert.Equal(t, transactionTimeoutIfKnown, out.String())
}
