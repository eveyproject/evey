package postgres

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/domain/playlist"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// HistoryExtrasRepository reads and writes what a history import copies
// besides the watch states (historyimport.Extras): favorites, ratings,
// playlists, a profile's parental limits and picture path, a user's library
// access. The writes bind to the apply's transaction; the SQL is the same
// the app's own writes use (FavoriteRepository.Add, PlaylistRepository.Create,
// ProfileRepository.UpdateParentalSettings and UpdateAvatarPath,
// LibraryAccessRepository.ReplaceAccess and DeleteByUserID), in sets.
type HistoryExtrasRepository struct {
	db *sql.DB
}

func NewHistoryExtrasRepository(db *sql.DB) *HistoryExtrasRepository {
	return &HistoryExtrasRepository{db: db}
}

var _ historyimport.Extras = (*HistoryExtrasRepository)(nil)

// Libraries lists every library with its root paths.
func (r *HistoryExtrasRepository) Libraries(ctx context.Context) ([]historyimport.Library, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.Libraries")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT id, name, paths FROM libraries ORDER BY name, id`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryExtrasRepo.Libraries: %w", err)
	}
	defer rows.Close()
	var out []historyimport.Library
	for rows.Next() {
		var l historyimport.Library
		var raw []byte
		if err := rows.Scan(&l.ID, &l.Name, &raw); err != nil {
			return nil, fmt.Errorf("HistoryExtrasRepo.Libraries scan: %w", err)
		}
		if err := json.Unmarshal(raw, &l.Paths); err != nil {
			l.Paths = nil
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ReadMarks reads the favorites and the non-zero ratings among the keys.
func (r *HistoryExtrasRepository) ReadMarks(ctx context.Context, keys []historyimport.StateKey) (map[historyimport.StateKey]bool, map[historyimport.StateKey]int, error) {
	favs := map[historyimport.StateKey]bool{}
	ratings := map[historyimport.StateKey]int{}
	if len(keys) == 0 {
		return favs, ratings, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReadMarks")
	defer span.End()
	span.SetAttributes(attribute.Int("keys", len(keys)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	for start := 0; start < len(keys); start += historyStateChunk {
		chunk := keys[start:min(start+historyStateChunk, len(keys))]
		if err := r.readMarksChunk(ctx, chunk, favs, ratings); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, nil, err
		}
	}
	return favs, ratings, nil
}

func (r *HistoryExtrasRepository) readMarksChunk(ctx context.Context, chunk []historyimport.StateKey, favs map[historyimport.StateKey]bool, ratings map[historyimport.StateKey]int) error {
	profiles, items := keyColumns(chunk)
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT f.profile_id, f.media_item_id, true, 0
			   FROM favorites f
			   JOIN unnest($1::text[], $2::text[]) AS k(profile_id, media_item_id)
			     ON f.profile_id = k.profile_id AND f.media_item_id = k.media_item_id
			 UNION ALL
			 SELECT u.profile_id, u.media_item_id, false, u.value
			   FROM user_ratings u
			   JOIN unnest($1::text[], $2::text[]) AS k(profile_id, media_item_id)
			     ON u.profile_id = k.profile_id AND u.media_item_id = k.media_item_id
			  WHERE u.value <> 0`, pq.Array(profiles), pq.Array(items))
	if err != nil {
		return fmt.Errorf("HistoryExtrasRepo.ReadMarks: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var profile, item string
		var fav bool
		var value int
		if err := rows.Scan(&profile, &item, &fav, &value); err != nil {
			return fmt.Errorf("HistoryExtrasRepo.ReadMarks scan: %w", err)
		}
		k := historyimport.StateKey{ProfileID: shared.ProfileID(profile), MediaItemID: item}
		if fav {
			favs[k] = true
		} else {
			ratings[k] = value
		}
	}
	return rows.Err()
}

func keyColumns(keys []historyimport.StateKey) (profiles, items []string) {
	profiles = make([]string, len(keys))
	items = make([]string, len(keys))
	for i, k := range keys {
		profiles[i], items[i] = string(k.ProfileID), k.MediaItemID
	}
	return profiles, items
}

// ReadProfile reads the profile's picture path and parental columns;
// forUpdate locks the row.
func (r *HistoryExtrasRepository) ReadProfile(ctx context.Context, profileID shared.ProfileID, forUpdate bool) (historyimport.ProfileState, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReadProfile")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)), attribute.Bool("for_update", forUpdate))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	q := `SELECT COALESCE(avatar_path, ''), is_kids, parental_pin_hash <> '', parental_enabled, parental_max_age, parental_blocked_tags
	        FROM profiles WHERE id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	var st historyimport.ProfileState
	var age sql.NullInt64
	var tags []string
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, q, string(profileID)).
		Scan(&st.AvatarPath, &st.IsKids, &st.HasPIN, &st.ParentalEnabled, &age, pq.Array(&tags))
	if errors.Is(err, sql.ErrNoRows) {
		return historyimport.ProfileState{}, shared.ErrNotFound
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return historyimport.ProfileState{}, fmt.Errorf("HistoryExtrasRepo.ReadProfile: %w", err)
	}
	if age.Valid {
		a := int(age.Int64)
		st.MaxAge = &a
	}
	if len(tags) > 0 {
		st.Tags = tags
	}
	return st, nil
}

// ReadLibraryAccess reads the user's restriction and grants; forUpdate locks
// the user row, which every write of the access goes through.
func (r *HistoryExtrasRepository) ReadLibraryAccess(ctx context.Context, userID shared.UserID, forUpdate bool) (historyimport.LibraryAccess, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReadLibraryAccess")
	defer span.End()
	span.SetAttributes(attribute.String("user.id", string(userID)), attribute.Bool("for_update", forUpdate))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	ex := txFromCtx(ctx, r.db)
	q := `SELECT library_restricted FROM users WHERE id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	var acc historyimport.LibraryAccess
	err := ex.QueryRowContext(ctx, q, string(userID)).Scan(&acc.Restricted)
	if errors.Is(err, sql.ErrNoRows) {
		return historyimport.LibraryAccess{}, shared.ErrNotFound
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return historyimport.LibraryAccess{}, fmt.Errorf("HistoryExtrasRepo.ReadLibraryAccess: %w", err)
	}
	rows, err := ex.QueryContext(ctx, `SELECT library_id FROM library_access WHERE user_id = $1 ORDER BY library_id`, string(userID))
	if err != nil {
		return historyimport.LibraryAccess{}, fmt.Errorf("HistoryExtrasRepo.ReadLibraryAccess grants: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var lib string
		if err := rows.Scan(&lib); err != nil {
			return historyimport.LibraryAccess{}, fmt.Errorf("HistoryExtrasRepo.ReadLibraryAccess scan: %w", err)
		}
		acc.IDs = append(acc.IDs, lib)
	}
	return acc, rows.Err()
}

// ListPlaylists lists the profile's playlists with their items in order;
// forUpdate locks the playlist rows.
func (r *HistoryExtrasRepository) ListPlaylists(ctx context.Context, profileID shared.ProfileID, forUpdate bool) ([]historyimport.PlaylistState, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ListPlaylists")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)), attribute.Bool("for_update", forUpdate))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	ex := txFromCtx(ctx, r.db)
	out, err := r.playlistRows(ctx, profileID, forUpdate)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	byID := map[string]int{}
	for i, p := range out {
		byID[p.ID] = i
	}
	ids := make([]string, len(out))
	for i, p := range out {
		ids[i] = p.ID
	}
	items, err := ex.QueryContext(ctx,
		`SELECT playlist_id, media_item_id FROM playlist_items
		  WHERE playlist_id = ANY($1) ORDER BY playlist_id, sort_order, added_at, media_item_id`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("HistoryExtrasRepo.ListPlaylists items: %w", err)
	}
	defer items.Close()
	for items.Next() {
		var pid, item string
		if err := items.Scan(&pid, &item); err != nil {
			return nil, fmt.Errorf("HistoryExtrasRepo.ListPlaylists item scan: %w", err)
		}
		if i, ok := byID[pid]; ok {
			out[i].Items = append(out[i].Items, item)
		}
	}
	return out, items.Err()
}

// playlistRows lists the profile's playlists without their items.
func (r *HistoryExtrasRepository) playlistRows(ctx context.Context, profileID shared.ProfileID, forUpdate bool) ([]historyimport.PlaylistState, error) {
	q := `SELECT id, name, type FROM playlists WHERE profile_id = $1 ORDER BY id`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, q, string(profileID))
	if err != nil {
		return nil, fmt.Errorf("HistoryExtrasRepo.ListPlaylists: %w", err)
	}
	defer rows.Close()
	var out []historyimport.PlaylistState
	for rows.Next() {
		var p historyimport.PlaylistState
		var typ string
		if err := rows.Scan(&p.ID, &p.Name, &typ); err != nil {
			return nil, fmt.Errorf("HistoryExtrasRepo.ListPlaylists scan: %w", err)
		}
		p.Manual = typ == string(playlist.Manual)
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddFavorites inserts the favorites that do not exist.
func (r *HistoryExtrasRepository) AddFavorites(ctx context.Context, keys []historyimport.StateKey) error {
	if len(keys) == 0 {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.AddFavorites")
	defer span.End()
	span.SetAttributes(attribute.Int("favorites", len(keys)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	now := time.Now().UTC()
	for start := 0; start < len(keys); start += historyStateChunk {
		chunk := keys[start:min(start+historyStateChunk, len(keys))]
		profiles, items := keyColumns(chunk)
		ids := make([]string, len(chunk))
		for i := range ids {
			ids[i] = id.New("fav-")
		}
		if _, err := txFromCtx(ctx, r.db).ExecContext(ctx,
			`INSERT INTO favorites (id, profile_id, media_item_id, created_at)
			 SELECT k.id, k.profile_id, k.media_item_id, $4
			   FROM unnest($1::text[], $2::text[], $3::text[]) AS k(id, profile_id, media_item_id)
			 ON CONFLICT (profile_id, media_item_id) DO NOTHING`,
			pq.Array(ids), pq.Array(profiles), pq.Array(items), now); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return fmt.Errorf("HistoryExtrasRepo.AddFavorites: %w", err)
		}
	}
	return nil
}

// AddRatings sets each rating where the profile has none or 0; an opinion
// set meanwhile is kept.
func (r *HistoryExtrasRepository) AddRatings(ctx context.Context, rows []historyimport.RatingRow) error {
	if len(rows) == 0 {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.AddRatings")
	defer span.End()
	span.SetAttributes(attribute.Int("ratings", len(rows)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	now := time.Now().UTC()
	for start := 0; start < len(rows); start += historyStateChunk {
		chunk := rows[start:min(start+historyStateChunk, len(rows))]
		profiles := make([]string, len(chunk))
		items := make([]string, len(chunk))
		values := make([]int64, len(chunk))
		for i, rr := range chunk {
			profiles[i], items[i], values[i] = string(rr.Key.ProfileID), rr.Key.MediaItemID, int64(rr.Value)
		}
		if _, err := txFromCtx(ctx, r.db).ExecContext(ctx,
			`INSERT INTO user_ratings (profile_id, media_item_id, value, updated_at)
			 SELECT k.profile_id, k.media_item_id, k.value, $4
			   FROM unnest($1::text[], $2::text[], $3::smallint[]) AS k(profile_id, media_item_id, value)
			 ON CONFLICT (profile_id, media_item_id)
			 DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at
			 WHERE user_ratings.value = 0`,
			pq.Array(profiles), pq.Array(items), pq.Array(values), now); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return fmt.Errorf("HistoryExtrasRepo.AddRatings: %w", err)
		}
	}
	return nil
}

// CreatePlaylist creates a manual playlist on the profile with the items in
// order, as the app creates one (playlist.NewPlaylist, sorted by its order).
func (r *HistoryExtrasRepository) CreatePlaylist(ctx context.Context, profileID shared.ProfileID, name string, items []string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.CreatePlaylist")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)), attribute.Int("items", len(items)))
	pl, err := playlist.NewPlaylist(name, string(profileID), playlist.Manual)
	if err != nil {
		return fmt.Errorf("HistoryExtrasRepo.CreatePlaylist: %w", err)
	}
	pl.SortBy, pl.SortOrder = "sort_order", "asc"
	if err := NewPlaylistRepository(r.db).Create(ctx, pl); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		if errors.Is(err, playlist.ErrDuplicateName) {
			return historyimport.ErrPreviewStale
		}
		return err
	}
	return r.AppendPlaylistItems(ctx, pl.ID, items)
}

// AppendPlaylistItems adds the items after the playlist's last, in order;
// an item already in it is skipped.
func (r *HistoryExtrasRepository) AppendPlaylistItems(ctx context.Context, playlistID string, items []string) error {
	if len(items) == 0 {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.AppendPlaylistItems")
	defer span.End()
	span.SetAttributes(attribute.String("playlist.id", playlistID), attribute.Int("items", len(items)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	now := time.Now().UTC()
	_, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO playlist_items (playlist_id, media_item_id, sort_order, added_at, media_type)
		 SELECT $1, k.media_item_id,
		        (SELECT COALESCE(MAX(sort_order), -1) FROM playlist_items WHERE playlist_id = $1) + k.n::int,
		        $3, $4
		   FROM unnest($2::text[]) WITH ORDINALITY AS k(media_item_id, n)
		 ON CONFLICT DO NOTHING`,
		playlistID, pq.Array(items), now, playlist.MediaTypeVideo)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryExtrasRepo.AppendPlaylistItems: %w", err)
	}
	if _, err := txFromCtx(ctx, r.db).ExecContext(ctx, `UPDATE playlists SET updated_at = $2 WHERE id = $1`, playlistID, now); err != nil {
		return fmt.Errorf("HistoryExtrasRepo.AppendPlaylistItems touch: %w", err)
	}
	return nil
}

// WriteParental sets the age limit and blocked tags with parental controls
// on, the columns UpdateParentalSettings writes minus the PIN.
func (r *HistoryExtrasRepository) WriteParental(ctx context.Context, profileID shared.ProfileID, maxAge *int, tags []string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.WriteParental")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	if tags == nil {
		tags = []string{}
	}
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE profiles SET parental_max_age = $1, parental_blocked_tags = $2, parental_enabled = TRUE WHERE id = $3`,
		maxAge, pq.Array(tags), string(profileID))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryExtrasRepo.WriteParental: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return historyimport.ErrPreviewStale
	}
	return nil
}

// WriteAvatarPath sets the profile's picture path (UpdateAvatarPath, in the
// apply's transaction).
func (r *HistoryExtrasRepository) WriteAvatarPath(ctx context.Context, profileID shared.ProfileID, avatarPath string) error {
	err := NewProfileRepository(r.db).UpdateAvatarPath(ctx, profileID, &avatarPath)
	if errors.Is(err, shared.ErrNotFound) {
		return historyimport.ErrPreviewStale
	}
	return err
}

// WriteLibraryAccess restricts the user to exactly ids (ReplaceAccess), or
// lifts the restriction and its grants (DeleteByUserID), in the apply's
// transaction.
func (r *HistoryExtrasRepository) WriteLibraryAccess(ctx context.Context, userID shared.UserID, all bool, ids []string) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.WriteLibraryAccess")
	defer span.End()
	span.SetAttributes(attribute.String("user.id", string(userID)), attribute.Bool("all", all), attribute.Int("libraries", len(ids)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	ex := txFromCtx(ctx, r.db)
	fail := func(err error) error {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryExtrasRepo.WriteLibraryAccess: %w", err)
	}
	if _, err := ex.ExecContext(ctx, `DELETE FROM library_access WHERE user_id = $1`, string(userID)); err != nil {
		return fail(err)
	}
	if _, err := ex.ExecContext(ctx, `UPDATE users SET library_restricted = $2 WHERE id = $1`, string(userID), !all); err != nil {
		return fail(err)
	}
	if all || len(ids) == 0 {
		return nil
	}
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, cmp.Compare[string])
	// Joined against libraries: one deleted since the preview is skipped
	// rather than failing the whole import on its foreign key.
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO library_access (user_id, library_id)
		 SELECT $1, l.id FROM libraries l WHERE l.id = ANY($2::text[])
		 ON CONFLICT DO NOTHING`, string(userID), pq.Array(sorted)); err != nil {
		return fail(err)
	}
	return nil
}
