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
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/id"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// historyProbeChunk bounds the probes of one query: a batch of 500 records
// carries up to three ids each.
const historyProbeChunk = 1000

// HistoryMatchRepository reads the libraries for the watch history import
// (historyimport.Matcher).
type HistoryMatchRepository struct {
	db *sql.DB
}

func NewHistoryMatchRepository(db *sql.DB) *HistoryMatchRepository {
	return &HistoryMatchRepository{db: db}
}

var _ historyimport.Matcher = (*HistoryMatchRepository)(nil)

// FindByProviderIDs answers each probe with every item of itemType carrying
// it. One jsonb containment per probe, served by the jsonb_path_ops GIN index
// on media_catalog.provider_ids, sent as one array per chunk.
func (r *HistoryMatchRepository) FindByProviderIDs(ctx context.Context, itemType string, probes []historyimport.ProviderID) (map[historyimport.ProviderID][]string, error) {
	out := map[historyimport.ProviderID][]string{}
	if len(probes) == 0 {
		return out, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.FindByProviderIDs")
	defer span.End()
	span.SetAttributes(attribute.String("item.type", itemType), attribute.Int("probes", len(probes)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	for start := 0; start < len(probes); start += historyProbeChunk {
		chunk := probes[start:min(start+historyProbeChunk, len(probes))]
		wanted := make(map[historyimport.ProviderID]bool, len(chunk))
		docs := make([]string, 0, len(chunk))
		for _, p := range chunk {
			b, err := json.Marshal(map[string]string{p.Key: p.Value})
			if err != nil {
				continue
			}
			wanted[p] = true
			docs = append(docs, string(b))
		}
		if err := r.findChunk(ctx, itemType, docs, wanted, out); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
	}
	return out, nil
}

func (r *HistoryMatchRepository) findChunk(ctx context.Context, itemType string, docs []string, wanted map[historyimport.ProviderID]bool, out map[historyimport.ProviderID][]string) error {
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mc.provider_ids
		   FROM media_catalog mc
		   JOIN media_items mi ON mi.id = mc.media_item_id
		  WHERE mi.type = $1
		    AND mc.provider_ids @> ANY($2::jsonb[])`,
		itemType, pq.Array(docs))
	if err != nil {
		return fmt.Errorf("HistoryMatchRepo.FindByProviderIDs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID string
		var raw []byte
		if err := rows.Scan(&itemID, &raw); err != nil {
			return fmt.Errorf("HistoryMatchRepo.FindByProviderIDs scan: %w", err)
		}
		var ids map[string]any
		if err := json.Unmarshal(raw, &ids); err != nil {
			continue
		}
		// Credit only the probes asked: the row carries other ids too.
		for k, v := range ids {
			s, ok := v.(string)
			if !ok {
				continue
			}
			p := historyimport.ProviderID{Key: k, Value: s}
			if wanted[p] {
				out[p] = append(out[p], itemID)
			}
		}
	}
	return rows.Err()
}

// TitleIndex lists every movie and series with its titles and year, read
// once per run so the title fallback is a map lookup.
func (r *HistoryMatchRepository) TitleIndex(ctx context.Context) ([]historyimport.TitleEntry, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.TitleIndex")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mi.type, mi.title, mi.original_title, COALESCE(mi.scan_title, ''), COALESCE(mc.year, 0)
		   FROM media_items mi
		   LEFT JOIN media_catalog mc ON mc.media_item_id = mi.id
		  WHERE mi.type IN ('movie', 'series')`)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryMatchRepo.TitleIndex: %w", err)
	}
	defer rows.Close()
	var out []historyimport.TitleEntry
	for rows.Next() {
		var e historyimport.TitleEntry
		if err := rows.Scan(&e.ID, &e.Type, &e.Title, &e.OriginalTitle, &e.ScanTitle, &e.Year); err != nil {
			return nil, fmt.Errorf("HistoryMatchRepo.TitleIndex scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// FileIndex lists every movie and episode file, read once per run: its path
// relative to the root of its library that contains it, its size, the item's
// provider ids and, for an episode, its series' (under a season or directly).
func (r *HistoryMatchRepository) FileIndex(ctx context.Context) ([]historyimport.FileEntry, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.FileIndex")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	fail := func(err error) ([]historyimport.FileEntry, error) {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryMatchRepo.FileIndex: %w", err)
	}
	roots, err := r.libraryRoots(ctx)
	if err != nil {
		return fail(err)
	}
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mi.library_id, mf.file_path, mf.file_size,
		        COALESCE(mc.provider_ids, '{}'::jsonb),
		        COALESCE(CASE WHEN mi.type = 'episode' AND p.type = 'series' THEN pc.provider_ids
		                      WHEN mi.type = 'episode' AND p.type = 'season' THEN gpc.provider_ids END, '{}'::jsonb)
		   FROM media_files mf
		   JOIN media_items mi ON mi.id = mf.media_item_id
		   LEFT JOIN media_catalog mc ON mc.media_item_id = mi.id
		   LEFT JOIN media_items p ON p.id = mi.parent_id
		   LEFT JOIN media_catalog pc ON pc.media_item_id = p.id
		   LEFT JOIN media_catalog gpc ON gpc.media_item_id = p.parent_id
		  WHERE mi.type IN ('movie', 'episode')`)
	if err != nil {
		return fail(err)
	}
	defer rows.Close()
	var out []historyimport.FileEntry
	for rows.Next() {
		var e historyimport.FileEntry
		var libID string
		var ids, showIDs []byte
		if err := rows.Scan(&e.MediaItemID, &libID, &e.Path, &e.Size, &ids, &showIDs); err != nil {
			return fail(err)
		}
		e.RelativePath = historyimport.RelativeToRoot(e.Path, roots[libID])
		e.IDs, e.ShowIDs = stringIDs(ids), stringIDs(showIDs)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return fail(err)
	}
	return out, nil
}

// libraryRoots is the root paths of each library.
func (r *HistoryMatchRepository) libraryRoots(ctx context.Context) (map[string][]string, error) {
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, `SELECT id, paths FROM libraries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var libID string
		var raw []byte
		if err := rows.Scan(&libID, &raw); err != nil {
			return nil, err
		}
		var paths []string
		if err := json.Unmarshal(raw, &paths); err == nil {
			out[libID] = paths
		}
	}
	return out, rows.Err()
}

// stringIDs keeps the string values of a provider_ids document.
func stringIDs(raw []byte) map[string]string {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	out := make(map[string]string, len(doc))
	for k, v := range doc {
		if s, ok := v.(string); ok && s != "" {
			out[k] = s
		}
	}
	return out
}

// EpisodesOf lists the numbered episodes of the series: those under a season
// row, and those hanging directly under the series.
func (r *HistoryMatchRepository) EpisodesOf(ctx context.Context, seriesIDs []string) ([]historyimport.EpisodeRef, error) {
	if len(seriesIDs) == 0 {
		return nil, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.EpisodesOf")
	defer span.End()
	span.SetAttributes(attribute.Int("series", len(seriesIDs)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT s.parent_id, e.id, s.index_number, e.index_number, false
		   FROM media_items e
		   JOIN media_items s ON s.id = e.parent_id AND s.type = 'season'
		  WHERE e.type = 'episode'
		    AND s.parent_id = ANY($1)
		    AND s.index_number IS NOT NULL AND e.index_number IS NOT NULL
		 UNION ALL
		 SELECT e.parent_id, e.id, 0, e.index_number, true
		   FROM media_items e
		  WHERE e.type = 'episode'
		    AND e.parent_id = ANY($1)
		    AND e.index_number IS NOT NULL`, pq.Array(seriesIDs))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryMatchRepo.EpisodesOf: %w", err)
	}
	defer rows.Close()
	var out []historyimport.EpisodeRef
	for rows.Next() {
		var e historyimport.EpisodeRef
		if err := rows.Scan(&e.SeriesID, &e.ID, &e.Season, &e.Episode, &e.Direct); err != nil {
			return nil, fmt.Errorf("HistoryMatchRepo.EpisodesOf scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// HistoryImportRepository stores the import mapping and the last report of
// each plugin (historyimport.MappingRepository and ReportRepository).
type HistoryImportRepository struct {
	db *sql.DB
}

func NewHistoryImportRepository(db *sql.DB) *HistoryImportRepository {
	return &HistoryImportRepository{db: db}
}

var (
	_ historyimport.MappingRepository = (*HistoryImportRepository)(nil)
	_ historyimport.ReportRepository  = (*HistoryImportRepository)(nil)
)

func (r *HistoryImportRepository) ListMapping(ctx context.Context, pluginID, sourceID string) ([]historyimport.MappingEntry, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ListMapping")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT source_user_id, source_user_name, user_id, profile_id
		   FROM plugin_history_user_map
		  WHERE plugin_id = $1 AND source_id = $2
		  ORDER BY source_user_name, source_user_id`, pluginID, sourceID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryImportRepo.ListMapping: %w", err)
	}
	defer rows.Close()
	out := []historyimport.MappingEntry{}
	for rows.Next() {
		var e historyimport.MappingEntry
		var userID, profileID string
		if err := rows.Scan(&e.SourceUserID, &e.SourceUserName, &userID, &profileID); err != nil {
			return nil, fmt.Errorf("HistoryImportRepo.ListMapping scan: %w", err)
		}
		e.UserID, e.ProfileID = shared.UserID(userID), shared.ProfileID(profileID)
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReplaceMapping swaps the whole mapping in one transaction (the ambient one
// when the caller holds it).
func (r *HistoryImportRepository) ReplaceMapping(ctx context.Context, pluginID, sourceID string, entries []historyimport.MappingEntry) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReplaceMapping")
	defer span.End()
	span.SetAttributes(attribute.Int("entries", len(entries)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	err := NewTxUnit(r.db).Do(ctx, func(ctx context.Context) error {
		ex := txFromCtx(ctx, r.db)
		if _, err := ex.ExecContext(ctx, `DELETE FROM plugin_history_user_map WHERE plugin_id = $1 AND source_id = $2`, pluginID, sourceID); err != nil {
			return err
		}
		if len(entries) == 0 {
			return nil
		}
		src := make([]string, len(entries))
		names := make([]string, len(entries))
		users := make([]string, len(entries))
		profiles := make([]string, len(entries))
		for i, e := range entries {
			src[i], names[i], users[i], profiles[i] = e.SourceUserID, e.SourceUserName, string(e.UserID), string(e.ProfileID)
		}
		_, err := ex.ExecContext(ctx,
			`INSERT INTO plugin_history_user_map (plugin_id, source_id, source_user_id, source_user_name, user_id, profile_id)
			 SELECT $1, $2, * FROM unnest($3::text[], $4::text[], $5::text[], $6::text[])`,
			pluginID, sourceID, pq.Array(src), pq.Array(names), pq.Array(users), pq.Array(profiles))
		return err
	})
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryImportRepo.ReplaceMapping: %w", err)
	}
	return nil
}

func (r *HistoryImportRepository) SaveReport(ctx context.Context, pluginID, sourceID string, rep historyimport.Report) error {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.SaveReport")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	body, err := json.Marshal(rep)
	if err != nil {
		return fmt.Errorf("HistoryImportRepo.SaveReport marshal: %w", err)
	}
	_, err = txFromCtx(ctx, r.db).ExecContext(ctx,
		`INSERT INTO plugin_history_import_reports (plugin_id, source_id, started_at, finished_at, report)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (plugin_id, source_id) DO UPDATE SET
		   started_at = EXCLUDED.started_at,
		   finished_at = EXCLUDED.finished_at,
		   report = EXCLUDED.report`,
		pluginID, sourceID, rep.StartedAt, rep.FinishedAt, body)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryImportRepo.SaveReport: %w", err)
	}
	return nil
}

// GetReport returns nil and no error when the source never ran.
func (r *HistoryImportRepository) GetReport(ctx context.Context, pluginID, sourceID string) (*historyimport.Report, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.GetReport")
	defer span.End()
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	var rep historyimport.Report
	var body []byte
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx,
		`SELECT started_at, finished_at, report FROM plugin_history_import_reports WHERE plugin_id = $1 AND source_id = $2`, pluginID, sourceID).
		Scan(&rep.StartedAt, &rep.FinishedAt, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryImportRepo.GetReport: %w", err)
	}
	if err := json.Unmarshal(body, &rep); err != nil {
		return nil, fmt.Errorf("HistoryImportRepo.GetReport unmarshal: %w", err)
	}
	return &rep, nil
}

// ItemTitles names the items of a preview: a film by its title, an episode
// with its series and numbers (season 0 for an episode without a season row).
func (r *HistoryMatchRepository) ItemTitles(ctx context.Context, ids []string) (map[string]historyimport.ItemTitle, error) {
	out := map[string]historyimport.ItemTitle{}
	if len(ids) == 0 {
		return out, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ItemTitles")
	defer span.End()
	span.SetAttributes(attribute.Int("items", len(ids)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx,
		`SELECT mi.id, mi.type, mi.title, COALESCE(mi.index_number, 0),
		        COALESCE(CASE WHEN p.type = 'season' THEN gp.title WHEN p.type = 'series' THEN p.title END, ''),
		        COALESCE(CASE WHEN p.type = 'season' THEN p.index_number END, 0)
		   FROM media_items mi
		   LEFT JOIN media_items p ON p.id = mi.parent_id
		   LEFT JOIN media_items gp ON gp.id = p.parent_id
		  WHERE mi.id = ANY($1)`, pq.Array(ids))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, fmt.Errorf("HistoryMatchRepo.ItemTitles: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var itemID, typ string
		var t historyimport.ItemTitle
		if err := rows.Scan(&itemID, &typ, &t.Title, &t.Episode, &t.SeriesTitle, &t.Season); err != nil {
			return nil, fmt.Errorf("HistoryMatchRepo.ItemTitles scan: %w", err)
		}
		t.Kind = historyimport.KindMovie
		if typ == "episode" {
			t.Kind = historyimport.KindEpisode
		} else {
			t.Episode, t.SeriesTitle, t.Season = 0, "", 0
		}
		out[itemID] = t
	}
	return out, rows.Err()
}

// historyStateChunk bounds the keys of one watch state query.
const historyStateChunk = 5000

// HistoryStateRepository reads and writes the watch states an import
// previews and applies (historyimport.WatchStates).
type HistoryStateRepository struct {
	db *sql.DB
}

func NewHistoryStateRepository(db *sql.DB) *HistoryStateRepository {
	return &HistoryStateRepository{db: db}
}

var _ historyimport.WatchStates = (*HistoryStateRepository)(nil)

// ReadStates reads the rows of the keys; forUpdate locks them, in key order so
// two lockers cannot deadlock, until the ambient transaction ends.
func (r *HistoryStateRepository) ReadStates(ctx context.Context, keys []historyimport.StateKey, forUpdate bool) (map[historyimport.StateKey]historyimport.WatchState, error) {
	out := map[historyimport.StateKey]historyimport.WatchState{}
	if len(keys) == 0 {
		return out, nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReadStates")
	defer span.End()
	span.SetAttributes(attribute.Int("keys", len(keys)), attribute.Bool("for_update", forUpdate))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	q := `SELECT w.profile_id, w.media_item_id, w.position_ms, w.completed, w.play_count, w.last_played_at
	        FROM watch_progress w
	        JOIN unnest($1::text[], $2::text[]) AS k(profile_id, media_item_id)
	          ON w.profile_id = k.profile_id AND w.media_item_id = k.media_item_id
	       ORDER BY w.profile_id, w.media_item_id`
	if forUpdate {
		q += ` FOR UPDATE OF w`
	}
	sorted := slices.Clone(keys)
	slices.SortFunc(sorted, func(a, b historyimport.StateKey) int {
		return cmp.Or(cmp.Compare(a.ProfileID, b.ProfileID), cmp.Compare(a.MediaItemID, b.MediaItemID))
	})
	for start := 0; start < len(sorted); start += historyStateChunk {
		chunk := sorted[start:min(start+historyStateChunk, len(sorted))]
		profiles := make([]string, len(chunk))
		items := make([]string, len(chunk))
		for i, k := range chunk {
			profiles[i], items[i] = string(k.ProfileID), k.MediaItemID
		}
		if err := r.readChunk(ctx, q, profiles, items, out); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return nil, err
		}
	}
	return out, nil
}

func (r *HistoryStateRepository) readChunk(ctx context.Context, q string, profiles, items []string, out map[historyimport.StateKey]historyimport.WatchState) error {
	rows, err := txFromCtx(ctx, r.db).QueryContext(ctx, q, pq.Array(profiles), pq.Array(items))
	if err != nil {
		return fmt.Errorf("HistoryStateRepo.ReadStates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var profile, item string
		st := historyimport.WatchState{Exists: true}
		if err := rows.Scan(&profile, &item, &st.PositionMs, &st.Completed, &st.PlayCount, &st.LastPlayedAt); err != nil {
			return fmt.Errorf("HistoryStateRepo.ReadStates scan: %w", err)
		}
		st.LastPlayedAt = st.LastPlayedAt.UTC()
		out[historyimport.StateKey{ProfileID: shared.ProfileID(profile), MediaItemID: item}] = st
	}
	return rows.Err()
}

// WriteStates sets the rows to exactly the given values, in the ambient
// transaction. Unlike WatchProgressRepository.UpsertMany nothing is merged:
// the values were resolved by the preview against the rows the caller locked.
func (r *HistoryStateRepository) WriteStates(ctx context.Context, updates, inserts []historyimport.StateRow) error {
	if len(updates) == 0 && len(inserts) == 0 {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.WriteStates")
	defer span.End()
	span.SetAttributes(attribute.Int("updates", len(updates)), attribute.Int("inserts", len(inserts)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	ex := txFromCtx(ctx, r.db)
	for start := 0; start < len(updates); start += historyStateChunk {
		chunk := updates[start:min(start+historyStateChunk, len(updates))]
		c := stateColumns(chunk, false)
		if _, err := ex.ExecContext(ctx,
			`UPDATE watch_progress w SET
			   position_ms = v.position_ms, completed = v.completed,
			   play_count = v.play_count, last_played_at = v.last_played_at
			  FROM unnest($1::text[], $2::text[], $3::bigint[], $4::boolean[], $5::bigint[], $6::timestamptz[])
			       AS v(profile_id, media_item_id, position_ms, completed, play_count, last_played_at)
			 WHERE w.profile_id = v.profile_id AND w.media_item_id = v.media_item_id`,
			pq.Array(c.profiles), pq.Array(c.items), pq.Array(c.positions), pq.BoolArray(c.completed),
			pq.Array(c.counts), pq.Array(c.lastPlayed)); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return fmt.Errorf("HistoryStateRepo.WriteStates update: %w", err)
		}
	}
	for start := 0; start < len(inserts); start += historyStateChunk {
		chunk := inserts[start:min(start+historyStateChunk, len(inserts))]
		c := stateColumns(chunk, true)
		res, err := ex.ExecContext(ctx,
			`INSERT INTO watch_progress (id, profile_id, media_item_id, position_ms, completed, play_count, last_played_at)
			 SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::bigint[], $5::boolean[], $6::bigint[], $7::timestamptz[])
			 ON CONFLICT (profile_id, media_item_id) DO NOTHING`,
			pq.Array(c.ids), pq.Array(c.profiles), pq.Array(c.items), pq.Array(c.positions), pq.BoolArray(c.completed),
			pq.Array(c.counts), pq.Array(c.lastPlayed))
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return fmt.Errorf("HistoryStateRepo.WriteStates insert: %w", err)
		}
		// A row that did not exist when locked could not be locked: one that
		// appeared since is a state the preview did not see.
		if n, err := res.RowsAffected(); err == nil && n != int64(len(chunk)) {
			return historyimport.ErrPreviewStale
		}
	}
	return nil
}

type stateCols struct {
	ids, profiles, items []string
	positions, counts    []int64
	completed            []bool
	lastPlayed           []time.Time
}

func stateColumns(rows []historyimport.StateRow, withIDs bool) stateCols {
	c := stateCols{
		profiles: make([]string, len(rows)), items: make([]string, len(rows)),
		positions: make([]int64, len(rows)), counts: make([]int64, len(rows)),
		completed: make([]bool, len(rows)), lastPlayed: make([]time.Time, len(rows)),
	}
	if withIDs {
		c.ids = make([]string, len(rows))
	}
	for i, r := range rows {
		if withIDs {
			c.ids[i] = id.New("wp-")
		}
		c.profiles[i], c.items[i] = string(r.Key.ProfileID), r.Key.MediaItemID
		c.positions[i], c.counts[i] = r.State.PositionMs, int64(r.State.PlayCount)
		c.completed[i], c.lastPlayed[i] = r.State.Completed, r.State.LastPlayedAt
	}
	return c
}
