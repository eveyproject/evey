package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/app/presence"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainplayback "github.com/eveyproject/evey/internal/domain/playback"
	shared "github.com/eveyproject/evey/internal/domain/shared"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
)

// The 2026-07-15 incident: a viewer watched a rainbow-garbled screen for
// minutes, then an endless spinner - and the server logs carried NOT ONE line
// about it. Everything the player knew (decode errors, recovery attempts,
// element-level MediaError) stayed in the browser console. This beacon is how
// a client-side playback failure becomes a server-side, searchable log line.
func postPlayerEvent(t *testing.T, logger *slog.Logger, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(body))
	req.SetPathValue("id", "media-1")
	rec := httptest.NewRecorder()
	playerEventHandler(logger)(rec, req)
	return rec
}

func TestPlayerEvent_LogsAClientErrorWithItsContext(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	rec := postPlayerEvent(t, logger, `{
		"type": "hls_media_error",
		"details": "bufferAppendError",
		"fatal": true,
		"code": 3,
		"variant": 2,
		"segment": 1023,
		"posSec": 3066.5,
		"state": "rs=4 buf=320.0-347.2 drop=12/2300 vis=visible"
	}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("no parseable log line was written: %v (raw=%q)", err, buf.String())
	}
	for field, want := range map[string]any{
		"media_id":  "media-1",
		"component": "player_client",
		"type":      "hls_media_error",
		"details":   "bufferAppendError",
		"fatal":     true,
		"level":     "WARN",
		// The snapshot is what tells a full buffer from an empty one.
		"state": "rs=4 buf=320.0-347.2 drop=12/2300 vis=visible",
	} {
		if got := line[field]; got != want {
			t.Fatalf("log field %q = %v, want %v (line=%v)", field, got, want, line)
		}
	}
	if got := line["seg"]; got != float64(1023) {
		t.Fatalf("log field seg = %v, want 1023", line["seg"])
	}
}

// Garbage in must never crash or pollute: no type -> 400, an unparseable body
// -> 400, and free-text fields are clamped so a hostile client cannot pump
// megabytes into the log files through this door.
func TestPlayerEvent_RejectsAndClamps(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	if rec := postPlayerEvent(t, logger, `{"details":"no type"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing type: status = %d, want 400", rec.Code)
	}
	if rec := postPlayerEvent(t, logger, `{not json`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: status = %d, want 400", rec.Code)
	}
	if rec := postPlayerEvent(t, logger, `{"type":"weird type; DROP TABLE"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("type outside [a-z0-9_]: status = %d, want 400", rec.Code)
	}
	if rec := postPlayerEvent(t, logger, `{"type":"x","details":"`+strings.Repeat("A", playerEventMaxBody)+`"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: status = %d, want 400", rec.Code)
	}

	buf.Reset()
	long := strings.Repeat("d", 500)
	if rec := postPlayerEvent(t, logger, `{"type":"audio_mode","details":"`+long+`"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("long-but-in-budget details: status = %d, want 204", rec.Code)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v", err)
	}
	if details, _ := line["details"].(string); len(details) > 200 {
		t.Fatalf("details logged at %d chars, want clamped to 200", len(details))
	}
}

// The cast receiver has no user JWT - its stream token (?token=, purpose=cast)
// is its whole identity. The route accepts it via streamAuth, and the handler
// must pin the beacon to the token's OWN media: a leaked cast token must not
// let anyone spray beacons onto arbitrary media ids (2026-07-26: the receiver
// telemetry that diagnoses TV-side cast deaths rides on this).
func postPlayerEventWithStreamToken(t *testing.T, logger *slog.Logger, pathMediaID, tokenMediaID string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/"+pathMediaID+"/player-event",
		strings.NewReader(`{"type":"cast_receiver_error","details":"code=905"}`))
	req.SetPathValue("id", pathMediaID)
	ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
		UserID:      "usr-cast",
		MediaItemID: shared.MediaItemID(tokenMediaID),
		Scope:       "stream",
		Cast:        true,
	})
	rec := httptest.NewRecorder()
	playerEventHandler(logger)(rec, req.WithContext(ctx))
	return rec
}

func TestPlayerEvent_StreamTokenBoundToItsOwnMedia(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	if rec := postPlayerEventWithStreamToken(t, logger, "media-1", "media-1"); rec.Code != http.StatusNoContent {
		t.Fatalf("matching token: status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v", err)
	}
	if line["media_id"] != "media-1" || line["type"] != "cast_receiver_error" {
		t.Fatalf("unexpected log line: %v", line)
	}

	buf.Reset()
	if rec := postPlayerEventWithStreamToken(t, logger, "media-OTHER", "media-1"); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-media token: status = %d, want 403", rec.Code)
	}
	if buf.Len() != 0 {
		t.Fatalf("cross-media beacon must not be logged, got %q", buf.String())
	}
}

// postPlayerEventAsClaims mirrors postPlayerEvent but injects JWT claims
// into the context, wiring the optional library/parental guard.
func postPlayerEventAsClaims(t *testing.T, logger *slog.Logger, claims *domainuser.Claims, opts ...PlayerEventOption) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(`{"type":"hls_fatal"}`))
	req.SetPathValue("id", "media-1")
	req = withHTTPClaims(req, claims)
	rec := httptest.NewRecorder()
	playerEventHandler(logger, opts...)(rec, req)
	return rec
}

// TestPlayerEvent_NoGuardWired_UnchangedBehavior proves the guard is a no-op
// until a caller wires WithPlayerEventLibraryGuard - the migration aid that
// keeps the beacon route working exactly as before server.go passes the new
// dependencies in.
func TestPlayerEvent_NoGuardWired_UnchangedBehavior(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	rec := postPlayerEventAsClaims(t, logger, &domainuser.Claims{UserID: "u1"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (no guard wired)", rec.Code)
	}
}

// TestPlayerEvent_LibraryAccessDenied_NotFound proves that once the guard is
// wired, a JWT holder without access to media-1's library can no longer push
// events onto it (previously: any valid JWT could target any media_id).
func TestPlayerEvent_LibraryAccessDenied_NotFound(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	media := newFakeMediaGetter()
	media.items["media-1"] = &domainlibrary.MediaItem{ID: "media-1", LibraryID: "lib-restricted"}
	guard := WithPlayerEventLibraryGuard(media, denyAll(), nil)

	rec := postPlayerEventAsClaims(t, logger, &domainuser.Claims{UserID: "attacker"}, guard)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (library access denied)", rec.Code)
	}
}

// TestPlayerEvent_LibraryAccessAllowed_NotBlocked is the anti-over-block
// guard: a caller with real access to the media's library must keep working.
func TestPlayerEvent_LibraryAccessAllowed_NotBlocked(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	media := newFakeMediaGetter()
	media.items["media-1"] = &domainlibrary.MediaItem{ID: "media-1", LibraryID: "lib-1"}
	guard := WithPlayerEventLibraryGuard(media, allowAll(), allowAllParental{})

	rec := postPlayerEventAsClaims(t, logger, &domainuser.Claims{UserID: "u1"}, guard)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (library access allowed)", rec.Code)
	}
}

// TestPlayerEvent_ParentalBlocked_NotFound proves the parental gate applies
// once wired: library access alone isn't enough for a kids profile pointed at
// an adult title.
func TestPlayerEvent_ParentalBlocked_NotFound(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	media := newFakeMediaGetter()
	media.items["media-1"] = &domainlibrary.MediaItem{ID: "media-1", LibraryID: "lib-1"}
	guard := WithPlayerEventLibraryGuard(media, allowAll(), alwaysBlockChecker{})

	rec := postPlayerEventAsClaims(t, logger, &domainuser.Claims{UserID: "kid", ProfileID: "kid-profile"}, guard)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (parental blocked)", rec.Code)
	}
}

// TestPlayerEvent_AdminBypassesParental mirrors checkParental's own admin
// bypass: an admin profile must not be blocked even by an always-block
// checker.
func TestPlayerEvent_AdminBypassesParental(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	media := newFakeMediaGetter()
	media.items["media-1"] = &domainlibrary.MediaItem{ID: "media-1", LibraryID: "lib-1"}
	guard := WithPlayerEventLibraryGuard(media, allowAll(), alwaysBlockChecker{})

	rec := postPlayerEventAsClaims(t, logger, &domainuser.Claims{UserID: "admin", IsAdmin: true}, guard)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (admin bypasses parental)", rec.Code)
	}
}

// TestPlayerEvent_StreamTokenBypassesGuardEvenWhenWired proves the cast
// receiver's stream-token path keeps working unchanged even once the
// claims-based guard is wired: the token's own media scope is the
// authorization, not the (absent) JWT claims.
func TestPlayerEvent_StreamTokenBypassesGuardEvenWhenWired(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	media := newFakeMediaGetter() // empty: a claims-based lookup would 404
	guard := WithPlayerEventLibraryGuard(media, denyAll(), alwaysBlockChecker{})

	// Construct the handler WITH the guard wired, deny-all/block-all - a
	// matching stream token must still pass, unaffected by either.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(`{"type":"cast_receiver_error"}`))
	req.SetPathValue("id", "media-1")
	ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
		UserID: "usr-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
	})
	rec2 := httptest.NewRecorder()
	playerEventHandler(logger, guard)(rec2, req.WithContext(ctx))
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (stream token bypasses the claims guard)", rec2.Code)
	}
}

// The admin log search must file these under where=player: that is where an
// operator investigating a playback incident already looks.
func TestClassify_PlayerClientComponentIsPlayer(t *testing.T) {
	where, _ := classifyLog("player_client", "player-client: playback error reported", "")
	if where != wherePlayer {
		t.Fatalf("where = %q, want %q", where, wherePlayer)
	}
}

// --- co-sender trigger ---

// --- cast presence + session touch (TV-driven now-playing) ----------------

type fakeCastPresence struct{ entries []presence.Entry }

func (f *fakeCastPresence) Touch(e presence.Entry) { f.entries = append(f.entries, e) }

type sessionTouch struct {
	profileID, mediaID string
	posMs              int64
}

func postCastBeaconWithPresence(t *testing.T, tr CastPresenceToucher, touch CastSessionTouch, eventType, body string, castToken bool) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(body))
	req.SetPathValue("id", "media-1")
	req.RemoteAddr = "192.168.1.42:51000"
	req.Header.Set("User-Agent", "Mozilla/5.0 (Fuchsia) CrKey/1.56")
	if castToken {
		ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
			UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
		})
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	playerEventHandler(logger,
		WithPlayerEventCastPresence(tr, func(context.Context, string) string { return "gravity" }),
		WithPlayerEventCastSession(touch),
	)(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}
}

// A TV liveness beacon must (1) surface the Chromecast as an online DEVICE of
// the casting user and (2) refresh the play session's position/updated_at -
// the phone that started the cast is frozen and its own signals are gone.
func TestPlayerEvent_CastBeaconTouchesPresenceAndSession(t *testing.T) {
	tr := &fakeCastPresence{}
	var touches []sessionTouch
	touch := func(_ context.Context, b CastBeacon) {
		touches = append(touches, sessionTouch{b.ProfileID, b.MediaItemID, b.PositionMs})
	}
	postCastBeaconWithPresence(t, tr, touch, "cast_receiver_alive", `{"type":"cast_receiver_alive","posSec":214.2}`, true)

	if len(tr.entries) != 1 {
		t.Fatalf("presence entries = %d, want 1", len(tr.entries))
	}
	e := tr.entries[0]
	if e.UserID != "usr-cast" || e.Username != "gravity" || e.ProfileID != "prof-cast" {
		t.Fatalf("presence identity = %+v", e)
	}
	if e.UserAgent != "EveyCast (Chromecast)" {
		t.Fatalf("presence UA = %q, want the EveyCast product UA", e.UserAgent)
	}
	if e.ClientIP != "192.168.1.42" {
		t.Fatalf("presence IP = %q", e.ClientIP)
	}
	if len(touches) != 1 || touches[0] != (sessionTouch{"prof-cast", "media-1", 214200}) {
		t.Fatalf("session touches = %+v", touches)
	}
}

// End-of-life beacons must not refresh presence or the session - a dying
// receiver is not an online device - and must END the session outright.
//
// They used to do nothing at all, on the reasoning that ageing out was the
// point. Ageing out is precisely what the alive beat prevented (it beats on a
// bare setInterval, through stalls, on a TV that is never really switched off),
// so the one moment the television announced its own death was the one moment
// the server threw away.
func TestPlayerEvent_CastEndBeaconsEndTheSession(t *testing.T) {
	for _, ev := range []string{"cast_receiver_shutdown", "cast_receiver_finished"} {
		t.Run(ev, func(t *testing.T) {
			tr := &fakeCastPresence{}
			var touches []sessionTouch
			var ended []sessionTouch
			touch := func(_ context.Context, b CastBeacon) {
				touches = append(touches, sessionTouch{b.ProfileID, b.MediaItemID, b.PositionMs})
			}
			end := func(_ context.Context, p, m string) { ended = append(ended, sessionTouch{p, m, 0}) }

			req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event",
				strings.NewReader(`{"type":"`+ev+`"}`))
			req.SetPathValue("id", "media-1")
			req.RemoteAddr = "192.168.1.42:51000"
			ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
				UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
			})
			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
			playerEventHandler(logger,
				WithPlayerEventCastPresence(tr, func(context.Context, string) string { return "gravity" }),
				WithPlayerEventCastSession(touch),
				WithPlayerEventCastSessionEnd(end),
			)(rec, req.WithContext(ctx))

			if len(ended) != 1 || ended[0] != (sessionTouch{"prof-cast", "media-1", 0}) {
				t.Fatalf("session ends = %+v, want one end for (prof-cast, media-1)", ended)
			}
			if len(tr.entries) != 0 || len(touches) != 0 {
				t.Fatalf("a dying receiver must not be refreshed (presence=%d touches=%d)", len(tr.entries), len(touches))
			}
		})
	}
}

// The end beacon carries no JWT bypass: only a cast stream token may end a
// session this way, or any authenticated client could end someone else's.
func TestPlayerEvent_CastEndBeaconIgnoresNonCastCallers(t *testing.T) {
	var ended []sessionTouch
	end := func(_ context.Context, p, m string) { ended = append(ended, sessionTouch{p, m, 0}) }
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event",
		strings.NewReader(`{"type":"cast_receiver_shutdown"}`))
	req.SetPathValue("id", "media-1")
	rec := httptest.NewRecorder()
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	playerEventHandler(logger, WithPlayerEventCastSessionEnd(end))(rec, req)
	if len(ended) != 0 {
		t.Fatalf("a non-cast caller must not end a session: %+v", ended)
	}
}

// Only a load may CREATE a session. An alive beat that could create one lets a
// stalled receiver rebuild the phantom row the reaper has just cleared - and on
// a television that never really switches off, that loop never ends.
func TestPlayerEvent_OnlyTheLoadBeaconMayCreateASession(t *testing.T) {
	for _, tc := range []struct {
		event string
		want  bool
	}{
		{"cast_receiver_loaded", true},
		{"cast_receiver_alive", false},
	} {
		t.Run(tc.event, func(t *testing.T) {
			var got []bool
			touch := func(_ context.Context, b CastBeacon) { got = append(got, b.AllowCreate) }
			req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event",
				strings.NewReader(`{"type":"`+tc.event+`","posSec":214.2}`))
			req.SetPathValue("id", "media-1")
			ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
				UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
			})
			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
			playerEventHandler(logger, WithPlayerEventCastSession(touch))(rec, req.WithContext(ctx))
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("%s allowCreate = %+v, want [%v]", tc.event, got, tc.want)
			}
		})
	}
}

// The phone's own beacons ride a JWT: no cast presence, no session touch (the
// RPC ReportProgress path already covers the phone).
func TestPlayerEvent_CastPresenceIgnoresNonCastCallers(t *testing.T) {
	tr := &fakeCastPresence{}
	var touches []sessionTouch
	touch := func(_ context.Context, b CastBeacon) {
		touches = append(touches, sessionTouch{b.ProfileID, b.MediaItemID, b.PositionMs})
	}
	postCastBeaconWithPresence(t, tr, touch, "cast_receiver_alive", `{"type":"cast_receiver_alive","posSec":10}`, false)
	if len(tr.entries) != 0 || len(touches) != 0 {
		t.Fatalf("JWT caller must not create cast presence (presence=%d touches=%d)", len(tr.entries), len(touches))
	}
}

// The alive beacon's RESPONSE carries the pending admin command: the receiver
// polls every 30s with it, so pause/stop/message reach the TV even when the
// phone that started the cast is frozen. Non-cast callers keep the bare 204.
func TestPlayerEvent_CastAliveBeaconCarriesPendingCommand(t *testing.T) {
	consume := func(_ context.Context, profileID, mediaID string) string {
		if profileID == "prof-cast" && mediaID == "media-1" {
			return "pause"
		}
		return ""
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event",
		strings.NewReader(`{"type":"cast_receiver_alive","posSec":10}`))
	req.SetPathValue("id", "media-1")
	req.RemoteAddr = "192.168.1.42:51000"
	ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
		UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
	})
	rec := httptest.NewRecorder()
	logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	playerEventHandler(logger, WithPlayerEventCastCommand(consume))(rec, req.WithContext(ctx))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 when a command is pending", rec.Code)
	}
	var body struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Command != "pause" {
		t.Fatalf("body = %q err=%v, want {\"command\":\"pause\"}", rec.Body.String(), err)
	}

	// No pending command: plain 204, exactly the pre-feature shape.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event",
		strings.NewReader(`{"type":"cast_receiver_alive"}`))
	req2.SetPathValue("id", "media-1")
	playerEventHandler(logger, WithPlayerEventCastCommand(func(context.Context, string, string) string { return "" }))(rec2, req2.WithContext(ctx))
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 without a pending command", rec2.Code)
	}
}

// The player's witness: a "played" report reaches the session of the caller's
// profile (a user JWT) or of the cast token's, and nothing is logged for it.
func TestPlayerEvent_PlayedReachesTheSession(t *testing.T) {
	type rec struct {
		profile, media string
		p              domainplayback.Played
	}
	var got []rec
	recorder := func(_ context.Context, profileID, mediaID, _ string, p domainplayback.Played) {
		got = append(got, rec{profileID, mediaID, p})
	}
	post := func(body string, castToken bool) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(body))
		req.SetPathValue("id", "media-1")
		ctx := req.Context()
		if castToken {
			ctx = context.WithValue(ctx, streamTokenCtxKey, &shared.StreamToken{
				UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
			})
		} else {
			ctx = context.WithValue(ctx, httpClaimsCtxKey{}, &domainuser.Claims{UserID: "usr-1", ProfileID: "prof-web"})
		}
		w := httptest.NewRecorder()
		var logs bytes.Buffer
		playerEventHandler(slog.New(slog.NewJSONHandler(&logs, nil)), WithPlayerEventPlayed(recorder))(w, req.WithContext(ctx))
		if w.Code == http.StatusNoContent && logs.Len() > 0 {
			t.Errorf("a played report is state, not an incident: logged %s", logs.String())
		}
		return w.Code
	}

	web := `{"type":"played","details":"{\"source\":\"hls\",\"videoCodec\":\"avc1.640028\",\"height\":1080,\"audioTrack\":1,\"audioCodec\":\"mp4a.40.2\",\"audioDecoder\":\"native\"}"}`
	if code := post(web, false); code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	cast := `{"type":"played","details":"{\"source\":\"hls\",\"audioTrack\":0,\"audioCodec\":\"ac-3\",\"audioDecoder\":\"wasm\"}"}`
	if code := post(cast, true); code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	if len(got) != 2 {
		t.Fatalf("got %d reports, want 2", len(got))
	}
	if got[0].profile != "prof-web" || got[0].p.AudioTrack != 1 || got[0].p.Height != 1080 || got[0].p.AudioDecoder != domainplayback.DecoderNative {
		t.Errorf("web report = %+v", got[0])
	}
	if got[1].profile != "prof-cast" || got[1].p.AudioDecoder != domainplayback.DecoderWasm || got[1].p.AudioTrack != 0 {
		t.Errorf("cast report = %+v", got[1])
	}

	// Outside the vocabulary: refused, never written.
	for _, bad := range []string{
		`{"type":"played","details":"not json"}`,
		`{"type":"played","details":"{\"source\":\"somewhere\"}"}`,
		`{"type":"played","details":"{\"source\":\"hls\",\"audioDecoder\":\"magic\"}"}`,
	} {
		if code := post(bad, false); code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", bad, code)
		}
	}
	if len(got) != 2 {
		t.Errorf("a refused report reached the session: %d reports", len(got))
	}
	// No track named: the session reads -1, not track 0.
	if code := post(`{"type":"played","details":"{\"source\":\"file\"}"}`, false); code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	if got[2].p.AudioTrack != -1 {
		t.Errorf("unnamed track = %d, want -1", got[2].p.AudioTrack)
	}
}

// A sender reporting a receiver that stopped answering is not fatal to the
// client, yet it is exactly the line an operator searches for after "the
// phone kept spinning": it must land at WARN like a fatal error, not drown
// among the INFO beacons.
func TestPlayerEvent_CastSenderStallIsAWarning(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	rec := postPlayerEvent(t, logger, `{
		"type": "cast_sender_stall",
		"details": "state=playing frozen=25s pos=3266",
		"fatal": false,
		"code": 0,
		"variant": 0,
		"segment": 0,
		"posSec": 3266
	}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("no parseable log line was written: %v (raw=%q)", err, buf.String())
	}
	if line["level"] != "WARN" || line["type"] != "cast_sender_stall" {
		t.Fatalf("level=%v type=%v, want WARN cast_sender_stall (line=%v)", line["level"], line["type"], line)
	}
}

// The paused flag has to survive the wire. It is the only thing separating a
// television somebody paused from one that is stuck, and if it were dropped in
// decoding, every pause would silently be read as a stall and reaped - with
// nothing anywhere to say why.
func TestPlayerEvent_CastBeaconCarriesThePausedFlag(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want bool
	}{
		{"paused", `{"type":"cast_receiver_alive","posSec":214.2,"paused":true}`, true},
		{"playing", `{"type":"cast_receiver_alive","posSec":214.2,"paused":false}`, false},
		// A receiver older than the flag sends no such field. It must decode to
		// false so the playhead alone decides, which is what shipped before -
		// the published receiver bundle lags the source, so this is live.
		{"receiver too old to send it", `{"type":"cast_receiver_alive","posSec":214.2}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []bool
			touch := func(_ context.Context, b CastBeacon) { got = append(got, b.Paused) }
			req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(tc.body))
			req.SetPathValue("id", "media-1")
			ctx := context.WithValue(req.Context(), streamTokenCtxKey, &shared.StreamToken{
				UserID: "usr-cast", ProfileID: "prof-cast", MediaItemID: "media-1", Scope: "stream", Cast: true,
			})
			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
			playerEventHandler(logger, WithPlayerEventCastSession(touch))(rec, req.WithContext(ctx))
			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("paused = %+v, want [%v]", got, tc.want)
			}
		})
	}
}

// The native players (ExoPlayer, AVPlayer) attach no CMCD to their segment
// fetches, so until 2026-10-08 the /admin/qoe device table only ever listed
// browsers. A qoe_sample beacon carries the CMCD string the app computed and
// lands in the QoE sink under the app's own device class - and never in the
// logs, where one sample every ten seconds would bury the incidents.
func TestPlayerEvent_QoESampleFeedsTheSinkUnderTheAppsDeviceClass(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	sink := &recordingQoESink{}

	body := `{"type":"qoe_sample","details":"bl=12400,br=4500,tb=8000,sf=h,st=v,ot=v,v=1,sid=\"sess-1\",bs,su","variant":2,"segment":0,"posSec":61.5}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/media/media-1/player-event", strings.NewReader(body))
	req.SetPathValue("id", "media-1")
	req.Header.Set("User-Agent", "EveyTV (Android TV 12; MiTV-AESP0)")
	req.RemoteAddr = "192.168.1.40:51234"
	req = withHTTPClaims(req, &domainuser.Claims{UserID: "u1"})
	rec := httptest.NewRecorder()
	playerEventHandler(logger, WithPlayerEventQoESink(sink))(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body=%s)", rec.Code, rec.Body.String())
	}
	if len(sink.events) != 1 {
		t.Fatalf("sink got %d events, want 1", len(sink.events))
	}
	evt := sink.events[0]
	if evt.UserID != "u1" || evt.MediaItemID != "media-1" || evt.VariantIdx != 2 {
		t.Fatalf("event identity = %+v", evt)
	}
	if evt.DeviceClass != "tv" || evt.RemoteIP != "192.168.1.40" {
		t.Fatalf("device_class=%q remote_ip=%q, want tv / 192.168.1.40", evt.DeviceClass, evt.RemoteIP)
	}
	p := evt.Payload
	if p.BufferLengthMs != 12400 || p.EncodedKbps != 4500 || p.TopBitrateKbps != 8000 || !p.BufferStarved || !p.Startup {
		t.Fatalf("payload = %+v", p)
	}
	if p.SessionID != "sess-1" || p.StreamingFormat != "h" || p.StreamType != "v" || p.ObjectType != "v" {
		t.Fatalf("session scope = %+v", p)
	}
	if buf.Len() != 0 {
		t.Fatalf("a QoE sample must not reach the logs, got: %s", buf.String())
	}
}

// Without a sink (QoE not wired) the sample is accepted and dropped, like a
// browser's CMCD on the segment path.
func TestPlayerEvent_QoESampleWithoutSinkIsDropped(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	rec := postPlayerEvent(t, logger, `{"type":"qoe_sample","details":"bl=1000,sf=h"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if buf.Len() != 0 {
		t.Fatalf("a QoE sample must not reach the logs, got: %s", buf.String())
	}
}

// A native decoder error reads as "MediaCodecVideoRenderer error, index=0,
// format=Format(...), format_supported=..." followed by its cause: 200 chars
// cut it before format_supported and the cause, the two facts that say why.
// An error keeps a longer budget, a routine event the short one.
func TestPlayerEvent_AnErrorKeepsItsWholeMessage(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	msg := "MediaCodecVideoRenderer error, index=0, format=Format(1, null, video/mp4, video/avc, avc1.640033, 35117824, und, [3840, 2160, 60.0, ColorInfo(Unset color space)]" + strings.Repeat(" padding", 30) + ", format_supported=NO_EXCEEDS_CAPABILITIES"
	body, _ := json.Marshal(map[string]any{"type": "native_player_error", "details": msg, "fatal": true})
	if rec := postPlayerEvent(t, logger, string(body)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v", err)
	}
	if got, _ := line["details"].(string); !strings.HasSuffix(got, "format_supported=NO_EXCEEDS_CAPABILITIES") {
		t.Fatalf("details cut at %d chars, the format support is lost: %q", len(got), got)
	}

	buf.Reset()
	huge, _ := json.Marshal(map[string]any{"type": "native_player_error", "details": strings.Repeat("e", 5000), "fatal": true})
	if rec := postPlayerEvent(t, logger, string(huge)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	line = map[string]any{}
	_ = json.Unmarshal(buf.Bytes(), &line)
	if got, _ := line["details"].(string); len(got) != playerEventErrorMaxDetail {
		t.Fatalf("an error's details logged at %d chars, want clamped to %d", len(got), playerEventErrorMaxDetail)
	}
}

// The native players send what the decoder failure was made of as fields, so
// a search can filter on the renderer or the format support instead of
// parsing a sentence.
func TestPlayerEvent_LogsTheStructuredDiagnosis(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	body := `{"type":"native_player_error","fatal":true,"posSec":2,"diag":{
		"renderer":"video","formatSupported":"NO_EXCEEDS_CAPABILITIES","decoder":"c2.vendor.avc.decoder",
		"mime":"video/avc","codecs":"avc1.640033","width":3840,"height":2160,"fps":60,"bitrateKbps":8000,
		"playMethod":"direct_play","causes":["Decoder init failed","` + strings.Repeat("c", 600) + `"]}}`
	if rec := postPlayerEvent(t, logger, body); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v", err)
	}
	d, ok := line["diag"].(map[string]any)
	if !ok {
		t.Fatalf("no diag group in %v", line)
	}
	for k, want := range map[string]any{
		"renderer": "video", "format_supported": "NO_EXCEEDS_CAPABILITIES", "decoder": "c2.vendor.avc.decoder",
		"mime": "video/avc", "codecs": "avc1.640033", "width": float64(3840), "height": float64(2160),
		"fps": float64(60), "bitrate_kbps": float64(8000), "play_method": "direct_play",
	} {
		if d[k] != want {
			t.Fatalf("diag.%s = %v, want %v", k, d[k], want)
		}
	}
	causes, _ := d["causes"].([]any)
	if len(causes) != 2 || causes[0] != "Decoder init failed" || len(causes[1].(string)) != playerEventMaxCause {
		t.Fatalf("causes = %v, want both, the long one clamped to %d", causes, playerEventMaxCause)
	}

	buf.Reset()
	if rec := postPlayerEvent(t, logger, `{"type":"native_player_error","fatal":true}`); rec.Code != http.StatusNoContent {
		t.Fatal("an event without diag stays accepted")
	}
	line = map[string]any{}
	_ = json.Unmarshal(buf.Bytes(), &line)
	if _, has := line["diag"]; has {
		t.Fatal("no diag sent, no diag group logged")
	}
}

// The launch report of the video decoders (level, frames, size-rate answers
// per codec) runs past 200 chars on a box with four codecs: it keeps the
// long budget, logged at INFO like any report.
func TestPlayerEvent_TheVideoCapsReportIsKeptWhole(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	report := "h264_level=51 max=4096x2304 10bit=hevc,vp9,av1"
	for _, c := range []string{"h264", "hevc", "vp9", "av1"} {
		report += " | " + c + " 4096x2304 2160p60=no 2160p30=yes 1080p60=yes"
	}
	body, _ := json.Marshal(map[string]any{"type": "video_caps", "details": report})
	if rec := postPlayerEvent(t, logger, string(body)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line: %v", err)
	}
	if line["details"] != report || line["level"] != "INFO" {
		t.Fatalf("video_caps logged as %v %q, want INFO and the whole %d-char report", line["level"], line["details"], len(report))
	}
}
