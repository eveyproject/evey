package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"strings"

	"go.opentelemetry.io/otel/codes"
	"golang.org/x/sync/singleflight"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/pkg/bgtasks"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
	"github.com/eveyproject/evey/internal/pkg/tracing"
)

// compatCacheFormat versions the on-disk compat-download cache. Bump it when
// the produced bytes can change shape (audio codec/bitrate choice, muxer
// flags) so stale-format files are re-produced, not served. Orphans are
// reclaimed by the cache janitor, exactly like the remux cache.
//
// v2: the stereo fold got its matrix headroom (see
// domain/transcoding/audio_downmix.go). Every v1 file was produced by a fold
// that clipped, and a download keeps its samples forever - serving one from
// cache would hand out the defect the fix exists to remove.
const compatCacheFormat = "compat-v2"

// Concurrent production slots. Our client walks a season one episode at a
// time, but the singleflight only collapses repeats of the SAME item - N
// devices (or any API-key client) asking for N distinct items would otherwise
// mean N simultaneous ffmpeg runs on the weak-NAS target. Waiters queue
// inside produce and stay visibly "preparing".
const compatMaxConcurrentProductions = 2

// compatCacheName mirrors remuxCacheName: identity keyed on the item, the
// format version and the SOURCE FINGERPRINT (a replaced file yields a new
// name, so a stale variant is never served), hex-encoded so filepath.Join
// cannot escape the cache dir whatever the id contains.
func compatCacheName(itemID, fingerprint string) string {
	sum := sha256.Sum256([]byte(itemID + "\x00" + compatCacheFormat + "\x00" + fingerprint))
	return compatCacheFormat + "-" + hex.EncodeToString(sum[:]) + ".mkv"
}

// CompatTranscoder produces the phone-compatible variant of a media file
// (video/subs copied, audio re-encoded to stereo AAC). Satisfied by the
// ffmpeg driven adapter.
type CompatTranscoder interface {
	// durationMs is the source's play length, the denominator of the
	// permille the implementation reports through onProgress (nil = no
	// reports). A minutes-long production with no visible progress reads as
	// a hang on the client - it did in the field.
	TranscodeCompat(ctx context.Context, srcPath, dstPath string, durationMs int64, onProgress func(permille int)) error
}

// compatJob is the in-memory state of one production. "ready" is not a state
// here on purpose: the on-disk file IS the ready signal (it survives restarts,
// this map does not).
type compatJob struct {
	failed bool
	errMsg string
}

// compatServe implements the compat-download trio:
//
//	POST /api/v1/media/{id}/compat-download         -> start (or reuse) the production, 202
//	GET  /api/v1/media/{id}/compat-download/status  -> {"status": preparing|ready|failed|absent}
//	GET  /api/v1/media/{id}/compat-download         -> serve the finished MKV (Range OK)
//
// The split exists because the production is MINUTES of ffmpeg on the weak-NAS
// target - a blocking GET (the remux.mp4 shape) would sit on an open request
// past every proxy timeout. The client polls status, then downloads through
// the same guard set as the raw download.
type compatServe struct {
	libSvc        MediaItemGetter
	streams       StreamsByMediaGetter
	libraryAccess LibraryAccessChecker
	parental      ParentalChecker
	libLister     LibraryLister
	transcoder    CompatTranscoder
	// remuxer repackages a ready variant as MP4 for a player that opens no
	// Matroska (?container=mp4). Nil: that form is refused.
	remuxer  Remuxer
	cacheDir string // <transcoding cache>/compat
	baseURL  string
	group    singleflight.Group
	sem      chan struct{} // production slots, see compatMaxConcurrentProductions

	mu       sync.Mutex
	jobs     map[string]*compatJob // keyed by outPath
	progress map[string]int        // production permille, keyed by outPath
}

// StreamsByMediaGetter is the one method of MediaStreamsGetter this handler
// needs (the "is a transcode even necessary" check below).
type StreamsByMediaGetter interface {
	GetMediaStreams(ctx context.Context, mediaItemID string) ([]*domainlibrary.MediaStream, error)
}

func newCompatServe(libSvc MediaItemGetter, streams StreamsByMediaGetter, libraryAccess LibraryAccessChecker, parental ParentalChecker, libLister LibraryLister, transcoder CompatTranscoder, cacheRoot, baseURL string) *compatServe {
	bgtasks.Register("compat_download")
	return &compatServe{
		libSvc:        libSvc,
		streams:       streams,
		libraryAccess: libraryAccess,
		parental:      parental,
		libLister:     libLister,
		transcoder:    transcoder,
		cacheDir:      filepath.Join(cacheRoot, "compat"),
		baseURL:       baseURL,
		sem:           make(chan struct{}, compatMaxConcurrentProductions),
		jobs:          map[string]*compatJob{},
		progress:      map[string]int{},
	}
}

// transcodeUnnecessary decides whether a production would be pure waste: the
// client DECLARES the audio codecs it can render (?renderable=aac,mp3,...),
// and if the source already carries a track the client can play - or carries
// no audio at all - the server refuses to burn minutes of NAS CPU on it. The
// invariant is the owner's: the transcode must run when and ONLY when the
// device says it cannot play the file as it is. No declaration = the caller
// takes responsibility (our client always declares).
func (h *compatServe) transcodeUnnecessary(ctx context.Context, mediaID, renderableParam string) bool {
	if renderableParam == "" || h.streams == nil {
		return false
	}
	renderable := map[string]bool{}
	for c := range strings.SplitSeq(renderableParam, ",") {
		if c = strings.ToLower(strings.TrimSpace(c)); c != "" {
			renderable[c] = true
		}
	}
	if len(renderable) == 0 {
		return false
	}
	streams, err := h.streams.GetMediaStreams(ctx, mediaID)
	if err != nil {
		return false // unknowable is not "unnecessary" - let the production decide
	}
	hasAudio := false
	for _, s := range streams {
		if s == nil || s.StreamType != domainlibrary.Audio {
			continue
		}
		hasAudio = true
		if renderable[strings.ToLower(s.Codec)] {
			return true
		}
	}
	return !hasAudio
}

// resolve runs the shared guard set (the same ones the raw download enforces:
// token scope, library access, parental) and returns the item plus its cache
// path. A nil item means the response has already been written.
func (h *compatServe) resolve(w http.ResponseWriter, r *http.Request) (mediaID, srcPath, outPath string, durationMs int64, ok bool) {
	mediaID = r.PathValue("id")
	claims := HTTPClaimsFromContext(r.Context())

	// Same binding as the raw download: the token must be this media's, and a
	// syncplay guest may stream but never download.
	if !requireDownloadTokenBinding(w, r, mediaID) {
		return "", "", "", 0, false
	}
	item, err := h.libSvc.GetMediaItem(r.Context(), mediaID)
	if err != nil {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return "", "", "", 0, false
	}
	if !checkLibraryAccess(r.Context(), w, claims, item.LibraryID, h.libraryAccess) {
		return "", "", "", 0, false
	}
	if !checkParental(r.Context(), w, claims, item, h.parental) {
		return "", "", "", 0, false
	}
	if !checkPlayable(w, item) {
		return "", "", "", 0, false
	}
	if item.File == nil || item.File.Path == "" {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return "", "", "", 0, false
	}
	if h.libLister != nil && !pathWithinRoots(mediaRoots(r.Context(), h.libLister), item.File.Path) {
		slog.WarnContext(r.Context(), "compat-download: file path outside configured library roots",
			slog.String("media_id", mediaID), slog.String("path", item.File.Path))
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return "", "", "", 0, false
	}

	fingerprint := item.File.Fingerprint
	if fingerprint == "" {
		// The path is the library record's, never the request's: gosec's G703
		// taint started naming this line once a Range header reached a
		// streamed segment writer elsewhere in the package.
		if fi, statErr := os.Stat(item.File.Path); statErr == nil { //nolint:gosec // library path, see above
			fingerprint = fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().UnixNano())
		}
	}
	return mediaID, item.File.Path, filepath.Join(h.cacheDir, compatCacheName(string(item.ID), fingerprint)), item.File.Duration.Milliseconds(), true
}

func (h *compatServe) status(outPath string) (string, string, int) {
	if fi, err := os.Stat(outPath); err == nil && fi.Size() > 0 { //nolint:gosec // a hashed name under our cache dir, see compatCacheName
		return "ready", "", 1000
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if job, ok := h.jobs[outPath]; ok {
		if job.failed {
			return "failed", job.errMsg, 0
		}
		return "preparing", "", h.progress[outPath]
	}
	return "absent", "", 0
}

func writeCompatStatus(w http.ResponseWriter, code int, status, errMsg string, permille int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   status,
		"error":    errMsg,
		"permille": permille,
	})
}

// handlePrepare starts (or reports) the production. Idempotent: re-POSTing a
// preparing item answers 202, a ready one 200, and a failed one clears the
// failure and tries again (the operator fixed the disk, the client retries).
func (h *compatServe) handlePrepare(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracing.StartSpan(r.Context(), "http.media.CompatPrepare")
	defer span.End()
	r = r.WithContext(ctx)

	mediaID, srcPath, outPath, durationMs, ok := h.resolve(w, r)
	if !ok {
		span.SetStatus(codes.Error, "refused")
		return
	}
	if h.transcodeUnnecessary(r.Context(), mediaID, r.URL.Query().Get("renderable")) {
		writeCompatStatus(w, http.StatusOK, "unnecessary", "", 0)
		return
	}
	switch st, _, permille := h.status(outPath); st {
	case "ready":
		writeCompatStatus(w, http.StatusOK, "ready", "", 1000)
		return
	case "preparing":
		writeCompatStatus(w, http.StatusAccepted, "preparing", "", permille)
		return
	}

	h.mu.Lock()
	h.jobs[outPath] = &compatJob{}
	h.mu.Unlock()
	slog.InfoContext(r.Context(), "compat-download: production started",
		slog.String("media_id", mediaID), slog.String("src", srcPath))

	// Detached from the request on purpose: the phone that asked may drop off
	// Wi-Fi mid-production; the next poller still wants the file.
	go h.produce(context.WithoutCancel(ctx), mediaID, srcPath, outPath, durationMs)
	writeCompatStatus(w, http.StatusAccepted, "preparing", "", 0)
}

// recoverAsError turns a panic in a detached production into its error, so the
// job ends failed and retryable instead of crashing the process.
func recoverAsError(err *error) {
	if rec := recover(); rec != nil {
		slog.Error("download production panicked", slog.Any("panic", rec), slog.String("stack", string(debug.Stack())))
		*err = fmt.Errorf("production panicked: %v", rec)
	}
}

func (h *compatServe) produce(ctx context.Context, mediaID, srcPath, outPath string, durationMs int64) {
	done := bgtasks.Begin("compat_download", mediaID)
	defer done()
	_, err, _ := h.group.Do(outPath, func() (_ any, err error) {
		// Detached goroutine: a panic here would take the whole server down.
		defer recoverAsError(&err)
		if fi, statErr := os.Stat(outPath); statErr == nil && fi.Size() > 0 {
			return nil, nil
		}
		h.sem <- struct{}{}
		defer func() { <-h.sem }()
		if mkErr := os.MkdirAll(filepath.Dir(outPath), 0o755); mkErr != nil {
			return nil, mkErr
		}
		tmp := outPath + ".tmp"
		bestEffortRemove(tmp)
		onProgress := func(permille int) {
			h.mu.Lock()
			h.progress[outPath] = permille
			h.mu.Unlock()
		}
		if tErr := h.transcoder.TranscodeCompat(ctx, srcPath, tmp, durationMs, onProgress); tErr != nil {
			bestEffortRemove(tmp)
			return nil, tErr
		}
		return nil, os.Rename(tmp, outPath)
	})

	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.progress, outPath)
	if err != nil {
		slog.ErrorContext(ctx, "compat-download: production failed",
			slog.String("media_id", mediaID), slog.Any("err", err))
		h.jobs[outPath] = &compatJob{failed: true, errMsg: err.Error()}
		return
	}
	delete(h.jobs, outPath) // the file on disk is the durable "ready"
	slog.InfoContext(ctx, "compat-download: production finished",
		slog.String("media_id", mediaID), slog.String("path", outPath))
}

func (h *compatServe) handleStatus(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracing.StartSpan(r.Context(), "http.media.CompatStatus")
	defer span.End()
	r = r.WithContext(ctx)

	_, _, outPath, _, ok := h.resolve(w, r)
	if !ok {
		span.SetStatus(codes.Error, "refused")
		return
	}
	st, errMsg, permille := h.status(outPath)
	writeCompatStatus(w, http.StatusOK, st, errMsg, permille)
}

// handleServe streams the finished variant with the raw download's serving
// contract: attachment disposition, Range support, and the same served/refused
// observability (a compat download that never logs is the invisible-refusal
// class all over again).
func (h *compatServe) handleServe(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracing.StartSpan(r.Context(), "http.media.CompatServe")
	defer span.End()
	r = r.WithContext(ctx)

	mediaID, _, outPath, _, ok := h.resolve(w, r)
	if !ok {
		span.SetStatus(codes.Error, "refused")
		return
	}
	st, errMsg, permille := h.status(outPath)
	if st != "ready" {
		span.SetStatus(codes.Error, "not ready")
		writeCompatStatus(w, http.StatusConflict, st, errMsg, permille)
		return
	}
	ext, contentType := ".mkv", "application/octet-stream"
	if r.URL.Query().Get("container") == "mp4" {
		if h.remuxer == nil {
			span.SetStatus(codes.Error, "mp4 form unavailable")
			http.Error(w, `{"message":"unsupported container"}`, http.StatusUnsupportedMediaType)
			return
		}
		mp4Path := strings.TrimSuffix(outPath, ".mkv") + ".mp4"
		if err := h.ensureMP4(ctx, outPath, mp4Path); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "mp4 repackaging failed")
			slog.ErrorContext(ctx, "compat-download: mp4 repackaging failed", slog.String("media_id", mediaID), slog.Any("err", err))
			http.Error(w, `{"message":"error"}`, http.StatusInternalServerError)
			return
		}
		// The Matroska variant stays the source of the MP4: keep it as fresh.
		now := time.Now()
		if err := os.Chtimes(outPath, now, now); err != nil {
			slog.WarnContext(ctx, "compat-download: could not refresh the cached remux", slog.String("media_id", mediaID), slog.Any("err", err))
		}
		outPath, ext, contentType = mp4Path, ".mp4", "video/mp4"
	}
	f, err := os.Open(outPath)
	if err != nil {
		span.RecordError(err)
		logInternal(r.Context(), "compat-download: open output", err)
		http.Error(w, `{"message":"error"}`, http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		span.RecordError(err)
		logInternal(r.Context(), "compat-download: stat output", err)
		http.Error(w, `{"message":"error"}`, http.StatusInternalServerError)
		return
	}
	// The cache budget judges this file by its mtime: a fetch keeps it warm,
	// so a phone that comes back for the same film finds it instead of paying
	// a second production. Best effort - a failed touch only ages the file.
	now := time.Now()
	//nolint:errcheck // best-effort touch; a failure only ages the file in the budget's LRU
	_ = os.Chtimes(outPath, now, now)

	item, err := h.libSvc.GetMediaItem(r.Context(), mediaID)
	name := mediaID + ext
	if err == nil && item.Title != "" {
		name = sanitizeFilename(item.Title) + ext
	}
	setCORSHeaders(w, r, h.baseURL)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	slog.InfoContext(r.Context(), "download served",
		slog.String("component", "download"),
		slog.String("media_id", mediaID),
		slog.String("filename", name),
		slog.Bool("compat", true),
		slog.Int64("bytes", fi.Size()),
		slog.String("range", r.Header.Get("Range")),
		slog.String("client_ip", ratelimit.ClientIP(r)))
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

// ensureMP4 repackages the ready Matroska variant as MP4, once: concurrent
// requests share one run, and a client that leaves does not abort it for the
// others. The file is written aside and renamed, so a half-written MP4 is
// never served.
func (h *compatServe) ensureMP4(ctx context.Context, mkvPath, mp4Path string) error {
	if fi, err := os.Stat(mp4Path); err == nil && fi.Size() > 0 { //nolint:gosec // a hashed name under our cache dir, see compatCacheName
		return nil
	}
	_, err, _ := h.group.Do(mp4Path, func() (any, error) {
		if fi, statErr := os.Stat(mp4Path); statErr == nil && fi.Size() > 0 { //nolint:gosec // as above
			return nil, nil
		}
		// The same slots as the productions: a whole film is read and written.
		h.sem <- struct{}{}
		defer func() { <-h.sem }()
		tmp := mp4Path + ".tmp"
		bestEffortRemove(tmp)
		if err := h.remuxer.RemuxToMP4(context.WithoutCancel(ctx), mkvPath, tmp); err != nil {
			bestEffortRemove(tmp)
			return nil, err
		}
		if err := os.Rename(tmp, mp4Path); err != nil {
			bestEffortRemove(tmp)
			return nil, err
		}
		return nil, nil
	})
	return err
}
