package main

import (
	"context"
	"github.com/eveyproject/evey/internal/pkg/demo"

	domainplayback "github.com/eveyproject/evey/internal/domain/playback"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"

	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/eveyproject/evey/internal/adapters/driven/ffmpeg"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"

	"github.com/eveyproject/evey/internal/adapters/driven/ociregistry"
	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
	httpapi "github.com/eveyproject/evey/internal/adapters/driving/http"
	appcast "github.com/eveyproject/evey/internal/app/chromecast"
	appdlna "github.com/eveyproject/evey/internal/app/dlna"
	appplayback "github.com/eveyproject/evey/internal/app/playback"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	"github.com/eveyproject/evey/internal/app/updatecheck"
	"github.com/eveyproject/evey/internal/config"
	"github.com/eveyproject/evey/internal/domain/shared"
	eveymetrics "github.com/eveyproject/evey/internal/pkg/metrics"
	"github.com/eveyproject/evey/internal/pkg/network"
	"github.com/eveyproject/evey/internal/pkg/quickconnecthub"
	"github.com/eveyproject/evey/internal/pkg/ratelimit"
)

// quickConnectPollPerMinute bounds the Quick Connect status poll per client
// IP: a TV polls every 3 s (20/min), three of them behind one NAT still fit.
const quickConnectPollPerMinute = 60

// refreshPerMinute bounds the silent session renewal per client IP: every
// device of a household renewing at once after a restart fits, a flood does not.
const refreshPerMinute = 60

// buildHTTPHandler also returns the plan's decider the HTTP pipeline owns, for
// the gRPC GetStreamInfo built before it (main binds it with SetPlaybackDecider).
func buildHTTPHandler(gwMux http.Handler, deps *appDeps, cfg *config.Config, startTime time.Time, logDir string, ctx context.Context, qcHub *quickconnecthub.Hub) (http.Handler, apptranscoding.PlaybackDecider, error) {
	mux := http.NewServeMux()

	// Read live: Admin -> Remote Access can change the list while serving.
	ratelimit.SetTrustedProxySource(cfg.EffectiveTrustedProxies)

	loginRL := ratelimit.New(cfg.Server.LoginRateLimitMax)
	globalRL := ratelimit.New(cfg.Server.GlobalRateLimitMax)
	// Per-profile streaming limiter: deliberately generous. A profile streaming
	// even on several devices with heavy seeking stays far below this; the
	// ceiling only cuts a cheap-request FLOOD (404s, cache hits). burst 600 +
	// 1200/min refill (20/s) leaves wide headroom over legitimate use (~20-60
	// req/min steady per profile) while a flood of hundreds/s is throttled.
	streamingRL := ratelimit.NewWithBurst(600, 1200.0)
	adminHeavyRL := ratelimit.NewWithBurst(10, 10.0)
	adminWriteRL := ratelimit.New(30)
	passwordResetRL := ratelimit.New(5)
	oidcLoginRL := ratelimit.New(10)
	// Quick Connect POLLING (the television asking every 3 s whether the phone
	// has approved its code) is not a login attempt: the code it carries is
	// the long unguessable one the TV was handed, and the answer is "pending"
	// until a logged-in user approves. It used to share LoginRL, whose prod
	// default (10/min) refused every other poll of one TV. Sized
	// from the poll cadence, the same on every environment, no knob: a few
	// televisions behind one NAT fit, a flood does not.
	quickConnectPollRL := ratelimit.New(quickConnectPollPerMinute)
	refreshRL := ratelimit.New(refreshPerMinute)
	// Snapshot/frame extraction spawns one ffmpeg per request: burst covers an
	// admin thumbnail grid, the 1/s refill caps sustained spawn abuse.
	snapshotRL := ratelimit.NewWithBurst(30, 60.0)
	// Subtitle extraction falls back to exec.CommandContext'ing ffmpeg whenever
	// mkvgo's fast path can't shortcut the container (.avi/.ts/.mov, damaged
	// EBML) - one fork per request, same cost as a snapshot, so it shares the
	// identical ceiling instead of the generous global limiter.
	subtitleRL := ratelimit.NewWithBurst(30, 60.0)
	// The sync preview is a LOOP, not a one-off: an operator watches a clip,
	// nudges the candidate offset, watches again, a dozen times before the ear
	// settles. Sharing adminHeavyRL's burst of 10 refilling at 10/min meant the
	// tool ran out of budget mid-judgement and refused with "too many requests"
	// - and, because that limiter is shared, took trickplay generation and the
	// search reindex down with it. Its own bucket: a burst that covers a whole
	// session of nudging, a refill of one render every two seconds. Each render
	// is still one ffmpeg, and the procfork budget is what caps concurrency.
	syncPreviewRL := ratelimit.NewWithBurst(40, 30.0)
	// Trickplay (manifest + sprite images) only reads disk/DB, no fork - far
	// cheaper than subtitle/snapshot. Burst of 120 covers loading a full
	// storyboard sprite sheet while scrubbing; refill still caps a flood.
	trickplayRL := ratelimit.NewWithBurst(120, 240.0)
	// Subtitle search/download call the provider on the operator's API key and
	// spend its per-day download quota, so this is tighter than the CPU-bound
	// limits above: a burst covers picking through a few candidates for one
	// episode, the slow refill stops one account draining the whole allowance.
	subtitleProviderRL := ratelimit.NewWithBurst(12, 12.0)
	// Playback-error beacon: each accepted event is one log line. Burst covers
	// a genuine error storm's first wave; the refill caps a hostile or looping
	// client at a rate the log files shrug off.
	playerEventRL := ratelimit.NewWithBurst(20, 30.0)
	// Plugin budget reports: each accepted one is a line in the plugin's own
	// log file. A plugin flapping around its budget reports once per window.
	pluginReportRL := ratelimit.NewWithBurst(10, 20.0)
	// Plugin SDUI surfaces: a screen asks once per plugin and per slot it
	// draws, then again at each document's "refresh" (ten seconds at least).
	pluginSduiRL := ratelimit.NewWithBurst(120, 240.0)
	go func() {
		<-ctx.Done()
		loginRL.Stop()
		globalRL.Stop()
		streamingRL.Stop()
		adminHeavyRL.Stop()
		adminWriteRL.Stop()
		passwordResetRL.Stop()
		oidcLoginRL.Stop()
		quickConnectPollRL.Stop()
		refreshRL.Stop()
		snapshotRL.Stop()
		subtitleRL.Stop()
		syncPreviewRL.Stop()
		trickplayRL.Stop()
		subtitleProviderRL.Stop()
	}()

	// Read two to three times per segment (fingerprint, delivery, on-demand
	// resource), so a 5 s cache turns ~30 SELECTs per ten segments into one
	// and still follows an admin toggle within the time a player takes to
	// notice; a read error is not cached.
	audioNormalizeGetter, stopNormalizeCache := cachedBoolSetting(deps.repos.serverCfgRepo, "transcode.audio_normalize", 5*time.Second)
	context.AfterFunc(ctx, stopNormalizeCache)

	// Compat download (server-prepared variant with phone-renderable AAC
	// audio): ON by default with an operator opt-out, the house posture for
	// transcoding features. nil leaves the routes unregistered entirely.
	var compatTranscoder httpapi.CompatTranscoder
	if v := resolveFlag(ctx, deps.repos.serverCfgRepo, "transcoding.compat_download", "EVEY_COMPAT_DOWNLOAD"); v == "off" || v == "false" {
		slog.Info("compat-download disabled (transcoding.compat_download=off)")
	} else {
		compatTranscoder = ffmpeg.NewCompatTranscoder("ffmpeg")
	}

	// Reduced (720p) download: OFF by default, the opposite posture from
	// compat-download and deliberately so. Compat re-encodes audio only and
	// clears a film in minutes; this re-encodes VIDEO at roughly realtime on a
	// weak NAS, so an operator who never asked for it must never discover it
	// by watching their box grind through a two-hour film.
	var reducedTranscoder httpapi.ReducedTranscoder
	if v := resolveFlag(ctx, deps.repos.serverCfgRepo, "downloads.quality_choice", "EVEY_DOWNLOAD_QUALITY_CHOICE"); v == "on" || v == "true" {
		reducedTranscoder = ffmpeg.NewReducedTranscoder("ffmpeg")
		slog.Info("reduced (720p) download enabled (downloads.quality_choice=on)")
	}
	// The size above which the app offers the lighter copy. The phone ORs this
	// with its own "it does not fit here" check, which no server can know.
	reducedOfferAbove := int64(4 << 30)
	if v := resolveFlag(ctx, deps.repos.serverCfgRepo, "downloads.reduce_above_bytes", "EVEY_DOWNLOAD_REDUCE_ABOVE_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			reducedOfferAbove = n
		} else {
			slog.Warn("downloads.reduce_above_bytes is not a positive byte count, keeping the default",
				slog.String("value", v), slog.Int64("default", reducedOfferAbove))
		}
	}

	srv := &httpapi.HTTPServer{
		BaseURL:   cfg.EffectiveBaseURL,
		Version:   buildID().Version,
		Commit:    buildID().Commit,
		BuildDate: buildID().BuildDate,
		StartTime: startTime,
		LogDir:    logDir,
		HTTPSOnly: cfg.Server.ForwardedProto,
		HTTPSMode: cfg.EffectiveHTTPS,

		SearchHealth: deps.searchHealth,

		TokenGen:         deps.auth.userTokenGen,
		PluginLaunchers:  pluginLaunchers(deps),
		PluginTokenGen:   deps.auth.tokenGen,
		Cfg:              cfg,
		StreamTokenStore: deps.media.streamTokenStore,
		CastProgress:     deps.media.castProgress,
		CastResume:       deps.media.playbackSvc.QueryService(),
		CastSeriesTarget: deps.media.playbackSvc.QueryService(),
		ShareSvc:         deps.media.shareSvc,

		LibCmdSvc:        deps.library.cmdSvc,
		LibQuerySvc:      deps.library.querySvc,
		Scheduler:        deps.library.scheduler,
		Remuxer:          deps.media.mkvAdapter,
		RemuxLeases:      deps.media.remuxLeases,
		CompatTranscoder: compatTranscoder,

		ReducedTranscoder:      reducedTranscoder,
		ReducedOfferAboveBytes: reducedOfferAbove,

		OIDCSvc:         deps.user.oidcSvc,
		UserAuthSvc:     deps.user.authSvc,
		UserQuerySvc:    deps.user.querySvc,
		QuickConnectHub: qcHub,

		TranscodingSvc:     deps.media.transcodingSvc,
		HLSVODOrch:         deps.media.hlsVODOrch,
		HLSVODSoftware:     deps.media.hlsVODSoftware,
		HLSVODCache:        deps.media.hlsVODCache,
		ProbeSignals:       deps.media.probeSignals,
		HLSTranscoder:      deps.media.hlsTranscoder,
		FFmpegFailureClass: ffmpeg.ClassifyHWFailure,
		AudioOrch:          deps.media.audioOrch,
		QoESink:            deps.media.qoeSink,
		DirectPlayRefusals: deps.repos.directPlayRefusals,
		DeviceDecoders:     deps.deviceDecoders,
		QoEQuerySvc:        deps.media.qoeQuerySvc,
		QoEDecisionRecord: func(ctx context.Context, profileID, mediaItemID string, d domainqoe.Decision) {
			if deps.media.qoeSessionRec == nil {
				return
			}
			if _, err := deps.media.qoeSessionRec.RecordDecision(ctx, profileID, mediaItemID, d); err != nil {
				slog.WarnContext(ctx, "qoe decision record failed", slog.String("media_id", mediaItemID), slog.Any("err", err))
			}
		},
		QoEMarkRecord: func(ctx context.Context, profileID, mediaItemID, sessionID string, m domainqoe.Mark) bool {
			if deps.media.qoeSessionRec == nil {
				return false
			}
			ok, err := deps.media.qoeSessionRec.RecordMark(ctx, profileID, mediaItemID, sessionID, m)
			if err != nil {
				slog.WarnContext(ctx, "qoe mark record failed", slog.String("session_id", sessionID), slog.Any("err", err))
			}
			return ok
		},
		ComplexityRepo: deps.media.complexityRepo,
		CalibrationSvc: deps.media.calibrationSvc,
		CapOverrideSvc: deps.media.capsOverrideSvc,

		MetadataCmdSvc: deps.content.metadataCmdSvc,
		// The preview clip route: a few seconds of picture with one audio
		// track, which is the only way to tell whether the sound follows the
		// image. Nil until the seek-index service exists.
		SeekIndexSvc:     deps.seekIndexSvc,
		MetadataQuerySvc: deps.content.metadataQuerySvc,

		ActivityCmdSvc: deps.engagement.activityCmdSvc,
		UpdateChecker:  startUpdateCheck(ctx, deps.repos.serverCfgRepo),

		CollectionSvc:  deps.content.collectionQuerySvc,
		PlaylistSvc:    deps.content.playlistSvc,
		PlaylistGenSvc: deps.content.playlistGenSvc,

		MusicSvc:        deps.media.musicSvc,
		MusicNowPlaying: deps.media.musicNowPlaying,

		PhotoSvc:        deps.media.photoSvc,
		PhotoTranscoder: deps.media.photoTranscoder,
		PhotoCacheDir:   cfg.Transcoding.CacheDir,

		SyncPlayHub:    deps.media.syncPlayHub,
		DeviceRegistry: deps.media.deviceRegistry,

		SubtitleSvc: deps.media.subtitleSvc,

		BackupSvc:  deps.backupSvc,
		WebhookSvc: deps.engagement.webhookSvc,
		SMTPTester: deps.smtpSender,

		ImageConverter:    deps.imageConverter,
		ArtworkRepo:       deps.repos.artworkRepo,
		LibraryAccessRepo: deps.repos.libraryAccessRepo,
		ServerCfgRepo:     deps.repos.serverCfgRepo,
		ProfileRepo:       deps.repos.profileRepo,
		UserRepo:          deps.repos.userRepo,
		Hasher:            deps.auth.hasher,
		ProfileHours:      deps.auth.profileHours,
		ServerCfgSvc:      deps.serverCfgSvc,

		PluginRepo:                 deps.repos.pluginRepo,
		PluginSvc:                  deps.engagement.pluginInstallerSvc,
		CSSSanitizer:               pluginrunner.SanitizeCSS,
		PluginSecurityDashboardSvc: deps.engagement.pluginSecurityDashboardSvc,
		PluginWakener:              deps.engagement.pluginIdleMgr,
		KeyframeWarmer:             deps.keyframeOnDemand.TryIndex,
		VideoLimiter:               deps.media.videoLimiter,
		VideoAdmissionShaper:       deps.media.videoShaper,
		RouteExpressibility:        ffmpeg.Expressibility{},
		DataDir:                    "/data",
		PluginDir:                  "/data/plugins",
		WebDir:                     cfg.Server.WebDir,
		ClientUpdatesDir:           cfg.Server.ClientUpdatesDir,
		DLNASvc:                    appdlna.New(cfg.EffectiveBaseURL()),
		CastSvc:                    appcast.New(cfg.EffectiveBaseURL()),
		// Receiver beacons feed the same presence registry as the app
		// heartbeats, plus a session keepalive: a cast whose phone froze stays
		// a visible, positioned now-playing session driven by the TV itself.
		CastPresence: deps.presenceTracker,
		CastResolveUsername: func(ctx context.Context, userID string) string {
			u, err := deps.user.querySvc.GetUserByID(ctx, userID)
			if err != nil || u == nil {
				return ""
			}
			return u.Username
		},
		CastSessionKeepalive: func(ctx context.Context, b httpapi.CastBeacon) {
			_, err := deps.media.playbackSvc.CommandService().TouchCastSession(ctx, appplayback.CastBeacon{
				ProfileID:   b.ProfileID,
				MediaItemID: b.MediaItemID,
				PositionMs:  b.PositionMs,
				AllowCreate: b.AllowCreate,
				Paused:      b.Paused,
			})
			if err != nil {
				slog.WarnContext(ctx, "cast session keepalive failed",
					slog.String("profile_id", b.ProfileID), slog.String("media_id", b.MediaItemID), slog.Any("err", err))
			}
		},
		CastSessionTerminate: func(ctx context.Context, profileID, mediaItemID string) {
			if err := deps.media.playbackSvc.CommandService().EndCastSession(ctx, profileID, mediaItemID); err != nil {
				slog.WarnContext(ctx, "cast session end failed",
					slog.String("profile_id", profileID), slog.String("media_id", mediaItemID), slog.Any("err", err))
			}
		},
		ServedRecord: func(ctx context.Context, profileID, mediaItemID, clientIP string, leg domainplayback.Leg, l domainplayback.ServedLeg, viaCast bool) error {
			v := appplayback.Viewer{ProfileID: profileID, MediaID: mediaItemID, ClientIP: clientIP}
			return deps.media.playbackSvc.CommandService().RecordServedTo(ctx, v, leg, l, viaCast)
		},
		PlayedRecord: func(ctx context.Context, profileID, mediaItemID, clientIP string, p domainplayback.Played) {
			v := appplayback.Viewer{ProfileID: profileID, MediaID: mediaItemID, ClientIP: clientIP}
			if err := deps.media.playbackSvc.CommandService().RecordPlayedBy(ctx, v, p); err != nil {
				slog.WarnContext(ctx, "played record failed",
					slog.String("profile_id", profileID), slog.String("media_id", mediaItemID), slog.Any("err", err))
			}
		},
		CastCommandConsume: func(ctx context.Context, profileID, mediaItemID string) string {
			cmd, err := deps.media.playbackSvc.CommandService().ConsumeCastCommand(ctx, profileID, mediaItemID)
			if err != nil {
				slog.WarnContext(ctx, "cast command consume failed",
					slog.String("profile_id", profileID), slog.String("media_id", mediaItemID), slog.Any("err", err))
				return ""
			}
			return cmd
		},

		CfgStore:  deps.cfgStore,
		ServerCtx: ctx,

		LoginRL:     loginRL,
		GlobalRL:    globalRL,
		StreamingRL: streamingRL,
		// While the built-in load test runs, the per-profile streaming limiter
		// stands down: every simulated viewer carries the same credential, so
		// they would all throttle each other in one bucket and the run would
		// measure the limiter instead of the server.
		LoadTestActive: func() bool {
			if deps.loadTestRunner == nil {
				return false
			}
			return deps.loadTestRunner.Status().Running
		},
		AdminHeavyRL:       adminHeavyRL,
		SyncPreviewRL:      syncPreviewRL,
		SnapshotRL:         snapshotRL,
		SubtitleRL:         subtitleRL,
		TrickplayRL:        trickplayRL,
		SubtitleProviderRL: subtitleProviderRL,
		PlayerEventRL:      playerEventRL,
		PluginReportRL:     pluginReportRL,
		PluginSdui:         appplugin.NewSduiService(deps.repos.pluginRepo, deps.pluginRunner, deps.engagement.pluginIdleMgr).WithAssets(appplugin.NewSduiAssetDir("/data/plugins")).WithViewerGrants(deps.engagement.pluginHostServer.ViewerGrants()),
		PluginSduiRL:       pluginSduiRL,
		PluginLogger:       deps.pluginLogger,
		AdminWriteRL:       adminWriteRL,
		PasswordResetRL:    passwordResetRL,
		OIDCLoginRL:        oidcLoginRL,
		QuickConnectPollRL: quickConnectPollRL,
		RefreshRL:          refreshRL,

		Translator:           deps.translator,
		AudioNormalizeGetter: audioNormalizeGetter,
		AudioEncoderIDGetter: ffmpeg.AACEncoder,
		VideoFrameRateProbe:  ffmpeg.BundledVideoFrameRate,
		EncoderReorderProbe: func(ctx context.Context, codec, accel, device string, features []string) (int, bool) {
			return ffmpeg.BundledEncoderReorderFrames(ctx, ffmpeg.EncoderSpec{Codec: codec, Accel: domaintranscoding.HWAccelType(accel), Device: device, Features: features})
		},
		UserMaxStreams:         httpapi.NewUserMaxStreamsAdapter(deps.repos.userRepo),
		UserBitrate:            httpapi.NewUserBitrateAdapter(deps.user.querySvc),
		ProfilePrefs:           httpapi.NewProfilePrefsAdapter(deps.user.querySvc),
		FrameExtractor:         deps.frameExtractor,
		CopySeekProber:         deps.copySeekProber,
		OnDemandPackager:       deps.onDemandPackager,
		PlaybackActivity:       deps.playbackActivity,
		OnDemandConcatPackager: deps.onDemandConcatPackager,
		HLSAESSecret:           deps.hlsAESSecret,
		IntroDetector:          deps.library.introDetectionSvc,
		StreamMeter:            deps.engagement.streamMeter,
	}

	srv.RegisterRoutes(mux, gwMux)

	// Kill the VOD software/copy producers' long-lived ffmpeg sessions when the
	// app context is cancelled (shutdown signal). Their session contexts are
	// detached from ctx by design (a request must never inherit a dying ctx),
	// so without this they outlive the process as orphaned ffmpeg children.
	// Idempotent; the HW orchestrator has its own deferred CleanupAll in main.
	go func() {
		<-ctx.Done()
		srv.CloseTranscodeProducers()
		// Stop the on-demand plan cache's janitor goroutine (created
		// unconditionally in wire, independent of the VOD handler).
		if c, ok := deps.onDemandPackager.(interface{ Close() }); ok {
			c.Close()
		}
		if c, ok := deps.onDemandConcatPackager.(interface{ Close() }); ok {
			c.Close()
		}
	}()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(ctx, "panic recovered in backup retention cleanup", "error", r, "stack", string(debug.Stack()))
			}
		}()
		if benchInstance {
			return
		}
		if err := deps.backupSvc.CleanupOldBackups(ctx, cfg.Backup.RetentionDays); err != nil {
			slog.WarnContext(ctx, "backup retention cleanup", slog.Any("err", err))
		}
	}()

	// Before the first request: the gateway must already count as remote.
	recordRelays(ctx, cfg.EffectiveTrustedProxies())

	// The LAN list is read live, like the on/off switch: Admin -> Remote Access
	// changes both, and the gate follows without a restart.
	lan := network.NewLiveDetector(func() (cidrs []string) {
		cfg.WithReadLock(func() { cidrs = cfg.RemoteAccess.LANNetworks })
		return cidrs
	})
	netMw := networkMiddleware(lan.Detector, cfg.EffectiveRemoteAccessEnabled, slog.Default())

	// The trusted proxies and the HTTPS flag are read on every request, like
	// the remote-access switch and the LAN list: the panel changes them live.
	proxyTrust := network.NewLiveProxyTrust(cfg.EffectiveTrustedProxies, cfg.Server.RealIPHeader, cfg.EffectiveHTTPS)

	// Innermost, right around the mux: the demo lock judges the pattern the mux
	// resolves, after every network/CSRF/auth-agnostic layer has had its say.
	var root http.Handler = mux
	if cfg.Server.Demo {
		level := demo.Public
		if cfg.Server.DemoExtended {
			level = demo.Extended
		}
		root = httpapi.DemoLockMiddlewareAt(level, mux, deps.translator, mux)
	}

	return httpapi.RequestIDMiddleware(httpapi.TokenRedactMiddlewareLive(srv.StreamTokenStore, cfg.EffectiveHTTPS, eveymetrics.InstrumentRoutes(httpapi.SecurityHeadersMiddlewareLive(cfg.EffectiveHTTPS, httpapi.CORSMiddlewareLive(cfg.EffectiveBaseURL, httpapi.CSRFMiddlewareLive(cfg.EffectiveHTTPS, proxyTrust.Middleware(httpapi.BodyReadTimeoutMiddleware(netMw(root)))))), mux))), srv.PlaybackDecider(), nil
}

func resolveVAPIDPublicKey(cfgRepo shared.ServerConfigRepository, cfg *config.Config) string {
	if cfg.VAPID.PublicKey != "" {
		return cfg.VAPID.PublicKey
	}
	if e, err := cfgRepo.Get(context.Background(), "vapid.public_key"); err == nil && e.Value != "" {
		return e.Value
	}
	return ""
}

// defaultImageRepo is the public image the documentation installs; the image
// build stamps EVEY_IMAGE_REPO with the repository it was actually pushed to.
const defaultImageRepo = "docker.io/eveyproject/evey"

// startUpdateCheck starts the periodic "newer image published?" check. It only
// reads the registry: pulling and recreating the container stays the admin's.
func startUpdateCheck(ctx context.Context, cfgRepo shared.ServerConfigRepository) *updatecheck.Service {
	image := os.Getenv("EVEY_IMAGE_REPO")
	if image == "" {
		image = defaultImageRepo
	}
	b := buildID()
	svc := updatecheck.New(ociregistry.New(), cfgRepo,
		updatecheck.Build{Version: b.Version, Commit: b.Commit, BuildDate: b.BuildDate}, image)
	if !benchInstance {
		svc.Start(ctx)
	}
	return svc
}

// pluginLaunchers lists the image launchers installed plugins start through
// (java, dotnet...), for the admin's runtime list.
func pluginLaunchers(deps *appDeps) func(context.Context) []string {
	return func(ctx context.Context) []string {
		plugins, err := deps.engagement.pluginQuerySvc.ListPlugins(ctx)
		if err != nil {
			slog.WarnContext(ctx, "list plugins for the runtime list", slog.Any("err", err))
			return nil
		}
		var out []string
		for _, p := range plugins {
			if path, ok := deps.pluginRunner.ImageLauncher(p); ok {
				out = append(out, path)
			}
		}
		return out
	}
}
