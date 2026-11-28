// Package musicbrainz fetches album covers via MusicBrainz (to IDENTIFY the
// release) then Cover Art Archive (for the IMAGE).
//
// Why this provider rather than a full-text search: MusicBrainz accepts a
// FIELD query (`artist:"..." AND releasegroup:"..."`) and returns a score. A
// full-text search falls back to the artist's most popular album when the
// requested title is not indexed, which is how the cover of Mixed Signals got
// stuck on two Neon Harbor albums. Here a bad match is ruled out by
// construction, not patched afterwards.
package musicbrainz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // DecodeConfig reads the JPEG header without decoding pixels
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/pkg/titlematch"
	"github.com/eveyproject/evey/internal/pkg/tracing"
	"golang.org/x/time/rate"
)

const (
	defaultMusicBrainzURL = "https://musicbrainz.org/ws/2"
	defaultCoverArtURL    = "https://coverartarchive.org"

	// MusicBrainz explicitly asks for an identifiable User-Agent and rejects
	// anonymous requests.
	userAgent = "Evey/1.0 ( https://github.com/eveyproject/evey )"

	defaultTimeout = 15 * time.Second

	// Number of candidate editions tried against Cover Art Archive before
	// falling back to the release-group image. Bounded: each attempt is a
	// network round trip, and the target is a modest NAS.
	maxReleaseCandidates = 4

	// An album cover is square. Cover Art Archive serves SCANS of physical
	// editions: a release-group's "front" image can be a cassette (measured:
	// 320x500 for From Nowhere), cropped in a square grid. A scan's
	// imprecision is tolerated, a non-cover format is not.
	minAspect = 0.85
	maxAspect = 1.18
)

// preferredFormats ranks the media whose cover is square by nature. Digital
// and CD editions carry the official artwork; vinyl and cassettes give scans
// with arbitrary proportions.
var preferredFormats = []string{"Digital Media", "CD"}

type AlbumArtFetcher struct {
	httpClient   *http.Client
	mbBaseURL    string
	caaBaseURL   string
	limiter      *rate.Limiter
	artSizeOrder []int
}

func NewAlbumArtFetcher(client *http.Client) *AlbumArtFetcher {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	return &AlbumArtFetcher{
		httpClient: client,
		mbBaseURL:  defaultMusicBrainzURL,
		caaBaseURL: defaultCoverArtURL,
		limiter:    rate.NewLimiter(rate.Every(time.Second), 1), // MusicBrainz demande <= 1 req/s
		artSizeOrder: []int{
			// 500 first: enough for a thumbnail and for the album page, and much
			// lighter than 1200 (measured on one scan: 352 KB versus 86).
			500, 1200,
		},
	}
}

// SetBaseURLsForTest redirects both APIs to test servers.
func (f *AlbumArtFetcher) SetBaseURLsForTest(musicbrainzURL, coverArtURL string) {
	f.mbBaseURL = musicbrainzURL
	f.caaBaseURL = coverArtURL
	f.limiter = rate.NewLimiter(rate.Inf, 1) // no one-second wait in tests
}

// Fetch returns the JPEG/PNG bytes of the cover for (artist, album), or
// os.ErrNotExist when no release matches or no image exists.
// NEVER returns the cover of another album: a placeholder is better.
func (f *AlbumArtFetcher) Fetch(ctx context.Context, artist, album string) ([]byte, string, error) {
	ctx, span := tracing.StartSpan(ctx, "musicbrainz.albumart.Fetch")
	defer span.End()

	if artist == "" || album == "" {
		return nil, "", os.ErrNotExist
	}

	groupID, err := f.findReleaseGroup(ctx, artist, album)
	if err != nil {
		return nil, "", err
	}

	// Editions first (official square cover), release-group as fallback.
	for _, releaseID := range f.candidateReleases(ctx, groupID) {
		if data, mime, ok := f.tryCoverArt(ctx, "release", releaseID); ok {
			return data, mime, nil
		}
	}
	if data, mime, ok := f.tryCoverArt(ctx, "release-group", groupID); ok {
		return data, mime, nil
	}
	return nil, "", os.ErrNotExist
}

// findReleaseGroup queries MusicBrainz by FIELDS and only keeps a
// release-group whose artist AND title really match.
func (f *AlbumArtFetcher) findReleaseGroup(ctx context.Context, artist, album string) (string, error) {
	// BROAD query, STRICT check. The queried title is stripped of its edition
	// suffix: a field search on
	// `releasegroup:"Song Of The Valley (Remastered 2025)"` returns NOTHING,
	// while the same album comes back with a score of 100 on
	// `releasegroup:"Song Of The Valley"` (measured against the real API). The
	// match is then checked against the FULL title, so widening the query does
	// not loosen the check.
	// Quotes delimit the value in the search syntax: those inside a title
	// would break the query.
	q := fmt.Sprintf(`artist:%q AND releasegroup:%q`, sanitizeTerm(artist), sanitizeTerm(baseTitle(album)))
	params := url.Values{
		"query": {q},
		"fmt":   {"json"},
		"limit": {"10"},
	}

	body, err := f.getJSON(ctx, f.mbBaseURL+"/release-group?"+params.Encode())
	if err != nil {
		return "", fmt.Errorf("musicbrainz: search release-group: %w", err)
	}
	var resp releaseGroupSearch
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("musicbrainz: decode search: %w", err)
	}

	for _, rg := range resp.ReleaseGroups {
		if rg.ID == "" || !titlematch.Equivalent(rg.Title, album) {
			continue
		}
		if !slices.ContainsFunc(rg.ArtistCredit, func(ac artistCredit) bool {
			return titlematch.SameName(ac.Name, artist)
		}) {
			continue
		}
		return rg.ID, nil
	}
	return "", os.ErrNotExist
}

// candidateReleases returns the release-group's editions whose medium carries
// a square cover, preferred formats first. An error here is not fatal: the
// caller falls back to the release-group image.
func (f *AlbumArtFetcher) candidateReleases(ctx context.Context, groupID string) []string {
	params := url.Values{
		"release-group": {groupID},
		"fmt":           {"json"},
		"inc":           {"media"},
		"limit":         {"50"},
	}
	body, err := f.getJSON(ctx, f.mbBaseURL+"/release?"+params.Encode())
	if err != nil {
		return nil
	}
	var resp releaseList
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil
	}

	var out []string
	for _, want := range preferredFormats {
		for _, r := range resp.Releases {
			if r.ID == "" || slices.Contains(out, r.ID) {
				continue
			}
			if slices.ContainsFunc(r.Media, func(m medium) bool { return m.Format == want }) {
				out = append(out, r.ID)
			}
			if len(out) >= maxReleaseCandidates {
				return out
			}
		}
	}
	return out
}

// tryCoverArt downloads the cover of a Cover Art Archive entity and rejects
// an image whose proportions are not those of a cover.
func (f *AlbumArtFetcher) tryCoverArt(ctx context.Context, entity, id string) ([]byte, string, bool) {
	for _, size := range f.artSizeOrder {
		u := fmt.Sprintf("%s/%s/%s/front-%d", f.caaBaseURL, entity, url.PathEscape(id), size)
		data, mime, err := f.getImage(ctx, u)
		if err != nil {
			continue // 404 = no image for this entity/size, keep going
		}
		if !plausibleCoverAspect(data) {
			continue
		}
		return data, mime, true
	}
	return nil, "", false
}

func plausibleCoverAspect(data []byte) bool {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height == 0 {
		// Unreadable header: ACCEPT rather than reject. This check exists to
		// rule out a cassette scan, not to act as an image validator -
		// refusing on an unknown format would lose valid covers for the wrong
		// reason.
		return true
	}
	ratio := float64(cfg.Width) / float64(cfg.Height)
	return ratio >= minAspect && ratio <= maxAspect
}

func (f *AlbumArtFetcher) getJSON(ctx context.Context, rawURL string) ([]byte, error) {
	if err := f.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	return f.do(ctx, rawURL, "application/json")
}

func (f *AlbumArtFetcher) getImage(ctx context.Context, rawURL string) ([]byte, string, error) {
	// Cover Art Archive is a different host from MusicBrainz and does not
	// impose the same rate: no one-second wait per image.
	data, err := f.do(ctx, rawURL, "image/*")
	if err != nil {
		return nil, "", err
	}
	return data, "image/jpeg", nil
}

func (f *AlbumArtFetcher) do(ctx context.Context, rawURL, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", userAgent)

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d for %s", resp.StatusCode, rawURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 10<<20))
}

// baseTitle strips parenthesised or bracketed groups at the END of a title,
// where edition notes live ("(Remastered 2025)", "(Deluxe Edition)",
// "[Explicit]"). Only used to widen the query; never use it to compare two
// titles, or an album gets confused with its sequel ("Volume (1)" and
// "Volume (2)" give the same base).
func baseTitle(album string) string {
	out := strings.TrimSpace(album)
	for {
		trimmed := false
		for _, pair := range [][2]string{{"(", ")"}, {"[", "]"}} {
			if !strings.HasSuffix(out, pair[1]) {
				continue
			}
			open := strings.LastIndex(out, pair[0])
			// A fully parenthesised title has no base: keep it as is.
			if open <= 0 {
				continue
			}
			out = strings.TrimSpace(out[:open])
			trimmed = true
		}
		if !trimmed || out == "" {
			break
		}
	}
	if out == "" {
		return strings.TrimSpace(album)
	}
	return out
}

// sanitizeTerm strips characters that have a meaning in MusicBrainz's Lucene
// search syntax, so a title cannot alter the structure of the query.
func sanitizeTerm(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`"\+-!(){}[]^~*?:/`, r) {
			return ' '
		}
		return r
	}, s)
}

type releaseGroupSearch struct {
	ReleaseGroups []struct {
		ID           string         `json:"id"`
		Title        string         `json:"title"`
		ArtistCredit []artistCredit `json:"artist-credit"`
	} `json:"release-groups"`
}

type artistCredit struct {
	Name string `json:"name"`
}

type releaseList struct {
	Releases []struct {
		ID    string   `json:"id"`
		Media []medium `json:"media"`
	} `json:"releases"`
}

type medium struct {
	Format string `json:"format"`
}
