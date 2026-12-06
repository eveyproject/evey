package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
