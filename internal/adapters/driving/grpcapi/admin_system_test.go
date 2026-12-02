package grpcapi

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/eveyproject/evey/internal/pkg/sysinfo"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appconfig "github.com/eveyproject/evey/internal/app/config"
	apptranscoding "github.com/eveyproject/evey/internal/app/transcoding"
	appuser "github.com/eveyproject/evey/internal/app/user"
	"github.com/eveyproject/evey/internal/config"
	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
	"github.com/eveyproject/evey/internal/domain/shared"
	sharedfakes "github.com/eveyproject/evey/internal/domain/shared/fakes"
	domaintranscoding "github.com/eveyproject/evey/internal/domain/transcoding"
	transcodingfakes "github.com/eveyproject/evey/internal/domain/transcoding/fakes"
	userfakes "github.com/eveyproject/evey/internal/domain/user/fakes"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAdminGetSetupStatus_NoAdmins(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
	if err != nil {
		t.Fatalf("GetSetupStatus: %v", err)
	}
	if resp.SetupComplete {
		t.Error("expected SetupComplete=false with no admins")
	}
}

// The public (unauthenticated) setup status must surface password recovery so
// the logged-out login page can show the "Forgot password?" link.
func TestAdminGetSetupStatus_ExposesPasswordRecovery(t *testing.T) {
	d := newTestSystemHandler()
	events := sharedfakes.NewFakeEventBus()
	roles := userfakes.NewFakeRoleRepository()
	serverCfg := sharedfakes.NewFakeServerConfigRepository()
	if err := serverCfg.Set(context.Background(), "auth.password_recovery_enabled", "true"); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	d.userCmd = appuser.NewCommandService(
		userfakes.NewFakeUserRepository(), userfakes.NewFakeProfileRepository(),
		userfakes.NewFakeRefreshTokenRepository(), roles, userfakes.NewFakeUserRoleRepository(roles),
		userfakes.NewFakePasswordHasher(), userfakes.NewFakeTokenGenerator(), events,
		7*24*time.Hour, userfakes.NewFakeQuickConnectRepository(),
		appuser.WithPasswordReset(userfakes.NewFakePasswordResetTokenRepository(), serverCfg, true),
	)

	resp, err := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
	if err != nil {
		t.Fatalf("GetSetupStatus: %v", err)
	}
	if !resp.PasswordRecoveryEnabled {
		t.Error("expected public setup status to expose PasswordRecoveryEnabled=true")
	}
}

func TestAdminGetSystemInfo(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.Version != "1.0.0-test" {
		t.Errorf("Version = %q, want 1.0.0-test", resp.Version)
	}
	if resp.GoVersion == "" {
		t.Error("expected non-empty GoVersion")
	}
	if resp.Os == "" {
		t.Error("expected non-empty Os")
	}
}

// The admin panel is where an operator asks "what is deployed?". A branch name
// cannot answer it, so the commit must come through verbatim - and an unstamped
// build must say "unknown" instead of sending "", which a client reads as
// "field not implemented" and silently ignores.
func TestAdminGetSystemInfo_BuildStamps(t *testing.T) {
	d := newTestSystemHandler()
	d.commit = "0123456789abcdef0123456789abcdef01234567"
	d.buildDate = "2026-08-22T09:00:00Z"
	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.Commit != d.commit {
		t.Errorf("Commit = %q, want %q", resp.Commit, d.commit)
	}
	if resp.BuildDate != d.buildDate {
		t.Errorf("BuildDate = %q, want %q", resp.BuildDate, d.buildDate)
	}
}

func TestAdminGetSystemInfo_UnstampedBuildSaysUnknown(t *testing.T) {
	d := newTestSystemHandler()
	d.commit, d.buildDate = "", "   "
	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.Commit != "unknown" || resp.BuildDate != "unknown" {
		t.Errorf("blank stamps must surface as \"unknown\", got commit=%q build_date=%q",
			resp.Commit, resp.BuildDate)
	}
}

func TestAdminGetSystemInfo_WithTranscoding(t *testing.T) {
	d := newTestSystemHandler()
	hwDetector := transcodingfakes.NewFakeHWDetector()
	events := sharedfakes.NewFakeEventBus()
	d.transcodingSvc = apptranscoding.NewService(nil, hwDetector, nil, nil, events, 1)

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	_ = resp
}

// fakeCalibrationSnapshot satisfies calibrationSnapshotProvider for tests.
type fakeCalibrationSnapshot struct {
	capability domaintranscoding.EncodeCapability
}

func (f fakeCalibrationSnapshot) Current() domaintranscoding.HostCapabilitySnapshot {
	return f.capability.Snapshot()
}

// fakeVideoActiveReporter satisfies videoSessionActiveReporter for tests.
type fakeVideoActiveReporter struct {
	active int
	used   float64
	budget float64
	rungs  []apptranscoding.RungFit
	// poolUsed/poolBudget/poolRungs/classes let tests simulate the per-pool
	// breakdown (UsedFor/BudgetFor/RungsFor/Classes) independently of the
	// aggregate Used()/Budget()/Rungs() above.
	poolUsed   map[apptranscoding.ResourcePool]float64
	poolBudget map[apptranscoding.ResourcePool]float64
	poolRungs  map[apptranscoding.LadderClass][]apptranscoding.RungFit
	classes    []apptranscoding.LadderClass
	// autoCap/limit are the derived and the ENFORCED count caps, both read from
	// the limiter now so the panel cannot report a limit nobody applies.
	autoCap int
	limit   int
}

func (f fakeCalibrationSnapshot) IsBenchmarking() bool { return false }

func (f fakeVideoActiveReporter) Active() int                     { return f.active }
func (f fakeVideoActiveReporter) Used() float64                   { return f.used }
func (f fakeVideoActiveReporter) Budget() float64                 { return f.budget }
func (f fakeVideoActiveReporter) Rungs() []apptranscoding.RungFit { return f.rungs }
func (f fakeVideoActiveReporter) AutoCountCap() int               { return f.autoCap }
func (f fakeVideoActiveReporter) Limit() int                      { return f.limit }

func (f fakeVideoActiveReporter) UsedFor(pool apptranscoding.ResourcePool) float64 {
	return f.poolUsed[pool]
}

func (f fakeVideoActiveReporter) BudgetFor(pool apptranscoding.ResourcePool) float64 {
	return f.poolBudget[pool]
}

func (f fakeVideoActiveReporter) RungsFor(class apptranscoding.LadderClass) []apptranscoding.RungFit {
	return f.poolRungs[class]
}

func (f fakeVideoActiveReporter) Classes() []apptranscoding.LadderClass {
	return f.classes
}

func TestAdminGetSystemInfo_NoCalibrationSvc_VideoSessionsUnset(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions != nil {
		t.Error("expected VideoSessions unset when no calibration service is wired")
	}
}

func TestAdminGetSystemInfo_VideoSessions_AutoOnly(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			{Ladder: "software", Height: 1080, FPS: 60, RequiredFPS: 30, Passing: true},
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{active: 1, autoCap: 2, limit: 2}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions == nil {
		t.Fatal("expected VideoSessions to be populated")
	}
	if resp.VideoSessions.AutoCapacity != 2 {
		t.Errorf("AutoCapacity = %d, want the limiter's derived cap", resp.VideoSessions.AutoCapacity)
	}
	if resp.VideoSessions.EffectiveLimit != 2 {
		t.Errorf("EffectiveLimit = %d, want the limit the limiter enforces", resp.VideoSessions.EffectiveLimit)
	}
	if resp.VideoSessions.Active != 1 {
		t.Errorf("Active = %d, want 1", resp.VideoSessions.Active)
	}
	if resp.VideoSessions.Evidence == nil {
		t.Fatal("expected Evidence to be populated")
	}
	if !resp.VideoSessions.Evidence.Derived {
		t.Error("expected Evidence.Derived=true with a passing bench sample")
	}
	if resp.VideoSessions.Evidence.Height != 1080 {
		t.Errorf("Evidence.Height = %d, want 1080", resp.VideoSessions.Evidence.Height)
	}
}

func TestAdminGetSystemInfo_VideoSessions_BudgetAndRungFits(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			{Ladder: "software", Height: 1080, FPS: 60, RequiredFPS: 30, Passing: true}, // auto=2
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{
		active: 2,
		used:   0.961,
		budget: 1.0,
		rungs: []apptranscoding.RungFit{
			{Height: 1080, Cost: 0.431, MaxStreams: 2},
			{Height: 1440, Cost: 0.530, MaxStreams: 1},
		},
	}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions == nil {
		t.Fatal("expected VideoSessions to be populated")
	}
	if resp.VideoSessions.BudgetUsed != 0.961 {
		t.Errorf("BudgetUsed = %v, want 0.961", resp.VideoSessions.BudgetUsed)
	}
	if resp.VideoSessions.BudgetTotal != 1.0 {
		t.Errorf("BudgetTotal = %v, want 1.0", resp.VideoSessions.BudgetTotal)
	}
	if len(resp.VideoSessions.RungFits) != 2 {
		t.Fatalf("RungFits len = %d, want 2", len(resp.VideoSessions.RungFits))
	}
	if resp.VideoSessions.RungFits[0].Height != 1080 || resp.VideoSessions.RungFits[0].MaxStreams != 2 {
		t.Errorf("RungFits[0] = %+v, want height=1080 maxStreams=2", resp.VideoSessions.RungFits[0])
	}
	if resp.VideoSessions.RungFits[1].Height != 1440 || resp.VideoSessions.RungFits[1].MaxStreams != 1 {
		t.Errorf("RungFits[1] = %+v, want height=1440 maxStreams=1", resp.VideoSessions.RungFits[1])
	}
}

// A box with no hw bench table (Classes() reports only software) must never
// surface a hollow "gpu" pool row - the panel would otherwise show a GPU
// budget on a host that has none.
func TestAdminGetSystemInfo_VideoSessions_Pools_NoHWTable_NoGPUPool(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			{Ladder: "software", Height: 1080, FPS: 60, RequiredFPS: 30, Passing: true},
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{
		classes:    []apptranscoding.LadderClass{apptranscoding.LadderClassSoftware},
		poolUsed:   map[apptranscoding.ResourcePool]float64{apptranscoding.PoolCPU: 0.431},
		poolBudget: map[apptranscoding.ResourcePool]float64{apptranscoding.PoolCPU: 1.0},
		poolRungs: map[apptranscoding.LadderClass][]apptranscoding.RungFit{
			apptranscoding.LadderClassSoftware: {{Height: 1080, Cost: 0.431, MaxStreams: 2}},
		},
	}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if len(resp.VideoSessions.Pools) != 1 {
		t.Fatalf("Pools len = %d, want 1 (cpu only)", len(resp.VideoSessions.Pools))
	}
	cpu := resp.VideoSessions.Pools[0]
	if cpu.Pool != "cpu" {
		t.Errorf("Pools[0].Pool = %q, want cpu", cpu.Pool)
	}
	if cpu.BudgetUsed != 0.431 || cpu.BudgetTotal != 1.0 {
		t.Errorf("cpu pool budgets = %v/%v, want 0.431/1.0", cpu.BudgetUsed, cpu.BudgetTotal)
	}
	if len(cpu.Classes) != 1 || cpu.Classes[0].LadderClass != "software" {
		t.Fatalf("cpu pool classes = %+v, want one software class", cpu.Classes)
	}
	if len(cpu.Classes[0].RungFits) != 1 || cpu.Classes[0].RungFits[0].Height != 1080 {
		t.Errorf("cpu software rung_fits = %+v, want [height=1080]", cpu.Classes[0].RungFits)
	}
}

// A box WITH a hw bench table gets both pools, each with its own independent
// budget - the whole point of pools existing instead of the misleading
// aggregate budget_used/budget_total sum.
func TestAdminGetSystemInfo_VideoSessions_Pools_WithHWTable_BothPools(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			{Ladder: "software", Height: 1080, FPS: 60, RequiredFPS: 30, Passing: true},
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{
		classes: []apptranscoding.LadderClass{apptranscoding.LadderClassHW, apptranscoding.LadderClassSoftware},
		poolUsed: map[apptranscoding.ResourcePool]float64{
			apptranscoding.PoolCPU: 0.431,
			apptranscoding.PoolGPU: 0.980,
		},
		poolBudget: map[apptranscoding.ResourcePool]float64{
			apptranscoding.PoolCPU: 1.0,
			apptranscoding.PoolGPU: 1.0,
		},
		poolRungs: map[apptranscoding.LadderClass][]apptranscoding.RungFit{
			apptranscoding.LadderClassSoftware: {{Height: 1080, Cost: 0.431, MaxStreams: 2}},
			apptranscoding.LadderClassHW:       {{Height: 1080, Cost: 0.245, MaxStreams: 4}},
		},
	}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if len(resp.VideoSessions.Pools) != 2 {
		t.Fatalf("Pools len = %d, want 2 (cpu + gpu)", len(resp.VideoSessions.Pools))
	}

	var cpu, gpu *eveyv1.VideoPool
	for _, p := range resp.VideoSessions.Pools {
		switch p.Pool {
		case "cpu":
			cpu = p
		case "gpu":
			gpu = p
		}
	}
	if cpu == nil || gpu == nil {
		t.Fatalf("expected both cpu and gpu pools, got %+v", resp.VideoSessions.Pools)
	}
	if cpu.BudgetUsed != 0.431 || cpu.BudgetTotal != 1.0 {
		t.Errorf("cpu pool budgets = %v/%v, want 0.431/1.0", cpu.BudgetUsed, cpu.BudgetTotal)
	}
	if gpu.BudgetUsed != 0.980 || gpu.BudgetTotal != 1.0 {
		t.Errorf("gpu pool budgets = %v/%v, want 0.980/1.0", gpu.BudgetUsed, gpu.BudgetTotal)
	}
	if len(gpu.Classes) != 1 || gpu.Classes[0].LadderClass != "hw" {
		t.Fatalf("gpu pool classes = %+v, want one hw class", gpu.Classes)
	}
	if len(gpu.Classes[0].RungFits) != 1 || gpu.Classes[0].RungFits[0].MaxStreams != 4 {
		t.Errorf("gpu hw rung_fits = %+v, want [maxStreams=4]", gpu.Classes[0].RungFits)
	}
}

// The admin's reduction is applied when the limit is ARMED, so the panel simply
// reads back what the limiter enforces - it must not re-derive it, which is how
// it used to report a limit nobody applied.
func TestAdminGetSystemInfo_VideoSessions_AdminOverrideReduces(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			{Ladder: "software", Height: 1080, FPS: 90, RequiredFPS: 30, Passing: true},
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{autoCap: 3, limit: 1}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions.AutoCapacity != 3 {
		t.Errorf("AutoCapacity = %d, want 3", resp.VideoSessions.AutoCapacity)
	}
	if resp.VideoSessions.EffectiveLimit != 1 {
		t.Errorf("EffectiveLimit = %d, want 1 (admin-reduced, read from the limiter)", resp.VideoSessions.EffectiveLimit)
	}
}

// The regression this replaces: the panel used to derive its own capacity from
// the tallest bench rung while admission enforced the per-pool budgets, so the
// two disagreed on the same card. Whatever the bench says, the reported limit
// is the enforced one.
func TestAdminGetSystemInfo_VideoSessions_ReportsTheEnforcedLimitNotABenchDerivation(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{
		BenchSamples: []domaintranscoding.BenchRungSample{
			// Tallest-rung ratio would say 2; the limiter admits 8.
			{Ladder: "software", Height: 1080, FPS: 60, RequiredFPS: 30, Passing: true},
		},
	}}
	d.videoLimiter = fakeVideoActiveReporter{autoCap: 8, limit: 8}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions.AutoCapacity != 8 || resp.VideoSessions.EffectiveLimit != 8 {
		t.Errorf("auto=%d effective=%d, want 8/8 - the bench ratio must not override the limiter",
			resp.VideoSessions.AutoCapacity, resp.VideoSessions.EffectiveLimit)
	}
	// The bench rung still answers "why", it just no longer answers "how many".
	if resp.VideoSessions.Evidence.Height != 1080 {
		t.Errorf("Evidence.Height = %d, want the bench rung kept as the narrative", resp.VideoSessions.Evidence.Height)
	}
}

func TestAdminGetSystemInfo_VideoSessions_NoPassingSample_FailSafe(t *testing.T) {
	d := newTestSystemHandler()
	d.calibrationSvc = fakeCalibrationSnapshot{capability: domaintranscoding.EncodeCapability{}}

	resp, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if resp.VideoSessions.AutoCapacity != 0 {
		t.Errorf("AutoCapacity = %d, want 0 - no limiter wired means nothing to report", resp.VideoSessions.AutoCapacity)
	}
	if resp.VideoSessions.Evidence.Derived {
		t.Error("expected Evidence.Derived=false with no bench samples")
	}
}

// memServerConfigRepo is the smallest store that can tell a real write from an
// echo - which is exactly what the previous tests could not do.
type memServerConfigRepo struct{ m map[string]string }

func (r *memServerConfigRepo) Get(_ context.Context, key string) (*shared.ServerConfigEntry, error) {
	v, ok := r.m[key]
	if !ok {
		return nil, shared.ErrNotFound
	}
	return &shared.ServerConfigEntry{Key: key, Value: v}, nil
}

func (r *memServerConfigRepo) Set(_ context.Context, key, value string) error {
	r.m[key] = value
	return nil
}

func (r *memServerConfigRepo) Delete(_ context.Context, key string) error {
	delete(r.m, key)
	return nil
}

func (r *memServerConfigRepo) List(_ context.Context) ([]*shared.ServerConfigEntry, error) {
	out := make([]*shared.ServerConfigEntry, 0, len(r.m))
	for k, v := range r.m {
		out = append(out, &shared.ServerConfigEntry{Key: k, Value: v})
	}
	return out, nil
}

// Both endpoints were stubs: Get returned an empty map, Update echoed the
// request back without writing. The old tests asserted the echo, so they passed
// on a handler that persisted nothing - the mobile admin panel showed "Config
// saved" over a no-op. These assert the STORE, which an echo cannot fake.
func TestAdminServerConfig_UpdateActuallyPersists(t *testing.T) {
	repo := &memServerConfigRepo{m: map[string]string{}}
	d := newTestSystemHandler()
	d.serverCfgSvc = appconfig.NewService(repo)
	ctx := context.Background()

	if _, err := d.UpdateServerConfig(ctx, &eveyv1.UpdateServerConfigRequest{
		Values: map[string]string{"transcoding.keyframe_backfill": "off"},
	}); err != nil {
		t.Fatalf("UpdateServerConfig: %v", err)
	}
	if got := repo.m["transcoding.keyframe_backfill"]; got != "off" {
		t.Errorf("the store holds %q, want %q - the write never reached it", got, "off")
	}

	resp, err := d.GetServerConfig(ctx, &eveyv1.GetServerConfigRequest{})
	if err != nil {
		t.Fatalf("GetServerConfig: %v", err)
	}
	if resp.Values["transcoding.keyframe_backfill"] != "off" {
		t.Errorf("Get returned %v, want the persisted value", resp.Values)
	}
}

// The whole config map went out raw: the provider API keys and the VAPID
// private key, to every administrator - and to every visitor of the public
// demo, where this read is open. Secrets come back masked like in the entry
// listing, and the masked map sent back whole keeps the stored values.
func TestAdminServerConfig_SecretsNeverLeaveInClear(t *testing.T) {
	repo := &memServerConfigRepo{m: map[string]string{
		"api.tmdb_key":      "tmdb-real",
		"vapid.private_key": "vapid-real",
		"vapid.public_key":  "vapid-pub",
		"smtp.password":     "hunter2",
		"api.empty_key":     "",
		"server.language":   "fr",
	}}
	d := newTestSystemHandler()
	d.serverCfgSvc = appconfig.NewService(repo)
	ctx := context.Background()

	resp, err := d.GetServerConfig(ctx, &eveyv1.GetServerConfigRequest{})
	if err != nil {
		t.Fatalf("GetServerConfig: %v", err)
	}
	for _, k := range []string{"api.tmdb_key", "vapid.private_key", "smtp.password"} {
		if resp.Values[k] != appconfig.SecretMask {
			t.Errorf("%s came back as %q, want the mask", k, resp.Values[k])
		}
	}
	if resp.Values["vapid.public_key"] != "vapid-pub" || resp.Values["server.language"] != "fr" || resp.Values["api.empty_key"] != "" {
		t.Errorf("non-secret or empty values were altered: %v", resp.Values)
	}

	if _, err := d.UpdateServerConfig(ctx, &eveyv1.UpdateServerConfigRequest{Values: resp.Values}); err != nil {
		t.Fatalf("UpdateServerConfig: %v", err)
	}
	if repo.m["api.tmdb_key"] != "tmdb-real" || repo.m["vapid.private_key"] != "vapid-real" {
		t.Errorf("sending the masked map back overwrote the stored secrets: %v", repo.m)
	}
}

// Without a wired service the endpoint must REFUSE, not report success: a
// silent no-op is what made the original bug invisible for so long.
func TestAdminServerConfig_UnwiredRefusesRatherThanLying(t *testing.T) {
	d := newTestSystemHandler()
	d.serverCfgSvc = nil

	if _, err := d.UpdateServerConfig(context.Background(), &eveyv1.UpdateServerConfigRequest{
		Values: map[string]string{"k": "v"},
	}); status.Code(err) != codes.Unimplemented {
		t.Errorf("got %v, want Unimplemented - a fake success is worse than an error", err)
	}
	if _, err := d.GetServerConfig(context.Background(), &eveyv1.GetServerConfigRequest{}); status.Code(err) != codes.Unimplemented {
		t.Errorf("got %v, want Unimplemented", err)
	}
}

// The wizard's server name used to be accepted and dropped. It must land under
// the SAME key the admin settings PUT uses and apply to the live config, so the
// login page and the mails carry it from the first boot on.
func TestAdminSetupWizard_PersistsAndAppliesServerName(t *testing.T) {
	repo := &memServerConfigRepo{m: map[string]string{}}
	d := newTestSystemHandler()
	d.serverCfgSvc = appconfig.NewService(repo)
	d.cfg = &config.Config{}
	if _, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername: "admin", AdminPassword: "password123", ServerName: "  Salon  ",
	}); err != nil {
		t.Fatalf("SetupWizard: %v", err)
	}
	if got := repo.m["server.name"]; got != "Salon" {
		t.Errorf("store server.name = %q, want Salon", got)
	}
	if got := d.cfg.EffectiveServerName(); got != "Salon" {
		t.Errorf("live name = %q, want Salon", got)
	}
	status, err := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
	if err != nil {
		t.Fatalf("GetSetupStatus: %v", err)
	}
	if status.ServerName != "Salon" {
		t.Errorf("setup status ServerName = %q, want Salon", status.ServerName)
	}
}

// A blank wizard name is "no choice": nothing is written and the public
// status reports the default rather than an empty string.
func TestAdminSetupWizard_BlankServerNameKeepsDefault(t *testing.T) {
	repo := &memServerConfigRepo{m: map[string]string{}}
	d := newTestSystemHandler()
	d.serverCfgSvc = appconfig.NewService(repo)
	if _, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername: "admin", AdminPassword: "password123", ServerName: "   ",
	}); err != nil {
		t.Fatalf("SetupWizard: %v", err)
	}
	if _, ok := repo.m["server.name"]; ok {
		t.Error("a blank name must not be persisted")
	}
	status, err := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
	if err != nil {
		t.Fatalf("GetSetupStatus: %v", err)
	}
	if status.ServerName != config.DefaultServerName {
		t.Errorf("ServerName = %q, want the default %q", status.ServerName, config.DefaultServerName)
	}
}

func TestAdminSetupWizard(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername: "admin",
		AdminPassword: "password123",
		AdminEmail:    "admin@test.com",
	})
	if err != nil {
		t.Fatalf("SetupWizard: %v", err)
	}
	if resp.AccessToken == "" {
		t.Error("expected non-empty access token")
	}
	if resp.RefreshToken == "" {
		t.Error("expected non-empty refresh token")
	}
	if resp.ServerId == "" {
		t.Error("expected non-empty server id")
	}

	_, err = d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername: "admin2",
		AdminPassword: "password456",
		AdminEmail:    "admin2@test.com",
	})
	if err == nil {
		t.Error("expected error on duplicate setup")
	}
}

func TestAdminSetupWizard_PostSetupRejected(t *testing.T) {
	d := newTestSystemHandler()
	// First setup - legitimate.
	if _, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername: "admin",
		AdminPassword: "password123",
		AdminEmail:    "admin@test.com",
	}); err != nil {
		t.Fatalf("first SetupWizard: %v", err)
	}

	// Second call with ServerLanguage/Region provided MUST reject with
	// AlreadyExists BEFORE any mutation. The source of truth is that Setup()
	// is invoked first in the handler; this test guards against regression
	// if someone reorders the calls again.
	_, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
		AdminUsername:  "attacker",
		AdminPassword:  "irrelevant",
		AdminEmail:     "x@x",
		ServerLanguage: "attacker-locale",
		ServerRegion:   "attacker-region",
	})
	if err == nil {
		t.Fatal("expected error - setup already done")
	}
	if code := status.Code(err); code != codes.AlreadyExists {
		t.Fatalf("expected AlreadyExists, got %v", code)
	}
}

// Bad wizard input on a fresh install must map to InvalidArgument, not a
// generic Internal (500): an empty username or a too-short password is the
// operator's input to fix, and the wizard needs the reason to show it.
func TestAdminSetupWizard_InvalidInput(t *testing.T) {
	cases := []struct {
		name          string
		username, pwd string
	}{
		{"empty username", "", "password123"},
		{"too-short password", "admin", "short"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := newTestSystemHandler()
			_, err := d.SetupWizard(context.Background(), &eveyv1.SetupWizardRequest{
				AdminUsername: tc.username,
				AdminPassword: tc.pwd,
				AdminEmail:    "admin@test.com",
			})
			if code := status.Code(err); code != codes.InvalidArgument {
				t.Fatalf("got code %v, want InvalidArgument", code)
			}
			// A rejected wizard must not have bootstrapped an admin.
			resp, serr := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
			if serr != nil {
				t.Fatalf("GetSetupStatus: %v", serr)
			}
			if resp.SetupComplete {
				t.Fatal("setup marked complete after an invalid wizard attempt")
			}
		})
	}
}

func TestAdminGetDashboard(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.GetDashboard(context.Background(), &eveyv1.GetDashboardRequest{})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if resp.TotalMediaItems != 0 {
		t.Errorf("expected 0 items, got %d", resp.TotalMediaItems)
	}
	if resp.TotalUsers != 0 {
		t.Errorf("expected 0 users, got %d", resp.TotalUsers)
	}
	if resp.CpuPercent < 0 || resp.CpuPercent > 100 {
		t.Errorf("CPU%% out of range: %.2f", resp.CpuPercent)
	}
	if resp.MemoryPercent < 0 || resp.MemoryPercent > 100 {
		t.Errorf("Memory%% out of range: %.2f", resp.MemoryPercent)
	}
}

func TestAdminGetDashboard_WithLibLister(t *testing.T) {
	d := newTestSystemHandler()
	d.libLister = &fakeAdminLibLister{
		libs: []*domainlibrary.Library{
			{ID: "lib-1", Paths: []string{"/tmp"}},
		},
	}
	resp, err := d.GetDashboard(context.Background(), &eveyv1.GetDashboardRequest{})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if len(resp.Storage) == 0 {
		t.Log("no storage info for /tmp (may be expected in CI)")
	}
}

// The clients' read-only locks and the credentials hint follow demo_mode, the
// network-settings lock follows demo_extended. The extended demo is a
// private instance with its own account: it must report demo_mode FALSE, or
// every client would grey out the very features the guest has to open.
func TestAdminGetSetupStatus_DemoLevels(t *testing.T) {
	for _, c := range []struct {
		name              string
		demo, extended    bool
		wantMode, wantExt bool
	}{
		{"production", false, false, false, false},
		{"public demo", true, false, true, false},
		{"extended demo", true, true, false, true},
	} {
		d := newTestSystemHandler()
		d.cfg = &config.Config{}
		d.cfg.Server.Demo, d.cfg.Server.DemoExtended = c.demo, c.extended
		resp, err := d.GetSetupStatus(context.Background(), &eveyv1.GetSetupStatusRequest{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if resp.DemoMode != c.wantMode || resp.DemoExtended != c.wantExt {
			t.Errorf("%s: demo_mode=%v demo_extended=%v, want %v %v", c.name, resp.DemoMode, resp.DemoExtended, c.wantMode, c.wantExt)
		}
		// The extended demo names what it still refuses, so the clients can
		// grey it; nothing is listed anywhere else.
		hasAudit := slices.Contains(resp.DemoLocked, "/evey.v1.AdminSessionService/GetAuditLog")
		hasLogs := slices.Contains(resp.DemoLocked, "GET /api/v1/admin/logs")
		if c.wantExt != hasAudit || c.wantExt != hasLogs || (!c.wantExt && len(resp.DemoLocked) > 0) {
			t.Errorf("%s: demo_locked=%v", c.name, resp.DemoLocked)
		}
	}
}

// The dashboard reports the disks the machine exposes: every physical disk
// with its wait, the rest and saturation lines, and a verdict per disk. It
// cannot assert values (the test host's disks are whatever they are), but a
// reported disk must be labelled and judged against the line it was given.
func TestAdminGetDashboard_DisksAreLabelledAndJudged(t *testing.T) {
	d := newTestSystemHandler()
	resp, err := d.GetDashboard(context.Background(), &eveyv1.GetDashboardRequest{})
	if err != nil {
		t.Fatalf("GetDashboard: %v", err)
	}
	if resp.IowaitPercent < 0 || resp.IowaitPercent > 100 {
		t.Errorf("iowait out of range: %.2f", resp.IowaitPercent)
	}
	if len(resp.Disks) == 0 {
		t.Skip("no physical disk visible from this host (no /proc/diskstats or sysfs)")
	}
	if resp.SaturationAwaitMs < sysinfo.SaturatedAwaitFloorMs {
		t.Errorf("saturation line %.1f under the floor", resp.SaturationAwaitMs)
	}
	for _, disk := range resp.Disks {
		if disk.Label == "" || disk.Device == "" {
			t.Errorf("unlabelled disk: %+v", disk)
		}
		want := sysinfo.DiskSaturated(disk.AwaitMs, resp.IdleDiskAwaitMs, disk.UtilPercent, resp.IowaitPercent)
		if disk.Saturated != want {
			t.Errorf("%s: saturated=%v, the thresholds say %v", disk.Device, disk.Saturated, want)
		}
	}
}

// SystemInfo.server_id was declared and read by the web and the phone, and
// never written: the admin page showed an empty "Server ID". It is the
// server's persisted identity, the same on every call.
func TestAdminGetSystemInfo_CarriesAStableServerID(t *testing.T) {
	repo := &memServerConfigRepo{m: map[string]string{}}
	d := newTestSystemHandler()
	d.serverCfgSvc = appconfig.NewService(repo)
	first, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if first.ServerId == "" {
		t.Fatal("server_id must be written")
	}
	d.serverCfgSvc = appconfig.NewService(repo) // a restart over the same store
	again, err := d.GetSystemInfo(context.Background(), &eveyv1.GetSystemInfoRequest{})
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}
	if again.ServerId != first.ServerId {
		t.Fatalf("server_id changed across a restart: %q then %q", first.ServerId, again.ServerId)
	}
}

// GetSealedSecret: this fake keeps no sealed secrets apart from its settings.
func (r *memServerConfigRepo) GetSealedSecret(ctx context.Context, key string) (*shared.ServerConfigEntry, error) {
	return r.Get(ctx, key)
}
