package postgres

import (
	"context"
	"database/sql"

	"github.com/lib/pq"
)

// ExistingMediaItemIDs returns which of ids are still media items.
func ExistingMediaItemIDs(ctx context.Context, db *sql.DB, ids []string) (map[string]struct{}, error) {
	out := make(map[string]struct{}, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, db).QueryContext(ctx, `SELECT id FROM media_items WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}
