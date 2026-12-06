package postgres

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/lib/pq"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/ratings"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// ListByLibraryIDBatchRows is the keyset page ListByLibraryID walks a whole
// library with: the scanner needs every row (a cap there recreated what it
// hid), so the bound is per query, not per library. Exported for the test
// that crosses it.
const ListByLibraryIDBatchRows = 2000

func (r *MediaItemRepository) GetByID(ctx context.Context, id shared.MediaItemID) (*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.GetByID")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	return r.scanMediaItem(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE mi.id = $1", mediaItemColumns, mediaItemFromJoins), string(id)))
}

func (r *MediaItemRepository) GetByFilePath(ctx context.Context, path string) (*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.GetByFilePath")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	return r.scanMediaItem(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE mf.file_path = $1", mediaItemColumns, mediaItemFromJoins), path))
}

func (r *MediaItemRepository) GetByFileFingerprint(ctx context.Context, fingerprint string) (*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.GetByFileFingerprint")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	return r.scanMediaItem(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE mf.file_fingerprint = $1", mediaItemColumns, mediaItemFromJoins), fingerprint))
}

func (r *MediaItemRepository) GetByLibraryTypeTitle(ctx context.Context, libraryID shared.LibraryID, itemType, title, parentID string) (*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.GetByLibraryTypeTitle")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	return r.scanMediaItem(txFromCtx(ctx, r.db).QueryRowContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE mi.library_id = $1 AND mi.type = $2 AND mi.title = $3 AND ($4 = '' OR mi.parent_id = $4) LIMIT 1", mediaItemColumns, mediaItemFromJoins),
		string(libraryID), itemType, title, parentID))
}

func (r *MediaItemRepository) buildWhereClause(f library.ListMediaItemsFilter) (string, []any) {
	var conditions []string
	var args []any
	argIdx := 1
	if f.LibraryID != nil {
		conditions = append(conditions, fmt.Sprintf("mi.library_id = $%d", argIdx))
		args = append(args, *f.LibraryID)
		argIdx++
	}
	if len(f.LibraryIDs) > 0 {
		placeholders := make([]string, len(f.LibraryIDs))
		for i, id := range f.LibraryIDs {
			placeholders[i] = fmt.Sprintf("$%d", argIdx)
			args = append(args, id)
			argIdx++
		}
		conditions = append(conditions, "mi.library_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if f.Type != nil {
		conditions = append(conditions, fmt.Sprintf("mi.type = $%d", argIdx))
		args = append(args, *f.Type)
		argIdx++
	}
	if f.ParentID != nil {
		conditions = append(conditions, fmt.Sprintf("mi.parent_id = $%d", argIdx))
		args = append(args, *f.ParentID)
		argIdx++
	}
	if f.Year != nil {
		conditions = append(conditions, fmt.Sprintf("mc.year = $%d", argIdx))
		args = append(args, *f.Year)
		argIdx++
	}
	if f.YearFrom != 0 {
		conditions = append(conditions, fmt.Sprintf("mc.year >= $%d", argIdx))
		args = append(args, f.YearFrom)
		argIdx++
	}
	if f.YearTo != 0 {
		conditions = append(conditions, fmt.Sprintf("mc.year <= $%d", argIdx))
		args = append(args, f.YearTo)
		argIdx++
	}
	if f.MinRating != 0 {
		conditions = append(conditions, fmt.Sprintf("mcl.community_rating >= $%d", argIdx))
		args = append(args, f.MinRating)
		argIdx++
	}
	if len(f.Genres) > 0 {
		// OR-match: the item is kept if ANY of its genres matches ANY requested
		// one - but compared LOWERCASED, and after expanding each request into
		// its known spellings.
		//
		// Both parts are required by the data. Genres are stored as the provider
		// wrote them, so one library holds "Drama" and "Drame" for the same
		// thing, plus IMDb's "Sci-Fi" beside TMDB's "Science-Fiction", in
		// whatever case each used. The old `?|` was an exact, case-sensitive
		// match, so picking a genre in the panel silently hid every title tagged
		// in the other language - and ListGenres now folds those duplicates
		// away, which would have made that worse by offering only one of the two
		// labels. Expansion and folding must ship together.
		//
		// The lateral subquery costs a scan of one small jsonb array per row,
		// which is what the previous operator did anyway.
		conditions = append(conditions, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM jsonb_array_elements_text(mc.genres) AS eg
			          WHERE lower(eg) = ANY($%d::text[]))`, argIdx))
		args = append(args, pq.Array(library.ExpandGenreAliases(f.Genres)))
		argIdx++
	}
	if len(f.AllowedRatings) > 0 {
		placeholders := make([]string, len(f.AllowedRatings))
		for i, r := range f.AllowedRatings {
			placeholders[i] = fmt.Sprintf("$%d", argIdx)
			args = append(args, r)
			argIdx++
		}
		conditions = append(conditions, "(mcl.official_rating IS NULL OR mcl.official_rating = '' OR mcl.official_rating = ANY(ARRAY["+strings.Join(placeholders, ",")+"]))")
	}
	if p := f.Parental; p != nil {
		// ratings.Blocks in SQL, on the item's own classification (mcl) and,
		// for a season or an episode, its series' (scl, see
		// mediaItemFromJoins). The worst-case age is the largest of the stored
		// certification ages and the region's reading of the stored rating
		// keys (ratings/precomputed.go): within the cap on every one, and
		// known on at least one, or the item is hidden. A missing row adds
		// nothing; a row computed under other rating tables hides the item.
		if p.MaxAge >= 0 {
			allowed, blocked := ratings.RatingKeysForRegion(p.Region, p.MaxAge)
			// Never NULL: pq.Array(nil) binds NULL, ANY(NULL) is NULL, and the
			// whole predicate would hide everything.
			allowed, blocked = append([]string{}, allowed...), append([]string{}, blocked...)
			conditions = append(conditions, fmt.Sprintf(
				`((mcl.media_item_id IS NULL OR mcl.parental_rev = $%[1]d)
				  AND (scl.media_item_id IS NULL OR scl.parental_rev = $%[1]d)
				  AND COALESCE(mcl.cert_min_age, -1) <= $%[2]d AND COALESCE(scl.cert_min_age, -1) <= $%[2]d
				  AND NOT (COALESCE(mcl.rating_key, '') = ANY($%[3]d::text[]))
				  AND NOT (COALESCE(scl.rating_key, '') = ANY($%[3]d::text[]))
				  AND (mcl.cert_min_age >= 0 OR mcl.rating_key = ANY($%[4]d::text[])
				       OR scl.cert_min_age >= 0 OR scl.rating_key = ANY($%[4]d::text[])))`,
				argIdx, argIdx+1, argIdx+2, argIdx+3))
			args = append(args, ratings.TablesRevision, p.MaxAge, pq.Array(blocked), pq.Array(allowed))
			argIdx += 4
		}
		// HasBlockedTag trims and lower-cases both sides. Postgres E'' has no
		// \v escape (it reads as the letter v), hence \x0b. Unicode spaces
		// strings.TrimSpace also strips are not trimmed here. A series' tag
		// blocks its seasons and episodes too.
		if tags := p.NormalizedBlockedTags(); len(tags) > 0 {
			conditions = append(conditions, fmt.Sprintf(
				`NOT EXISTS (SELECT 1 FROM (SELECT jsonb_array_elements_text(mc.tags)
				                            UNION ALL SELECT jsonb_array_elements_text(sct.tags)) AS pt(tag)
				              WHERE lower(btrim(pt.tag, E' \t\n\r\f\x0b')) = ANY($%d::text[]))`, argIdx))
			args = append(args, pq.Array(tags))
			argIdx++
		}
	}
	if f.PersonID != nil {
		conditions = append(conditions, fmt.Sprintf("mi.id IN (SELECT media_item_id FROM media_people WHERE person_id = $%d)", argIdx))
		args = append(args, *f.PersonID)
		argIdx++
	}
	if f.UnwatchedBy != "" {
		conditions = append(conditions, fmt.Sprintf("NOT media_watched($%d, mi.id)", argIdx))
		args = append(args, f.UnwatchedBy)
		argIdx++
	}
	if f.MissingProviderIDs != nil {
		if *f.MissingProviderIDs {
			conditions = append(conditions, "(mc.provider_ids IS NULL OR mc.provider_ids = '{}'::jsonb)")
		} else {
			conditions = append(conditions, "mc.provider_ids IS NOT NULL AND mc.provider_ids != '{}'::jsonb")
		}
	}
	if f.AfterID != "" {
		conditions = append(conditions, fmt.Sprintf("mi.id > $%d", argIdx))
		args = append(args, f.AfterID)
		// argIdx intentionally not bumped: AfterID is the last placeholder
		// the filter produces. Keep this branch last so later additions
		// get a free slot - if you add a new condition below, re-add the
		// increment here.
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	return where, args
}

// resolveSortKey returns the canonical key (matches SortColumnMap input
// names) and the SQL column for a given filter. Falls back to title.
func resolveSortKey(f library.ListMediaItemsFilter) (key, col string) {
	if f.SortField != "" {
		if c, ok := SortColumnMap[f.SortField]; ok {
			return f.SortField, c
		}
	}
	return "title", "mi.sort_title"
}

// whereAnd appends a predicate to an existing WHERE clause, or starts
// a new one if where is empty.
func whereAnd(where, predicate string) string {
	if where == "" {
		return " WHERE " + predicate
	}
	return where + " AND " + predicate
}

// mediaItemCursorSeek builds the keyset predicate that resumes after the
// cursor's row, and returns it with the args it bound.
//
// The plain `(sort, mi.id) > ($v, $id)` tuple comparison is only correct while
// the sort column cannot be NULL. Every sortable column except the mi.* ones
// reaches us through a LEFT JOIN (media_catalog, media_classifications), so it
// IS null whenever the provider has not matched the item - a fresh scan, a home
// video, anything TMDB cannot identify. Two things broke there, both found
// 2026-08-08 and both reproduced against a real Postgres:
//
//   - a row comparison involving NULL evaluates to NULL, not true, so those
//     items were silently DROPPED from every page after the first. Ascending,
//     the whole tail of the library simply vanished mid-scroll;
//   - the handler, having no value to encode for a NULL row, put an EMPTY
//     STRING in the cursor. Binding "" against a numeric column is `invalid
//     input syntax`, i.e. a 500 on ordinary data.
//
// So NULL is treated as a position in the ordering. That position is now LAST
// in BOTH directions, which is what mediaItemOrderBy pins with NULLS LAST and
// what this function must mirror exactly - a seek that disagrees with the
// ORDER BY skips rows or repeats a page forever.
//
// Last in both directions is also the only answer that is not absurd to a
// viewer: sorting a library by rating, descending, used to open on the eight
// films nobody has rated before the 8.7s (prod, 2026-09-05 - "trier par note ça
// marche pas"). An unrated item is not the best-rated item.
//
// An empty SortValue means "the previous row had no value" and is never bound,
// which is also what keeps the cast from happening. It stays unambiguous
// because every nullable sort key encodes non-empty for a present value
// (zero-padded number, RFC3339 date).
func mediaItemCursorSeek(sortField, sortOrder string, cursor shared.Cursor, args []any) (string, []any) {
	// mi.* columns come from the base table and are never NULL here, except the
	// episode index; everything else arrives through a LEFT JOIN and can be.
	nullable := sortField == indexNumberColumn ||
		(!strings.HasPrefix(sortField, "mi.") && sortField != effectiveAddedAt)
	atNullRow := nullable && cursor.SortValue == ""

	cmp := ">"
	if sortOrder == "DESC" {
		cmp = "<"
	}

	// Inside the trailing NULL block: only the rest of that block remains,
	// ordered by id in the same direction as the ORDER BY.
	if atNullRow {
		idIdx := len(args) + 1
		args = append(args, cursor.LastID)
		return fmt.Sprintf("(%s IS NULL AND mi.id %s $%d)", sortField, cmp, idIdx), args
	}

	vIdx := len(args) + 1
	args = append(args, cursor.SortValue, cursor.LastID)
	if !nullable {
		return fmt.Sprintf("((%s, mi.id) %s ($%d, $%d))", sortField, cmp, vIdx, vIdx+1), args
	}
	// The NULL block is still ahead (it is always last), so it has to be part of
	// what remains. Parenthesised as one term: AND binds tighter than OR, and
	// getting that wrong is how an earlier keyset query served the same page
	// forever.
	return fmt.Sprintf("((%s, mi.id) %s ($%d, $%d) OR %s IS NULL)", sortField, cmp, vIdx, vIdx+1, sortField), args
}

// mediaItemOrderBy renders the ordering shared by the cursor and non-cursor
// paths. NULLS LAST in both directions: Postgres would otherwise open a
// descending sort on the unrated items, and mediaItemCursorSeek is written
// against this exact placement.
func mediaItemOrderBy(sortField, sortOrder string) string {
	return fmt.Sprintf("%s %s NULLS LAST, mi.id %s", sortField, sortOrder, sortOrder)
}

func (r *MediaItemRepository) Count(ctx context.Context, f library.ListMediaItemsFilter) (int, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.Count")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	where, args := r.buildWhereClause(f)
	var count int
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, `SELECT COUNT(*) `+mediaItemFromJoins+where, args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("MediaItemRepo.Count: %w", err)
	}
	return count, nil
}

func (r *MediaItemRepository) List(ctx context.Context, f library.ListMediaItemsFilter) ([]*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.List")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	where, args := r.buildWhereClause(f)

	sortKey, sortField := resolveSortKey(f)
	sortOrder := "ASC"
	if strings.EqualFold(f.SortOrder, "desc") {
		sortOrder = "DESC"
	}

	// Cursor takes precedence over Offset. Reject cursors generated for a
	// different sort key - re-using them would produce undefined ordering.
	if f.Cursor.LastID != "" {
		if f.Cursor.SortField != sortKey {
			return nil, shared.ErrCursorMismatch
		}
		var seek string
		seek, args = mediaItemCursorSeek(sortField, sortOrder, f.Cursor, args)
		where = whereAnd(where, seek)
	}

	query := fmt.Sprintf("SELECT %s %s%s", mediaItemColumns, mediaItemFromJoins, where)

	switch {
	case f.Cursor.LastID != "":
		query += " ORDER BY " + mediaItemOrderBy(sortField, sortOrder)
	case f.AfterID != "" || f.KeysetByID:
		query += " ORDER BY mi.id ASC"
	default:
		// Same ordering as the cursor branch, or the first page an offset serves
		// would not agree with the pages a cursor serves after it.
		query += " ORDER BY " + mediaItemOrderBy(sortField, sortOrder)
	}

	limit := f.Limit
	if limit <= 0 || limit > DefaultListLimit {
		limit = DefaultListLimit
	}
	query += fmt.Sprintf(" LIMIT %d", limit)
	if f.Cursor.LastID == "" && f.Offset > 0 {
		query += fmt.Sprintf(" OFFSET %d", f.Offset)
	}

	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.List: %w", err)
	}
	defer rows.Close()

	var result []*library.MediaItem
	for rows.Next() {
		item, err := r.scanMediaItemFromRows(rows)
		if err != nil {
			return nil, fmt.Errorf("MediaItemRepo.List scan: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.List rows: %w", err)
	}
	return result, nil
}

func (r *MediaItemRepository) ListFilePaths(ctx context.Context, libraryID shared.LibraryID) (map[string]string, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.ListFilePaths")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mf.file_path
		 FROM media_items mi
		 INNER JOIN media_files mf ON mf.media_item_id = mi.id
		 WHERE mi.library_id = $1 AND mf.file_path <> ''`,
		libraryID,
	)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.ListFilePaths: %w", err)
	}
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, fmt.Errorf("MediaItemRepo.ListFilePaths scan: %w", err)
		}
		result[id] = path
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.ListFilePaths rows: %w", err)
	}
	return result, nil
}

// ListByLibraryID is the whole library, walked in keyset batches on mi.id: the
// scanner preloads it to match every file it finds against the rows it has,
// and a preload cut short recreated whatever lay past the cut - a series
// older than the newest ten thousand rows hit the unique fingerprint index
// on its second Create and the scan stopped there. Each batch carries its
// own query budget, so a large library on a slow disk is paced, not timed
// out as a whole.
func (r *MediaItemRepository) ListByLibraryID(ctx context.Context, libraryID shared.LibraryID) ([]*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.ListByLibraryID")
	defer span.End()
	var result []*library.MediaItem
	afterID := ""
	for {
		batch, err := r.listByLibraryIDAfter(ctx, libraryID, afterID, ListByLibraryIDBatchRows)
		if err != nil {
			return nil, err
		}
		result = append(result, batch...)
		if len(batch) < ListByLibraryIDBatchRows {
			return result, nil
		}
		afterID = string(batch[len(batch)-1].ID)
	}
}

func (r *MediaItemRepository) listByLibraryIDAfter(ctx context.Context, libraryID shared.LibraryID, afterID string, limit int) ([]*library.MediaItem, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE mi.library_id = $1 AND mi.id > $2 ORDER BY mi.id LIMIT $3", mediaItemColumns, mediaItemFromJoins),
		libraryID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.ListByLibraryID: %w", err)
	}
	defer rows.Close()
	var result []*library.MediaItem
	for rows.Next() {
		item, err := r.scanMediaItemFromRows(rows)
		if err != nil {
			return nil, fmt.Errorf("MediaItemRepo.ListByLibraryID scan: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.ListByLibraryID rows: %w", err)
	}
	return result, nil
}

// FindReplacedFile implements library.MediaItemCommandRepo: the row a file
// under a new name stands in for. An episode is matched on its season and
// number, a movie on its folder, parsed title and year; the row's own path is
// never f.Path (that is the path lookup's hit), and the oldest row wins when
// several qualify, so a repeated upgrade keeps following the same item. A
// file whose name carries no year matches on folder and title alone.
func (r *MediaItemRepository) FindReplacedFile(ctx context.Context, libraryID shared.LibraryID, parentID string, f library.ScannedFile) (*library.MediaItem, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.FindReplacedFile")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var (
		where string
		args  []any
	)
	switch {
	case f.Type == library.Episode && parentID != "" && f.Episode != nil:
		where = `mi.library_id = $1 AND mi.type = 'episode' AND mi.parent_id = $2 AND mi.index_number = $3
		         AND mf.file_path IS NOT NULL AND mf.file_path <> $4`
		args = []any{libraryID, parentID, *f.Episode, f.Path}
	case f.Type == library.MovieItem && f.Title != "":
		var year any
		if f.Year != nil {
			year = *f.Year
		}
		where = `mi.library_id = $1 AND mi.type = 'movie'
		         AND regexp_replace(mf.file_path, '/[^/]*$', '') = $2
		         AND lower(COALESCE(NULLIF(mi.scan_title, ''), mi.title)) = lower($3)
		         AND ($4::int IS NULL OR mc.year IS NOT DISTINCT FROM $4::int)
		         AND mf.file_path <> $5`
		args = []any{libraryID, filepath.Dir(f.Path), f.Title, year, f.Path}
	default:
		return nil, shared.ErrNotFound
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		fmt.Sprintf("SELECT %s %s WHERE %s ORDER BY mi.added_at ASC, mi.id ASC LIMIT 1", mediaItemColumns, mediaItemFromJoins, where), args...)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.FindReplacedFile: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if rerr := rows.Err(); rerr != nil {
			return nil, fmt.Errorf("MediaItemRepo.FindReplacedFile rows: %w", rerr)
		}
		return nil, shared.ErrNotFound
	}
	item, err := r.scanMediaItemFromRows(rows)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.FindReplacedFile scan: %w", err)
	}
	return item, nil
}

// scanListBatchSize is one page of the scan-time lists (ListScanSummaries,
// ListContainerInfo). A variable so a test can page a handful of rows.
var scanListBatchSize = 5000

// scanListBetweenBatches, when set, runs between two pages of a scan-time
// list: a test's seam for a catalog that changes while the list is read.
var scanListBetweenBatches func()

// ListScanSummaries reads the library in keyset pages (after the last id
// read, each page under its own deadline): a row deleted while the list is
// read must not slide the next page over a row that is still there, which
// an offset page does, and a large library must not spend one deadline on
// the whole walk.
func (r *MediaItemRepository) ListScanSummaries(ctx context.Context, libraryID shared.LibraryID) ([]library.MediaItemScanRow, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.ListScanSummaries")
	defer span.End()
	batchSize := scanListBatchSize
	var result []library.MediaItemScanRow
	after := ""
	for {
		batch, err := r.listScanSummariesBatch(ctx, libraryID, after, batchSize)
		if err != nil {
			return nil, fmt.Errorf("MediaItemRepo.ListScanSummaries: %w", err)
		}
		result = append(result, batch...)
		if len(batch) < batchSize {
			break
		}
		after = batch[len(batch)-1].ID
		if scanListBetweenBatches != nil {
			scanListBetweenBatches()
		}
	}
	return result, nil
}

func (r *MediaItemRepository) listScanSummariesBatch(ctx context.Context, libraryID shared.LibraryID, after string, limit int) ([]library.MediaItemScanRow, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id,
		        COALESCE(mf.file_path, ''),
		        COALESCE(mf.file_fingerprint, ''),
		        COALESCE(mf.file_size, 0),
		        COALESCE(mf.mod_time, '1970-01-01 00:00:00+00'::timestamptz),
		        COALESCE(mf.stream_probe_attempts, 0),
		        COALESCE(mf.stream_probe_version, 0),
		        COALESCE(mf.container_check_version, 0)
		 FROM media_items mi
		 LEFT JOIN media_files mf ON mf.media_item_id = mi.id
		 WHERE mi.library_id = $1 AND mi.id > $2 ORDER BY mi.id LIMIT $3`,
		libraryID, after, limit)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.listScanSummariesBatch: %w", err)
	}
	defer rows.Close()
	var result []library.MediaItemScanRow
	for rows.Next() {
		var row library.MediaItemScanRow
		if err := rows.Scan(&row.ID, &row.FilePath, &row.FileFingerprint, &row.FileSize, &row.ModTime, &row.StreamProbeAttempts, &row.StreamProbeVersion, &row.ContainerCheckVersion); err != nil {
			return nil, fmt.Errorf("MediaItemRepo.listScanSummariesBatch scan: %w", err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.listScanSummariesBatch rows: %w", err)
	}
	return result, nil
}

// SeriesAggregate walks the parent_id tree rooted at seriesID via a
// recursive CTE and sums the runtime of every episode it finds. Joined
// with media_files since duration_ms now lives there.
func (r *MediaItemRepository) SeriesAggregate(ctx context.Context, seriesID shared.MediaItemID) (library.SeriesAggregate, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.SeriesAggregate")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var agg library.SeriesAggregate
	var totalMs int64
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, `
		WITH RECURSIVE descendants AS (
		  SELECT id, parent_id, type FROM media_items WHERE id = $1
		  UNION ALL
		  SELECT m.id, m.parent_id, m.type FROM media_items m
		  INNER JOIN descendants d ON m.parent_id = d.id
		)
		SELECT
		  COALESCE(SUM(COALESCE(mf.duration_ms, 0)) FILTER (WHERE d.type = 'episode' AND mf.duration_ms > 0), 0) AS total_ms,
		  COUNT(*) FILTER (WHERE d.type = 'episode') AS episode_count,
		  COUNT(DISTINCT d.parent_id) FILTER (WHERE d.type = 'episode') AS season_count
		FROM descendants d
		LEFT JOIN media_files mf ON mf.media_item_id = d.id`,
		string(seriesID)).Scan(&totalMs, &agg.EpisodeCount, &agg.SeasonCount)
	if err != nil {
		return library.SeriesAggregate{}, fmt.Errorf("MediaItemRepo.SeriesAggregate: %w", err)
	}
	dur, derr := shared.NewDurationMs(totalMs)
	if derr != nil {
		return library.SeriesAggregate{}, fmt.Errorf("MediaItemRepo.SeriesAggregate: build duration: %w", derr)
	}
	agg.TotalDuration = dur
	return agg, nil
}

// SeriesFilesByIDs walks the parent_id tree under every given series or season
// in one recursive CTE and sums up the episode files it finds, per root. Episodes
// count at any depth, so one hung directly under its series is included and
// its series stands in for the season. Paths are compared bytewise ("C"): the
// common prefix of the smallest and largest is then common to all of them.
func (r *MediaItemRepository) SeriesFilesByIDs(ctx context.Context, seriesIDs []shared.MediaItemID) (map[shared.MediaItemID]library.SeriesFiles, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.SeriesFilesByIDs")
	defer span.End()
	out := make(map[shared.MediaItemID]library.SeriesFiles, len(seriesIDs))
	if len(seriesIDs) == 0 {
		return out, nil
	}
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	ids := make([]string, 0, len(seriesIDs))
	for _, id := range seriesIDs {
		ids = append(ids, string(id))
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `
		WITH RECURSIVE descendants AS (
		  SELECT id AS root, id, parent_id, type FROM media_items WHERE id = ANY($1) AND type IN ('series', 'season')
		  UNION ALL
		  SELECT d.root, m.id, m.parent_id, m.type FROM media_items m
		  INNER JOIN descendants d ON m.parent_id = d.id
		)
		SELECT
		  d.root,
		  COUNT(DISTINCT d.parent_id) AS seasons,
		  COUNT(*) AS episodes,
		  COALESCE(SUM(mf.file_size), 0) AS size,
		  MIN(mf.file_path COLLATE "C") AS min_path,
		  MAX(mf.file_path COLLATE "C") AS max_path
		FROM descendants d
		INNER JOIN media_files mf ON mf.media_item_id = d.id
		WHERE d.type = 'episode'
		GROUP BY d.root`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.SeriesFilesByIDs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var root, minPath, maxPath string
		var sf library.SeriesFiles
		if err := rows.Scan(&root, &sf.Seasons, &sf.Episodes, &sf.Size, &minPath, &maxPath); err != nil {
			return nil, fmt.Errorf("MediaItemRepo.SeriesFilesByIDs scan: %w", err)
		}
		sf.Folder = library.CommonFolder(minPath, maxPath)
		out[shared.MediaItemID(root)] = sf
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.SeriesFilesByIDs rows: %w", err)
	}
	return out, nil
}

// DescendantIDs walks the parent_id tree under id with the same recursive
// CTE as SeriesAggregate and returns every item it reaches, id excluded.
func (r *MediaItemRepository) DescendantIDs(ctx context.Context, id shared.MediaItemID) ([]shared.MediaItemID, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.DescendantIDs")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `
		WITH RECURSIVE descendants AS (
		  SELECT id FROM media_items WHERE parent_id = $1
		  UNION ALL
		  SELECT m.id FROM media_items m
		  INNER JOIN descendants d ON m.parent_id = d.id
		)
		SELECT id FROM descendants`, string(id))
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.DescendantIDs: %w", err)
	}
	defer rows.Close()
	var out []shared.MediaItemID
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("MediaItemRepo.DescendantIDs scan: %w", err)
		}
		out = append(out, shared.MediaItemID(d))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.DescendantIDs rows: %w", err)
	}
	return out, nil
}

func (r *MediaItemRepository) ListContainerInfo(ctx context.Context, libraryID shared.LibraryID) ([]library.MediaItemContainerRow, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.mediaitem.ListContainerInfo")
	defer span.End()
	// Keyset pages, each under its own deadline: see ListScanSummaries.
	batchSize := scanListBatchSize
	var result []library.MediaItemContainerRow
	after := ""
	for {
		batch, err := r.listContainerInfoBatch(ctx, libraryID, after, batchSize)
		if err != nil {
			return nil, fmt.Errorf("MediaItemRepo.ListContainerInfo: %w", err)
		}
		result = append(result, batch...)
		if len(batch) < batchSize {
			break
		}
		after = batch[len(batch)-1].ID
		if scanListBetweenBatches != nil {
			scanListBetweenBatches()
		}
	}
	return result, nil
}

func (r *MediaItemRepository) listContainerInfoBatch(ctx context.Context, libraryID shared.LibraryID, after string, limit int) ([]library.MediaItemContainerRow, error) {
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT id, parent_id, type FROM media_items WHERE library_id = $1 AND id > $2 ORDER BY id LIMIT $3`,
		libraryID, after, limit)
	if err != nil {
		return nil, fmt.Errorf("MediaItemRepo.listContainerInfoBatch: %w", err)
	}
	defer rows.Close()
	var result []library.MediaItemContainerRow
	for rows.Next() {
		var row library.MediaItemContainerRow
		var parentID *string
		if err := rows.Scan(&row.ID, &parentID, &row.Type); err != nil {
			return nil, fmt.Errorf("MediaItemRepo.listContainerInfoBatch scan: %w", err)
		}
		if parentID != nil {
			row.ParentID = *parentID
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("MediaItemRepo.listContainerInfoBatch rows: %w", err)
	}
	return result, nil
}
