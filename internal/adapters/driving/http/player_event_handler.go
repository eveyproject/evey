package httpapi

// player_event_handler.go - the client-side playback error beacon.
//
// A playback failure the PLAYER sees (a decode error painting the screen in
// coloured macroblocks, an hls.js recovery loop, an endless buffer stall) can
// leave the server logs completely blank: every segment request answered 200,
// nothing to log. A cast incident was diagnosed by inference because
// of exactly that blindness. This endpoint lets the player post what it saw,
// as one WARN line per event - searchable next to the ffmpeg/session lines it
// belongs with (where=player, filtered by media_id).
//
// It is a telemetry door, so it trusts nothing: auth'd, rate-limited at the
// route, body capped, type whitelisted to [a-z0-9_], free text clamped.
//
// It also carries the native apps' QoE samples (type qoe_sample): the phone
// and the television play through ExoPlayer/AVPlayer, which attach no CMCD to
// their segment fetches, so the /admin/qoe table only ever saw browsers. The
// app posts the CMCD string it computed itself and the sample lands in the
// same sink as a browser's segment request.

import (
	"context"
	"encoding/json"
	domainplayback "github.com/eveyproject/evey/internal/domain/playback"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/eveyproject/evey/internal/app/presence"
	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	"github.com/eveyproject/evey/internal/pkg/cmcd"
	eveymetrics "github.com/eveyproject/evey/internal/pkg/metrics"
	"github.com/eveyproject/evey/internal/pkg/network"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

const (
	// playerEventMaxBody bounds one beacon. The payload is a handful of short
	// fields plus, on an error, the native player's message and its causes;
	// anything bigger is not a player talking.
	playerEventMaxBody = 8 << 10
	// playerEventMaxDetail clamps free-text fields going into the logs.
	playerEventMaxDetail = 200
	// playerEventErrorMaxDetail is the budget of an error's details: a native
	// decoder error names the renderer and the whole format before its
	// format_supported verdict and its cause, past 200 chars.
	playerEventErrorMaxDetail = 2000
	// playerEventMaxCause clamps one entry of diag.causes, and
	// playerEventMaxCauses their count.
	playerEventMaxCause  = 300
	playerEventMaxCauses = 8
	// playerEventQoESample is the native apps' QoE beacon: Details carries a
	// CMCD string (bl=..., bs, su, sid="...") and the sample goes to the QoE
	// sink, not to the logs.
	playerEventQoESample = "qoe_sample"
	// playerEventVideoCaps is the native apps' launch report of their video
	// decoders (H.264 level, largest frames, size-rate answers per codec):
	// what a later decoder error is read against. It gets the long budget.
	playerEventVideoCaps = "video_caps"
	// playerEventDirectPlayRefused: a native player's demuxer refused the
	// file it was handed whole and the app asks again for a remux. Recorded
	// on the file (MediaFile.DirectPlayRefused) so no later device is handed
	// it whole either.
	playerEventDirectPlayRefused = "native_direct_play_refused"
	// playerEventQoEStartup / playerEventQoEStall / playerEventQoEFatal are
	// the player's own timeline: the time to the first frame, each stall
	// outside a seek with its length, and the moment it gave up with a short
	// error code. Recorded on the play session, not logged.
	playerEventQoEStartup = "qoe_startup"
	playerEventQoEStall   = "qoe_stall"
	playerEventQoEFatal   = "qoe_fatal"
	// playerEventMaxMarkPosSec bounds a mark's playhead: two days.
	playerEventMaxMarkPosSec = 48 * 3600
	// playerEventMaxSessionID bounds the session id a mark names.
	playerEventMaxSessionID = 64
)

// containerParseFailure mirrors the apps' playerErrorDiag rule: ExoPlayer's
// ParserException on media data ("... {contentIsMalformed=true, dataType=1}")
// or a container parsing error code. A manifest parse error (dataType=4) is
// not one: the file was never read.
var containerParseFailure = regexp.MustCompile(`contentIsMalformed=\w+, dataType=1\b|\bERROR_CODE_PARSING_CONTAINER_\w+`)

// DirectPlayRefusalRecorder stores a device's refusal on the media file.
type DirectPlayRefusalRecorder func(ctx context.Context, mediaItemID string) error

type playerEventBody struct {
	// Type names the event family (hls_fatal, hls_media_error,
	// video_element_error, ...). Required, [a-z0-9_], <= 40 chars.
	Type string `json:"type"`
	// Details carries the player's own error detail string
	// (e.g. hls.js data.details "bufferAppendError").
	Details string `json:"details"`
	// State is the player's snapshot at the event (readyState, buffered range
	// around the playhead, dropped frames, tab visibility, wasm audio leg): the
	// same stall reads differently with an empty buffer than with a full one.
	State string `json:"state,omitempty"`
	Fatal bool   `json:"fatal"`
	// Code is whatever numeric code the player had: an HTTP status for network
	// errors, a MediaError.code for element-level ones.
	Code    int     `json:"code"`
	Variant int     `json:"variant"`
	Segment int     `json:"segment"`
	PosSec  float64 `json:"posSec"`
	// Paused is the cast receiver's own player state on a liveness beat. It
	// separates a television someone paused - a human act, and proof of life
	// even with the playhead frozen - from one that is merely stuck and still
	// believes it is playing.
	//
	// Absent on any other beacon, and on a receiver predating the field,
	// where it decodes to false and the playhead alone decides. That fallback
	// is the safe one: a stall stays a stall.
	Paused bool `json:"paused,omitempty"`
	// Diag is a native player's failure taken apart: which renderer, the
	// format it was fed and whether it claimed to support it, the decoder,
	// the cause chain, how the stream was being played. Absent elsewhere.
	Diag *playerEventDiag `json:"diag,omitempty"`
	// SessionID is the play session a QoE mark (qoe_startup, qoe_stall,
	// qoe_fatal) belongs to, DurationMs its length, and ErrorCode a fatal
	// mark's short reason. Absent elsewhere.
	SessionID  string `json:"sessionId,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	ErrorCode  string `json:"errorCode,omitempty"`
}

// playerEventDiag is what a native player error is made of, as fields an
// operator can filter on.
type playerEventDiag struct {
	Renderer        string   `json:"renderer"` // video, audio, text
	FormatSupported string   `json:"formatSupported"`
	Decoder         string   `json:"decoder"`
	Mime            string   `json:"mime"`
	Codecs          string   `json:"codecs"`
	Width           int      `json:"width"`
	Height          int      `json:"height"`
	FPS             float64  `json:"fps"`
	BitrateKbps     int      `json:"bitrateKbps"`
	PlayMethod      string   `json:"playMethod"`
	ErrorCode       string   `json:"errorCode"`
	Causes          []string `json:"causes"`
}

// logAttr renders the diagnosis as one "diag" group, every string clamped.
func (d *playerEventDiag) logAttr() slog.Attr {
	causes := d.Causes
	if len(causes) > playerEventMaxCauses {
		causes = causes[:playerEventMaxCauses]
	}
	clamped := make([]string, len(causes))
	for i, c := range causes {
		clamped[i] = clampString(c, playerEventMaxCause)
	}
	return slog.Group("diag",
		slog.String("renderer", clampString(d.Renderer, playerEventMaxDetail)),
		slog.String("format_supported", clampString(d.FormatSupported, playerEventMaxDetail)),
		slog.String("decoder", clampString(d.Decoder, playerEventMaxDetail)),
		slog.String("mime", clampString(d.Mime, playerEventMaxDetail)),
		slog.String("codecs", clampString(d.Codecs, playerEventMaxDetail)),
		slog.Int("width", d.Width),
		slog.Int("height", d.Height),
		slog.Float64("fps", d.FPS),
		slog.Int("bitrate_kbps", d.BitrateKbps),
		slog.String("play_method", clampString(d.PlayMethod, playerEventMaxDetail)),
		slog.String("error_code", clampString(d.ErrorCode, playerEventMaxDetail)),
		slog.Any("causes", clamped),
	)
}

// playerEventDeps carries the optional library/parental guard for
// playerEventHandler. Left zero-valued, the handler behaves exactly as
// before (no media_id ownership check) - this is a deliberate migration
// aid: the guard only activates once a caller wires it via
// WithPlayerEventLibraryGuard, so adding it here cannot regress the beacon
// route before its production registration (server.go) is updated to pass
// the dependencies.
type playerEventDeps struct {
	media      mediaLibraryGetter
	libChecker LibraryAccessChecker
	parental   ParentalChecker

	// Cast presence + TV-driven session keepalive: during a cast
	// the PHONE carries ReportProgress, and an OEM freeze silences it - the
	// admin panel then loses the session (~2min reaper) and shows nobody
	// online while the TV plays on. The receiver's own beacons are the truth.
	castPresence    CastPresenceToucher
	resolveUsername func(ctx context.Context, userID string) string
	castSession     CastSessionTouch
	castSessionEnd  CastSessionEnd
	castCommand     CastCommandConsumer
	played          PlayedRecorder

	// qoe receives the native apps' qoe_sample beacons. Nil: the samples are
	// accepted and dropped, like a browser's CMCD when QoE is not wired.
	qoe appqoe.EventSink

	// qoeMarks receives the startup and stall marks. Nil: accepted and dropped.
	qoeMarks QoEMarkRecorder

	directPlayRefused DirectPlayRefusalRecorder

	// decoders remembers the app decoder checks the devices report, for the
	// stream verdict (see apptranscoding.DeviceDecoderMemory). Nil: ignored.
	decoders *apptranscoding.DeviceDecoderMemory
}

// PlayedRecorder records what a player reports it decodes onto the (profile,
// media) session (CommandService.RecordPlayed). Fire-and-forget by contract.
type PlayedRecorder func(ctx context.Context, profileID, mediaItemID, clientIP string, p domainplayback.Played)

// CastCommandConsumer hands the receiver the pending admin remote command of
// its session ("pause", "play", "stop", "message:<text>"), or "" when none.
// Destructive read - see playback.ConsumeCastCommand.
type CastCommandConsumer func(ctx context.Context, profileID, mediaItemID string) string

// CastPresenceToucher is the presence tracker's slice this handler needs.
type CastPresenceToucher interface {
	Touch(e presence.Entry)
}

// CastSessionTouch refreshes the active play session of (profile, media) from
// a receiver liveness beacon - position AND updated_at, so the stale-session
// reaper leaves a phone-orphaned cast alone. Fire-and-forget by contract.
//
// What the beat carries, and why each field matters, is on CastBeacon below.
type CastSessionTouch func(ctx context.Context, b CastBeacon)

// CastBeacon is one receiver liveness beat, as the session keepalive reads it.
// Mirrors playback.CastBeacon; cmd/evey maps between the two so this adapter
// keeps no dependency on the app package's types.
type CastBeacon struct {
	ProfileID   string
	MediaItemID string
	PositionMs  int64
	// AllowCreate: only cast_receiver_loaded may create a session.
	AllowCreate bool
	// Paused: the receiver reports a human paused it, which is proof of life
	// even with the playhead frozen.
	Paused bool
}

// CastSessionEnd ends the active play session of (profile, media) when the
// receiver announces its own death (cast_receiver_shutdown /
// cast_receiver_finished). Fire-and-forget by contract.
type CastSessionEnd func(ctx context.Context, profileID, mediaItemID string)

// PlayerEventOption configures playerEventHandler's optional dependencies.
type PlayerEventOption func(*playerEventDeps)

// WithPlayerEventCastPresence surfaces a beaconing cast receiver as an online
// DEVICE of the casting user ("EveyCast (Chromecast)" in the admin panel).
// resolveUsername maps the stream token's user id to a display name; nil or a
// blank result leaves the username empty.
func WithPlayerEventCastPresence(tr CastPresenceToucher, resolveUsername func(ctx context.Context, userID string) string) PlayerEventOption {
	return func(d *playerEventDeps) {
		d.castPresence = tr
		d.resolveUsername = resolveUsername
	}
}

// WithPlayerEventCastSession wires the TV-driven session keepalive.
func WithPlayerEventCastSession(touch CastSessionTouch) PlayerEventOption {
	return func(d *playerEventDeps) { d.castSession = touch }
}

// WithPlayerEventCastSessionEnd wires the receiver's end-of-life beacons to an
// immediate session end, instead of waiting on a silence the alive beat used to
// prevent.
func WithPlayerEventCastSessionEnd(end CastSessionEnd) PlayerEventOption {
	return func(d *playerEventDeps) { d.castSessionEnd = end }
}

// WithPlayerEventPlayed wires the player's witness (the "played" report).
func WithPlayerEventPlayed(rec PlayedRecorder) PlayerEventOption {
	return func(d *playerEventDeps) { d.played = rec }
}

// WithPlayerEventCastCommand makes the alive beacon's RESPONSE carry the
// pending admin command: the receiver polls every 30s with it, so the admin
// panel can pause/stop/message a cast whose phone is frozen.
func WithPlayerEventCastCommand(consume CastCommandConsumer) PlayerEventOption {
	return func(d *playerEventDeps) { d.castCommand = consume }
}

// QoEMarkRecorder appends a player mark to a play session of profileID on
// mediaItemID; false when the session is not that player's own.
type QoEMarkRecorder func(ctx context.Context, profileID, mediaItemID, sessionID string, m domainqoe.Mark) bool

// WithPlayerEventQoEMarks records the players' startup, stall and fatal marks
// on their session.
func WithPlayerEventQoEMarks(rec QoEMarkRecorder) PlayerEventOption {
	return func(d *playerEventDeps) { d.qoeMarks = rec }
}

// WithPlayerEventQoESink routes the qoe_sample beacons of the native players
// into the QoE sink, next to the browsers' CMCD segment requests.
func WithPlayerEventQoESink(sink appqoe.EventSink) PlayerEventOption {
	return func(d *playerEventDeps) { d.qoe = sink }
}

// WithPlayerEventLibraryGuard closes the "any JWT can push events onto an
// arbitrary media_id" gap: a JWT-authenticated caller must have library
// access to (and not be parental-blocked from) the media_id it reports on,
// exactly like the other handlers gated via checkLibraryAccess/checkParental.
// It does not apply to a stream-token caller (e.g. the cast receiver) -
// that token is already scoped to its own media_id, checked below.
// WithPlayerEventDirectPlayRefusal records a native player's refusal of the
// raw file on the catalog (see playerEventDirectPlayRefused).
func WithPlayerEventDirectPlayRefusal(rec DirectPlayRefusalRecorder) PlayerEventOption {
	return func(d *playerEventDeps) { d.directPlayRefused = rec }
}

// WithPlayerEventDecoderMemory feeds the devices' decoder checks to the
// memory the stream verdict reads.
func WithPlayerEventDecoderMemory(m *apptranscoding.DeviceDecoderMemory) PlayerEventOption {
	return func(d *playerEventDeps) { d.decoders = m }
}

func WithPlayerEventLibraryGuard(media mediaLibraryGetter, libChecker LibraryAccessChecker, parental ParentalChecker) PlayerEventOption {
	return func(d *playerEventDeps) {
		d.media = media
		d.libChecker = libChecker
		d.parental = parental
	}
}

// playerEventHandler accepts POST /api/v1/media/{id}/player-event and turns
// the body into one WARN log line. It never fails playback-side flows: the
// player fires and forgets.
func playerEventHandler(logger *slog.Logger, opts ...PlayerEventOption) http.HandlerFunc {
	if logger == nil {
		logger = slog.Default()
	}
	var deps playerEventDeps
	for _, opt := range opts {
		opt(&deps)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		mediaID := r.PathValue("id")
		if mediaID == "" {
			http.Error(w, `{"message":"missing media id"}`, http.StatusBadRequest)
			return
		}
		// A stream token (the cast receiver's only identity - it has no user
		// JWT) is pinned to its own media: a leaked token must not become a
		// door to spray beacons onto arbitrary media ids. The token itself IS
		// the authorization here (same model as the syncplay guest path), so
		// it skips the claims-based library/parental guard below.
		if st, ok := StreamTokenFromContext(r.Context()); ok && st != nil {
			if string(st.MediaItemID) != mediaID {
				http.Error(w, `{"message":"token not valid for this media"}`, http.StatusForbidden)
				return
			}
		} else if deps.media != nil {
			claims := HTTPClaimsFromContext(r.Context())
			item, err := deps.media.GetMediaItem(r.Context(), mediaID)
			if err != nil || item == nil {
				// Mirror checkLibraryAccess's not-found response so an unknown
				// media_id and one the caller can't see are indistinguishable.
				http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
				return
			}
			if !checkLibraryAccess(r.Context(), w, claims, item.LibraryID, deps.libChecker) {
				return
			}
			if !checkParental(r.Context(), w, claims, item, deps.parental) {
				return
			}
		}
		var body playerEventBody
		r.Body = http.MaxBytesReader(w, r.Body, playerEventMaxBody)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"message":"unparseable player event"}`, http.StatusBadRequest)
			return
		}
		if !validPlayerEventType(body.Type) {
			http.Error(w, `{"message":"type must be 1-40 chars of [a-z0-9_]"}`, http.StatusBadRequest)
			return
		}

		var userID string
		if claims := HTTPClaimsFromContext(r.Context()); claims != nil {
			userID = claims.UserID
		}
		// A QoE sample is a metric, not an incident: one every ten seconds
		// per native player would bury the admin log view it was made for.
		if body.Type == playerEventQoESample {
			recordQoESample(r, &deps, mediaID, userID, body)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// The player's startup, stall and fatal marks are the session's timeline.
		if body.Type == playerEventQoEStartup || body.Type == playerEventQoEStall || body.Type == playerEventQoEFatal {
			if !recordQoEMark(r, &deps, mediaID, body) {
				http.Error(w, `{"message":"invalid qoe mark"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// What the player decodes is state, not an incident: recorded on the
		// session, never logged.
		if body.Type == playerEventPlayed {
			if !recordPlayed(r, &deps, mediaID, body.Details) {
				http.Error(w, `{"message":"unparseable played report"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		recordDirectPlayRefusal(r, &deps, mediaID, body)
		deps.decoders.ObservePlayerEvent(userID, r.UserAgent(), body.Type, body.Details)
		notifyCastLiveness(r, &deps, mediaID, body.Type, body.PosSec, body.Paused)

		// Severity follows what the event IS. The route carries telemetry
		// (liveness beats every 30s, load/model/shutdown markers) alongside
		// genuine failures, and logging everything WARN drowned the admin log
		// view in fake errors - 27 on one healthy 10-minute cast.
		// WARN is reserved for what the player flags fatal or an explicit
		// error/fatal type; everything else is INFO, same component, so the
		// where=player filter still shows the full story in one place.
		logLine := logger.Info
		msg := "player-client: playback event reported"
		detailBudget := playerEventMaxDetail
		if body.Type == playerEventVideoCaps {
			detailBudget = playerEventErrorMaxDetail
		}
		// A receiver that stopped answering (cast_sender_stall) is an anomaly
		// worth the WARN level, like a fatal error: it is what an operator
		// searches for after "the phone kept spinning".
		if body.Fatal || strings.Contains(body.Type, "error") || strings.Contains(body.Type, "fatal") || strings.Contains(body.Type, "stall") {
			logLine = logger.Warn
			msg = "player-client: playback error reported"
			detailBudget = playerEventErrorMaxDetail
		}
		attrs := []any{
			// The component drives the admin log search's where=player filter:
			// an operator investigating an incident finds the client's view of
			// it right next to the server's ffmpeg/session lines.
			slog.String("component", "player_client"),
			slog.String("media_id", mediaID),
			slog.String("user_id", userID),
			slog.String("type", body.Type),
			slog.String("details", clampString(body.Details, detailBudget)),
			slog.String("state", clampString(body.State, playerEventMaxDetail)),
			slog.Bool("fatal", body.Fatal),
			slog.Int("code", body.Code),
			slog.Int("variant", body.Variant),
			slog.Int("seg", body.Segment),
			slog.Float64("pos_sec", body.PosSec),
			slog.String("device", clampString(r.UserAgent(), playerEventMaxDetail)),
		}
		if body.Diag != nil {
			attrs = append(attrs, body.Diag.logAttr())
		}
		logLine(msg, attrs...)
		// The alive beacon doubles as the TV's command poll: a pending admin
		// command rides back in the response body (200); the bare 204 stays
		// the answer everywhere else - including for the deployed receivers
		// that fire alive via sendBeacon and never read a response.
		if cmd := pendingCastCommand(r, &deps, mediaID, body.Type); cmd != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"command": cmd})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// recordQoESample turns a native player's qoe_sample beacon into the same QoE
// event a browser's CMCD segment request produces (transcode_vod_cmcd.go's
// ingestCMCD): Details is the CMCD string the app computed from its player
// (buffer ahead, stall since the last sample, startup, playing rung), Variant
// the rung's index on the ladder. The device class comes from the app's own
// User-Agent (EveyMobile, EveyTV), so the sample files under android/ios/tv.
func recordQoESample(r *http.Request, deps *playerEventDeps, mediaID, userID string, body playerEventBody) {
	if deps.qoe == nil {
		return
	}
	payload := cmcd.Parse(body.Details)
	eveymetrics.QoEIngestEvents.Inc()
	deps.qoe.Record(appqoe.Event{
		UserID:      userID,
		MediaItemID: mediaID,
		VariantIdx:  body.Variant,
		SegmentIdx:  body.Segment,
		DeviceClass: appqoe.DeviceClassOf(r.UserAgent(), r.Header.Get(appqoe.ClientHeader)),
		RemoteIP:    appqoe.RemoteIP(r.RemoteAddr),
		Payload:     payload,
	})
}

// castEndOfLifeEvents are the beacons the receiver sends as it dies. It stops
// its own heartbeat on each of them (MEDIA_FINISHED, SHUTDOWN, pagehide), so
// they are the earliest honest end of a cast - and the only one that ever
// arrives when the sender phone is already gone.
func isCastEndOfLife(eventType string) bool {
	return eventType == "cast_receiver_shutdown" || eventType == "cast_receiver_finished"
}

// notifyCastLiveness turns a receiver liveness beacon (loaded/alive, cast
// stream token only) into (1) a presence touch - the Chromecast shows up as an
// online device of the casting user - and (2) a play-session refresh, so the
// now-playing panel keeps tracking a cast whose phone froze. The phone's own
// JWT beacons are excluded - its RPCs cover it.
//
// End-of-life beacons END the session here. They used to touch nothing, on the
// reasoning that aging out was the point; but the alive beat made aging out
// impossible, so the receiver's own announcement of death was the one signal
// being thrown away. Presence is deliberately NOT touched for them: a dying
// receiver is not an online device.
func notifyCastLiveness(r *http.Request, deps *playerEventDeps, mediaID, eventType string, posSec float64, paused bool) {
	if isCastEndOfLife(eventType) {
		if deps.castSessionEnd == nil {
			return
		}
		st, ok := StreamTokenFromContext(r.Context())
		if !ok || st == nil || !st.Cast || st.UserID == "" {
			return
		}
		deps.castSessionEnd(r.Context(), string(st.ProfileID), mediaID)
		return
	}
	if eventType != "cast_receiver_loaded" && eventType != "cast_receiver_alive" {
		return
	}
	st, ok := StreamTokenFromContext(r.Context())
	if !ok || st == nil || !st.Cast || st.UserID == "" {
		return
	}
	if deps.castPresence != nil {
		username := ""
		if deps.resolveUsername != nil {
			username = deps.resolveUsername(r.Context(), string(st.UserID))
		}
		clientIP := ""
		if ip := network.ClientIP(r); ip != nil {
			clientIP = ip.String()
		}
		deps.castPresence.Touch(presence.Entry{
			UserID:    string(st.UserID),
			Username:  username,
			ProfileID: string(st.ProfileID),
			ClientIP:  clientIP,
			// A product UA the online panel maps to a TV chip, like the mobile
			// and TV apps' own UAs - the receiver's raw CrKey string would
			// render as a desktop Chrome on Linux.
			UserAgent: presence.CastReceiverUserAgent,
		})
	}
	if deps.castSession != nil && posSec > 0 {
		// Only a load may create a session; an alive beat may merely refresh one
		// - see CastBeacon.
		deps.castSession(r.Context(), CastBeacon{
			ProfileID:   string(st.ProfileID),
			MediaItemID: mediaID,
			PositionMs:  int64(posSec * 1000),
			AllowCreate: eventType == "cast_receiver_loaded",
			Paused:      paused,
		})
	}
}

// playerEventPlayed is the player's report of what it decodes, a JSON
// playedReport in Details.
const playerEventPlayed = "played"

// playedReport is the wire form of a "played" report.
type playedReport struct {
	Source       string `json:"source"`
	VideoCodec   string `json:"videoCodec"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	AudioTrack   *int   `json:"audioTrack"`
	AudioCodec   string `json:"audioCodec"`
	AudioDecoder string `json:"audioDecoder"`
}

// playedFieldMax bounds every string of a report: codec names and enum
// values, never prose.
const playedFieldMax = 40

// recordPlayed hands a "played" report to the session. The profile is the
// caller's (a user JWT) or the cast stream token's. false: the report does
// not parse or names a value outside the vocabulary.
func recordPlayed(r *http.Request, deps *playerEventDeps, mediaID, details string) bool {
	var rep playedReport
	if err := json.Unmarshal([]byte(details), &rep); err != nil {
		return false
	}
	switch rep.Source {
	case domainplayback.PlayedHLS, domainplayback.PlayedFile:
	default:
		return false
	}
	switch rep.AudioDecoder {
	case "", domainplayback.DecoderNative, domainplayback.DecoderWasm:
	default:
		return false
	}
	for _, f := range []string{rep.VideoCodec, rep.AudioCodec} {
		if len(f) > playedFieldMax || strings.ContainsAny(f, "\r\n") {
			return false
		}
	}
	if rep.Width < 0 || rep.Height < 0 || rep.Width > 16384 || rep.Height > 16384 {
		return false
	}
	p := domainplayback.Played{
		Source: rep.Source, VideoCodec: rep.VideoCodec, Width: rep.Width, Height: rep.Height,
		AudioTrack: -1, AudioCodec: rep.AudioCodec, AudioDecoder: rep.AudioDecoder,
	}
	if rep.AudioTrack != nil && *rep.AudioTrack >= 0 && *rep.AudioTrack < 1000 {
		p.AudioTrack = *rep.AudioTrack
	}
	if deps.played == nil {
		return true
	}
	profileID := ""
	if st, ok := StreamTokenFromContext(r.Context()); ok && st != nil {
		profileID = string(st.ProfileID)
	} else if claims := HTTPClaimsFromContext(r.Context()); claims != nil {
		profileID = claims.ProfileID
	}
	if profileID == "" {
		return true
	}
	deps.played(r.Context(), profileID, mediaID, ratelimit.ClientIP(r), p)
	return true
}

// recordQoEMark validates a startup, stall or fatal mark and records it on the
// caller's own session. false: the mark itself is malformed. A session that is
// not the caller's is dropped in silence (the store refuses it), like a mark
// that arrives with QoE not wired.
func recordQoEMark(r *http.Request, deps *playerEventDeps, mediaID string, body playerEventBody) bool {
	if body.SessionID == "" || len(body.SessionID) > playerEventMaxSessionID || !validMarkSessionID(body.SessionID) {
		return false
	}
	if body.DurationMs < 0 || body.DurationMs > domainqoe.MaxMarkDuration.Milliseconds() || body.PosSec < 0 || body.PosSec > playerEventMaxMarkPosSec {
		return false
	}
	// The players' own floor (@evey/client qoeMarks MIN_STALL_MS), held here too: a
	// shorter wait is a segment boundary, not a stall.
	if body.Type == playerEventQoEStall && body.DurationMs < domainqoe.MinStallDuration.Milliseconds() {
		return false
	}
	// A fatal mark names its reason with a short code; a code on any other
	// mark, or a free-text one, is not a mark.
	if body.Type == playerEventQoEFatal {
		if !domainqoe.ValidFatalCode(body.ErrorCode) {
			return false
		}
	} else if body.ErrorCode != "" {
		return false
	}
	if deps.qoeMarks == nil {
		return true
	}
	profileID := ""
	if st, ok := StreamTokenFromContext(r.Context()); ok && st != nil {
		profileID = string(st.ProfileID)
	} else if claims := HTTPClaimsFromContext(r.Context()); claims != nil {
		profileID = claims.ProfileID
	}
	if profileID == "" {
		return true
	}
	kind := domainqoe.MarkStall
	switch body.Type {
	case playerEventQoEStartup:
		kind = domainqoe.MarkStartup
	case playerEventQoEFatal:
		kind = domainqoe.MarkFatal
	}
	deps.qoeMarks(r.Context(), profileID, mediaID, body.SessionID, domainqoe.Mark{
		Kind:       kind,
		At:         time.Now(),
		DurationMs: body.DurationMs,
		PositionMs: int64(body.PosSec * 1000),
		Code:       body.ErrorCode,
	})
	return true
}

// validMarkSessionID: the play session ids are [A-Za-z0-9_-].
func validMarkSessionID(s string) bool {
	for _, c := range s {
		allowed := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
		if !allowed {
			return false
		}
	}
	return true
}

// pendingCastCommand consumes the session's remote command for a cast
// receiver's liveness beacon; every other caller gets "" (the phone's own
// RPC consume path already serves it).
func pendingCastCommand(r *http.Request, deps *playerEventDeps, mediaID, eventType string) string {
	if deps.castCommand == nil || (eventType != "cast_receiver_alive" && eventType != "cast_receiver_loaded") {
		return ""
	}
	st, ok := StreamTokenFromContext(r.Context())
	if !ok || st == nil || !st.Cast {
		return ""
	}
	return deps.castCommand(r.Context(), string(st.ProfileID), mediaID)
}

func validPlayerEventType(t string) bool {
	if len(t) == 0 || len(t) > 40 {
		return false
	}
	for _, c := range t {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_':
		default:
			return false
		}
	}
	return true
}

func clampString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// recordDirectPlayRefusal keeps what a device learnt the hard way: the server
// judges the refusal itself (a direct play, a container the demuxer could
// not parse) rather than taking the event's word for it, so a beacon can only
// move a file from handed over whole to remuxed, never anything else.
func recordDirectPlayRefusal(r *http.Request, deps *playerEventDeps, mediaID string, body playerEventBody) {
	if deps.directPlayRefused == nil || body.Type != playerEventDirectPlayRefused || body.Diag == nil {
		return
	}
	if body.Diag.PlayMethod != "direct_play" || !containerParseFailure.MatchString(body.Details) {
		return
	}
	if err := deps.directPlayRefused(r.Context(), mediaID); err != nil {
		slog.WarnContext(r.Context(), "player-client: direct play refusal not recorded",
			slog.String("media_id", mediaID), slog.Any("err", err))
		return
	}
	slog.InfoContext(r.Context(), "player-client: direct play refused by the device, the file is remuxed from now on",
		slog.String("media_id", mediaID), slog.String("device", clampString(r.UserAgent(), playerEventMaxDetail)))
}
