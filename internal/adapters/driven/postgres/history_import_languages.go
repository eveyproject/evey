package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/lib/pq"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/eveyproject/evey/internal/app/historyimport"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// HistoryLanguageRepository reads and writes the profile languages a history
// import offers to apply (historyimport.ProfileLanguages).
type HistoryLanguageRepository struct {
	db *sql.DB
}

func NewHistoryLanguageRepository(db *sql.DB) *HistoryLanguageRepository {
	return &HistoryLanguageRepository{db: db}
}

var _ historyimport.ProfileLanguages = (*HistoryLanguageRepository)(nil)

// ReadLanguages reads the profile's language columns and preferences;
// forUpdate locks the row until the ambient transaction ends.
func (r *HistoryLanguageRepository) ReadLanguages(ctx context.Context, profileID shared.ProfileID, forUpdate bool) (historyimport.Languages, error) {
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.ReadLanguages")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)), attribute.Bool("for_update", forUpdate))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	q := `SELECT audio_languages, subtitle_languages, preferences FROM profiles WHERE id = $1`
	if forUpdate {
		q += ` FOR UPDATE`
	}
	var audio, subtitle []string
	var prefsJSON []byte
	err := txFromCtx(ctx, r.db).QueryRowContext(ctx, q, string(profileID)).
		Scan(pq.Array(&audio), pq.Array(&subtitle), &prefsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return historyimport.Languages{}, shared.ErrNotFound
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return historyimport.Languages{}, fmt.Errorf("HistoryLanguageRepo.ReadLanguages: %w", err)
	}
	// A preference map that is not an object of strings reads as none, as
	// the profile repository reads it.
	var prefs map[string]string
	if uerr := json.Unmarshal(prefsJSON, &prefs); uerr != nil {
		prefs = nil
	}
	return historyimport.EffectiveLanguages(audio, subtitle, prefs), nil
}

// WriteLanguages sets the non-empty languages in the column and the
// preference key, in the ambient transaction.
func (r *HistoryLanguageRepository) WriteLanguages(ctx context.Context, profileID shared.ProfileID, l historyimport.Languages) error {
	if l.Audio == "" && l.Subtitle == "" {
		return nil
	}
	ctx, span := tracing.StartSpan(ctx, "postgres.history_import.WriteLanguages")
	defer span.End()
	span.SetAttributes(attribute.String("profile.id", string(profileID)))
	ctx, cancel := withTimeout(ctx, defaultQueryTimeout)
	defer cancel()
	patch := map[string]string{}
	if l.Audio != "" {
		patch["audio_languages"] = l.Audio
	}
	if l.Subtitle != "" {
		patch["subtitle_languages"] = l.Subtitle
	}
	patchJSON, err := json.Marshal(patch)
	if err != nil {
		return fmt.Errorf("HistoryLanguageRepo.WriteLanguages marshal: %w", err)
	}
	// A preferences value that is not an object (a profile created with no
	// map stores JSON null) would turn into an array under ||.
	res, err := txFromCtx(ctx, r.db).ExecContext(ctx,
		`UPDATE profiles SET
		   audio_languages = CASE WHEN $2::text = '' THEN audio_languages ELSE ARRAY[$2::text] END,
		   subtitle_languages = CASE WHEN $3::text = '' THEN subtitle_languages ELSE ARRAY[$3::text] END,
		   preferences = (CASE WHEN jsonb_typeof(preferences) = 'object' THEN preferences ELSE '{}'::jsonb END) || $4::jsonb
		 WHERE id = $1`,
		string(profileID), l.Audio, l.Subtitle, string(patchJSON))
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return fmt.Errorf("HistoryLanguageRepo.WriteLanguages: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return shared.ErrNotFound
	}
	return nil
}
