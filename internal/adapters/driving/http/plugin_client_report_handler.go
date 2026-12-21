package httpapi

// plugin_client_report_handler.go - the front-end plugin budget report.
//
// A host page (web, phone, television) throttles or freezes a plugin that
// overruns its frame or script budget. That happens in the client, so the
// server would never know. The host posts one report per state change and it
// lands in the plugin's own log file, where the admin plugin card shows it.
// So does what a device draws for a plugin left to it (kind "ui"): its web
// module or its native surface, and why, said once and when it changes.
//
// Telemetry door: authenticated, rate-limited at the route, body capped,
// every field validated against a closed set or a numeric range.

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"

	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

const pluginClientReportMaxBody = 2 << 10

var (
	pluginReportSlotRe    = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)
	pluginReportVersionRe = regexp.MustCompile(`^[0-9A-Za-z.+-]{0,32}$`)
	pluginReportSurfaces  = map[string]bool{"tv": true, "mobile": true, "web": true}
	pluginReportStates    = map[string]bool{"throttled": true, "frozen": true, "ok": true}
	pluginReportActions   = map[string]bool{"steps": true, "raf": true, "freeze": true, "none": true}
	pluginReportUIs       = map[string]bool{"web": true, "native": true}
	// Why a device draws what it draws: its kind, its means, what it
	// measured, nothing against the module, or a host that draws frames only.
	pluginReportUIReasons = map[string]bool{"tv": true, "memory": true, "webgl": true, "saturation": true, "capable": true, "host": true}
	pluginReportJSRe      = regexp.MustCompile(`^[0-9A-Za-z.+_-]{0,64}$`)
)

type pluginClientReport struct {
	Kind            string   `json:"kind"`
	Surface         string   `json:"surface"`
	Slot            string   `json:"slot"`
	Version         string   `json:"version"`
	State           string   `json:"state"`
	FPS             *float64 `json:"fps"`
	BudgetFPS       *float64 `json:"budgetFps"`
	ScriptPct       *float64 `json:"scriptPct"`
	BudgetScriptPct *float64 `json:"budgetScriptPct"`
	Action          string   `json:"action"`
	WindowSec       *float64 `json:"windowSec"`
	// DidCrash is a renderer_gone report's only field: the page's browser
	// engine crashed (true) or the system killed it for memory (false).
	DidCrash *bool `json:"didCrash"`
	// A ui report: what the device draws for the plugin, why, and the
	// app's JavaScript bundle.
	UI        string `json:"ui"`
	Reason    string `json:"reason"`
	JSVersion string `json:"jsVersion"`
}

func inRange(v *float64, lo, hi float64) bool {
	return v != nil && *v >= lo && *v <= hi
}

// valid reports whether every field is present and inside its closed set or range.
func (b *pluginClientReport) valid() bool {
	if b.Kind == "renderer_gone" {
		return pluginReportSurfaces[b.Surface] &&
			pluginReportSlotRe.MatchString(b.Slot) &&
			pluginReportVersionRe.MatchString(b.Version) &&
			b.DidCrash != nil
	}
	if b.Kind == "ui" {
		return pluginReportSurfaces[b.Surface] &&
			pluginReportVersionRe.MatchString(b.Version) &&
			pluginReportUIs[b.UI] &&
			pluginReportUIReasons[b.Reason] &&
			pluginReportJSRe.MatchString(b.JSVersion)
	}
	return b.Kind == "budget" &&
		pluginReportSurfaces[b.Surface] &&
		pluginReportSlotRe.MatchString(b.Slot) &&
		pluginReportVersionRe.MatchString(b.Version) &&
		pluginReportStates[b.State] &&
		pluginReportActions[b.Action] &&
		inRange(b.FPS, 0, 240) && inRange(b.BudgetFPS, 0, 240) &&
		inRange(b.ScriptPct, 0, 100) && inRange(b.BudgetScriptPct, 0, 100) &&
		inRange(b.WindowSec, 1, 600)
}

func fmtReportNum(v *float64) string { return strconv.FormatFloat(*v, 'f', -1, 64) }

// registerPluginClientReportRoute mounts
//
//	POST /api/v1/plugins/{id}/client-report
func registerPluginClientReportRoute(mux *http.ServeMux, tokenGen domainuser.TokenGenerator, repo domainplugin.PluginRepository, plog domainplugin.PluginLogger, limiter *ratelimit.Limiter) {
	authMw := httpAuthMiddleware(tokenGen)
	mux.HandleFunc("POST /api/v1/plugins/{id}/client-report", authMw(ratelimit.MiddlewareFunc(limiter, func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var body pluginClientReport
		r.Body = http.MaxBytesReader(w, r.Body, pluginClientReportMaxBody)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"message":"unparseable plugin report"}`, http.StatusBadRequest)
			return
		}
		if !body.valid() {
			http.Error(w, `{"message":"invalid plugin report"}`, http.StatusBadRequest)
			return
		}
		pluginID := r.PathValue("id")
		if _, err := repo.GetByID(ctx, pluginID); err != nil {
			http.Error(w, `{"message":"plugin not found"}`, http.StatusNotFound)
			return
		}
		var userID string
		if claims := HTTPClaimsFromContext(ctx); claims != nil {
			userID = claims.UserID
		}

		if body.Kind == "renderer_gone" {
			// The page's engine died next to the app: on a television, the
			// trace of a widget that took the memory the video needed.
			cause := "killed by the system"
			if *body.DidCrash {
				cause = "crashed"
			}
			plog.WriteLog(pluginID, fmt.Sprintf("[WARN] client renderer gone: surface=%s slot=%s version=%s cause=%s user=%s",
				body.Surface, body.Slot, body.Version, cause, userID))
			slog.WarnContext(ctx, "plugin client renderer gone",
				slog.String("plugin_id", pluginID),
				slog.String("surface", body.Surface),
				slog.String("slot", body.Slot),
				slog.String("version", body.Version),
				slog.Bool("did_crash", *body.DidCrash),
				slog.String("user_id", userID))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if body.Kind == "ui" {
			plog.WriteLog(pluginID, fmt.Sprintf("[INFO] client ui: surface=%s version=%s ui=%s reason=%s js=%s user=%s",
				body.Surface, body.Version, body.UI, body.Reason, body.JSVersion, userID))
			slog.InfoContext(ctx, "plugin client ui",
				slog.String("plugin_id", pluginID),
				slog.String("surface", body.Surface),
				slog.String("version", body.Version),
				slog.String("ui", body.UI),
				slog.String("reason", body.Reason),
				slog.String("js_version", body.JSVersion),
				slog.String("user_id", userID))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		level, slogLevel := "WARN", slog.LevelWarn
		if body.State == "ok" {
			level, slogLevel = "INFO", slog.LevelInfo
		}
		// "[LEVEL] message" is the shape the admin log reader parses.
		plog.WriteLog(pluginID, fmt.Sprintf(
			"[%s] client budget: surface=%s slot=%s version=%s state=%s fps=%s budget=%s script=%s%% budgetScript=%s%% action=%s window=%ss user=%s",
			level, body.Surface, body.Slot, body.Version, body.State,
			fmtReportNum(body.FPS), fmtReportNum(body.BudgetFPS),
			fmtReportNum(body.ScriptPct), fmtReportNum(body.BudgetScriptPct),
			body.Action, fmtReportNum(body.WindowSec), userID))
		slog.Default().Log(ctx, slogLevel, "plugin client budget",
			slog.String("plugin_id", pluginID),
			slog.String("surface", body.Surface),
			slog.String("slot", body.Slot),
			slog.String("version", body.Version),
			slog.String("state", body.State),
			slog.Float64("fps", *body.FPS),
			slog.Float64("budget_fps", *body.BudgetFPS),
			slog.Float64("script_pct", *body.ScriptPct),
			slog.Float64("budget_script_pct", *body.BudgetScriptPct),
			slog.String("action", body.Action),
			slog.Float64("window_sec", *body.WindowSec),
			slog.String("user_id", userID))
		w.WriteHeader(http.StatusNoContent)
	})))
}
