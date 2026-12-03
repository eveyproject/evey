package main

import (
	"github.com/eveyproject/evey/internal/adapters/driven/email"
	"github.com/eveyproject/evey/internal/adapters/driven/ffmpeg"
	mkvgoadapter "github.com/eveyproject/evey/internal/adapters/driven/mkvgo"
	"github.com/eveyproject/evey/internal/adapters/driven/pluginrunner"
	grpcapi "github.com/eveyproject/evey/internal/adapters/driving/grpcapi"
	httpapi "github.com/eveyproject/evey/internal/adapters/driving/http"
	"github.com/eveyproject/evey/internal/adapters/driving/pluginhost"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appautomation "github.com/eveyproject/evey/internal/app/automation"
	appbackup "github.com/eveyproject/evey/internal/app/backup"
	appcatalog "github.com/eveyproject/evey/internal/app/catalog"
	appcollection "github.com/eveyproject/evey/internal/app/collection"
	appconfig "github.com/eveyproject/evey/internal/app/config"
	appfavorite "github.com/eveyproject/evey/internal/app/favorite"
	appfeed "github.com/eveyproject/evey/internal/app/feed"
	apphistoryimport "github.com/eveyproject/evey/internal/app/historyimport"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	apploadtest "github.com/eveyproject/evey/internal/app/loadtest"
	appmaintenance "github.com/eveyproject/evey/internal/app/maintenance"
	appmedia "github.com/eveyproject/evey/internal/app/media"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	appmetadata "github.com/eveyproject/evey/internal/app/metadata"
	appmkv "github.com/eveyproject/evey/internal/app/mkv"
	appmusic "github.com/eveyproject/evey/internal/app/music"
	appnotification "github.com/eveyproject/evey/internal/app/notification"
	appphoto "github.com/eveyproject/evey/internal/app/photo"
	appplayback "github.com/eveyproject/evey/internal/app/playback"
	appplaylist "github.com/eveyproject/evey/internal/app/playlist"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	apppresence "github.com/eveyproject/evey/internal/app/presence"
	appqoe "github.com/eveyproject/evey/internal/app/qoe"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	appsubtitle "github.com/eveyproject/evey/internal/app/subtitle"
	appsyncplay "github.com/eveyproject/evey/internal/app/syncplay"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	appuser "github.com/eveyproject/evey/internal/app/user"
	appwebhook "github.com/eveyproject/evey/internal/app/webhook"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	domainnotif "github.com/eveyproject/evey/internal/domain/notification"
	domainplugin "github.com/eveyproject/evey/internal/domain/plugin"
	domainqoe "github.com/eveyproject/evey/internal/domain/qoe"
	domainshared "github.com/eveyproject/evey/internal/domain/shared"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	domainuser "github.com/eveyproject/evey/internal/domain/user"
	"github.com/eveyproject/evey/internal/pkg/auth"
	"github.com/eveyproject/evey/internal/pkg/eventbus"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/eveyproject/evey/internal/pkg/netmeter"
	"sync/atomic"
)

// libraryDeps groups library scanning, querying and scheduling services.
type libraryDeps struct {
	cmdSvc            *applibrary.CommandService
	querySvc          *applibrary.QueryService
	scheduler         *applibrary.Scheduler
	introDetectionSvc *applibrary.IntroDetectionService
	catalog           *appcatalog.Service
}

// userDeps groups user/auth services.
type userDeps struct {
	authSvc   *appuser.CommandService
	userSvc   *appuser.UserService
	accessSvc *appuser.AccessService
	querySvc  *appuser.QueryService
	oidcSvc   *appuser.OIDCService
}

// mediaDeps groups playback, transcoding, and media-format services.
type mediaDeps struct {
	playbackSvc    *appplayback.Service
	transcodingSvc *apptranscoding.Service
	// hlsVODOrch owns the ffmpeg rafale sessions that produce VOD-style HLS
	// segments. Also satisfies ActiveStreamChecker (trickplay scheduler) and
	// HLSSessionRemover (admin kill-session, playback stop) - the legacy
	// HLSManager that used to sit here is fully retired.
	hlsVODOrch    *apptranscoding.SegmentOrchestrator
	hlsVODCache   *apptranscoding.SegmentCache
	probeSignals  *apptranscoding.ProbeSignalStore
	hlsTranscoder *ffmpeg.HLSTranscoder
	// hlsVODSoftware is the single shared software StreamProducer (built in
	// wire.go). The HTTP VOD handler's routing selector and the gRPC StopStream
	// / admin-kill remover both reference it so a stopped software stream is
	// torn down promptly instead of lingering until the producer's idle GC.
	hlsVODSoftware *apptranscoding.SoftwareProducer
	// hlsVODRemover fans RemoveSession out to BOTH the software producer and the
	// hardware orchestrator (StopStream / admin force-kill). Routing unused.
	hlsVODRemover *apptranscoding.ProducerSelector
	// audioOrch manages audio-only HLS rendition sessions. Always
	// wired (uses the same hlsVODCache); the HTTP routes that consume
	// it gate on Cfg.Transcoding.AudioRenditionEnabled so it stays
	// inert until the feature flag flips.
	audioOrch   *apptranscoding.AudioSegmentOrchestrator
	qoeSink     appqoe.EventSink
	qoeQuerySvc *appqoe.QueryService
	// qoeSessionSvc reads sessions back with their quality; qoeSessionRec
	// writes the decision and the player marks onto them.
	qoeSessionSvc  *appqoe.SessionService
	qoeSessionRec  domainqoe.SessionRecorder
	complexityRepo domaintranscoding.ComplexityRepo
	calibrationSvc *apptranscoding.CalibrationService
	videoLimiter   *apptranscoding.VideoSessionLimiter
	// videoShaper pins per-stream ladder ceilings so an over-budget viewer is
	// served a lower rung instead of refused (see VideoAdmissionShaper).
	videoShaper      *apptranscoding.VideoAdmissionShaper
	capsOverrideSvc  *apptranscoding.CapOverrideService
	mkvSvc           *appmkv.Service
	mkvAdapter       *mkvgoadapter.Adapter // also drives the /remux.mp4 fast-start MP4 repackage
	remuxLeases      *apptranscoding.FileLeases
	musicSvc         *appmusic.Service
	musicNowPlaying  *appmusic.NowPlayingRegistry
	photoSvc         *appphoto.Service
	photoTranscoder  *ffmpeg.PhotoTranscoder
	subtitleSvc      *appsubtitle.Service
	syncPlayHub      *appsyncplay.Hub
	deviceRegistry   *appsyncplay.DeviceRegistry
	streamTokenStore *appmedia.StreamTokenStore
	mediaItemCache   *applibrary.CachedMediaItemQueryRepo
	shareSvc         *appmedia.ShareService
	// castProgress derives watch progress from cast receivers' fetches; the
	// HTTP serving handlers feed it (see internal/app/playback/cast_progress.go).
	castProgress *appplayback.CastProgressTracker
}

// contentDeps groups content-organisation services (metadata, collections, ratings).
type contentDeps struct {
	metadataCmdSvc     *appmetadata.CommandService
	metadataQuerySvc   *appmetadata.QueryService
	enricher           *appmetadata.Enricher
	collectionCmdSvc   *appcollection.CommandService
	collectionQuerySvc *appcollection.QueryService
	favoriteSvc        *appfavorite.Service
	mediaRequestSvc    *appmediarequest.Service
	requestFulfiller   *appmediarequest.Fulfiller
	playlistSvc        *appplaylist.Service
	playlistGenSvc     *appplaylist.GeneratorService
}

// engagementDeps groups activity, notifications, feeds, webhooks and plugins.
type engagementDeps struct {
	activityCmdSvc             *appactivity.CommandService
	activityQuerySvc           *appactivity.QueryService
	metricsSampler             *appactivity.MetricsSampler
	streamMeter                *netmeter.Meter
	notifCmdSvc                *appnotification.CommandService
	notifQuerySvc              *appnotification.QueryService
	feedCmdSvc                 *appfeed.CommandService
	feedQuerySvc               *appfeed.QueryService
	webhookSvc                 *appwebhook.Service
	automationSvc              *appautomation.Service
	pluginInstallerSvc         *appplugin.InstallerService
	pluginRuntimeSvc           *appplugin.RuntimeService
	pluginQuerySvc             *appplugin.QueryService
	pluginAutoUpdater          *appplugin.AutoUpdater
	pluginTokenSvc             *appplugin.TokenService
	pluginHostServer           *pluginhost.HostServer
	pluginSecurityDashboardSvc *appplugin.SecurityDashboardService
	pluginIdleMgr              *appplugin.IdleManager
	pluginMetadataSettings     *appplugin.MetadataSettingsService
	pluginMetadataRefresh      *appmetadata.PluginTextRefresher
	pluginHistoryImport        *apphistoryimport.Service
	pluginLanDestinations      *appplugin.LanDestinationService
}

// authDeps groups authentication infrastructure.
type authDeps struct {
	// tokenGen is the raw JWT generator - kept concrete for the plugin-token
	// methods that sit outside user.TokenGenerator.
	tokenGen *auth.JWTGenerator
	// userTokenGen is the epoch-guarded decorator: every user access-token
	// mint/validation in HTTP and gRPC goes through it so token_epoch
	// revocation (disable, role change, password change, session kill) is
	// enforced within the cache TTL instead of the token expiry.
	userTokenGen domainuser.TokenGenerator
	hasher       auth.BcryptHasher
	// profileHours closes kids profiles outside their opening hours, on every
	// HTTP route and gRPC call.
	profileHours *appuser.ProfileSchedules
}

// repoDeps groups repository interfaces used directly by HTTP/gRPC layers.
type repoDeps struct {
	artworkRepo       httpapi.ArtworkRepo
	userRatingRepo    domainlibrary.UserRatingRepository
	pushSubRepo       domainnotif.PushSubscriptionRepository
	libraryAccessRepo domainuser.LibraryAccessRepository
	profileRepo       domainuser.ProfileRepository
	serverCfgRepo     domainshared.ServerConfigRepository
	mediaItemRepo     mediaItemCounter
	// directPlayRefusals records a device's refusal of a raw file on the
	// catalog (the player-event beacon).
	directPlayRefusals httpapi.DirectPlayRefusalRecorder
	userRepo           domainuser.UserRepository
	apiKeyRepo         domainuser.APIKeyRepository
	pluginRepo         domainplugin.PluginRepository
	pluginDataRepo     domainplugin.PluginDataRepository
	quickConnectRepo   domainuser.QuickConnectRepository
	introMetaCache     grpcapi.IntroCacheInvalidator
	// repairJournal records every media rewrite. Its absence is why the
	// 2026-07-13 batch could not be explained seven weeks later.
	repairJournal appmaintenance.RepairJournal
}

// appDeps holds all application-level services and adapters needed by HTTP/gRPC layers.
type appDeps struct {
	library                libraryDeps
	user                   userDeps
	media                  mediaDeps
	content                contentDeps
	engagement             engagementDeps
	auth                   authDeps
	repos                  repoDeps
	bus                    *eventbus.InMemoryEventBus
	cfgStore               *httpapi.ServerConfigStore
	serverCfgSvc           *appconfig.Service
	secretsStatus          *appsecrets.Sweeper
	liveSMTP               *appconfig.LiveSMTP
	smtpSender             *email.LiveSMTPSender
	pluginRunner           *pluginrunner.Runner
	pluginLogger           domainplugin.PluginLogger
	pluginResDefaults      appplugin.ResourceDefaults
	backupSvc              *appbackup.Service
	backupScheduler        *appbackup.Scheduler
	translator             *eveyi18n.Translator
	searchHealth           httpapi.SearchHealthChecker
	imageConverter         httpapi.ImageConverter
	frameExtractor         httpapi.FrameExtractor
	copySeekProber         apptranscoding.SeekLandingProber
	onDemandPackager       apptranscoding.OnDemandPackager
	playbackActivity       *apptranscoding.PlaybackActivity
	onDemandConcatPackager apptranscoding.ConcatPackager
	// presenceTracker is the ONE live "who is online" registry, shared by the
	// gRPC heartbeat (web/mobile/TV apps) and the HTTP cast-beacon route (a
	// beaconing Chromecast counts as an online device of the casting user).
	presenceTracker         *apppresence.Tracker
	hlsAESSecret            []byte
	seekIndexFileState      appmaintenance.FileStateRefresher
	interleaveRecorder      appmaintenance.InterleaveRecorder
	containerDamageRecorder appmaintenance.ContainerDamageRecorder
	// seekIndexSvc is published by buildGRPCServer so the HTTP layer can serve
	// the sync-preview clip from the same instance. Built before the HTTP
	// handler, so it is never nil by the time that route is registered.
	seekIndexSvc *appmaintenance.SeekIndexService
	// The same instance for the demo lifecycle, which starts before the gRPC
	// server is built and reads it from its own goroutine once the seed is done.
	demoSeekIndex atomic.Pointer[appmaintenance.SeekIndexService]
	// keyframeOnDemand fills a missing keyframe index inline at playback
	// negotiation (bounded fast-path probe shared with the backfill worker).
	keyframeOnDemand *apptranscoding.KeyframeOnDemand
	// deviceDecoders: the decoder checks the apps report, read by the stream
	// verdict; one instance for the player-event route and the gRPC handler.
	deviceDecoders *apptranscoding.DeviceDecoderMemory
	// loadTestRunner drives the built-in capacity measurement (admin RPC);
	// loadTestBaseURL is the loopback origin its synthetic viewers hit.
	loadTestRunner  *apploadtest.Runner
	loadTestBaseURL string
	// loadTestPublicURL is the reverse-proxy origin real viewers come through.
	// Used when reachable; the loopback is the fallback.
	loadTestPublicURL string
	// bgStoppers holds the blocking Stop/Close of every background worker that
	// owns an in-flight DB write (transcode complexity / level-backfill /
	// keyframe-backfill and the CMCD cap-override sweep). main.go invokes them at
	// shutdown BEFORE the deferred db.Close so a worker finishes its current item
	// instead of racing the closing pool. Only STARTED workers register here, so
	// the slice reflects the conditional wiring; order is not significant (the
	// workers are independent).
	bgStoppers []func()
}
