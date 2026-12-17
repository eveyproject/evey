package library

import (
	"context"
	"log/slog"
	"maps"
	"math/bits"
	"slices"
	"sort"
	"strings"

	domainlibrary "github.com/eveyproject/evey/internal/domain/library"
)

// Season-level intro clustering (v2).
//
// The per-episode discovery in intro_audio_discovery.go anchors on a single
// target and confirms a shared run against a few siblings. This file
// generalises that to the WHOLE season: every episode contributes its cached
// Chromaprint fingerprint, we find the recurring intro SIGNATURE shared by the
// most episodes (each at its own free offset), and return a per-episode window.
// Like the discovery helpers, everything here is pure ([]uint32 in, results
// out) and unit-testable without ffmpeg/fpcalc.

// episodeFP is one episode's Chromaprint fingerprint over [0, windowSec].
type episodeFP struct {
	id string
	fp []uint32
}

// clusterParams tunes the season clustering. Defaults mirror discoverParams
// where they overlap (same seeded experiment), with a longer MinRunFrames so a
// short "previously on" recap shared across episodes can't pose as the intro.
type clusterParams struct {
	MaxFrameBits      int     // per-frame Hamming tolerance (of 32) for a frame to "match"
	MinRunFrames      int     // shortest accepted shared run (the intro signature length)
	MinStartFrames    int     // ignore signatures that start before this in an anchor (anti network-bumper at 0:00)
	SimThreshold      float64 // sliding similarity required to count an episode as a carrier
	KMin              int     // minimum carriers for a signature to form a family
	MaxAnchors        int     // bound the anchor pass so it stays sub-O(N^2) on long seasons
	SecondPassAnchors int     // anchors reserved for the episodes the first pass left uncovered
}

// Family thresholds. None is calibrated yet: they are the smallest values that still
// mean "recurs across the season" and "most witnesses agree".
const (
	familyMinCarriers     = 3
	attachProbeCarriers   = 5
	attachToleranceFrames = 16   // ~2s between two carriers' placements of the same window
	conflictSimMargin     = 0.05 // two families this close in score both stay plausible
	// sameWindowMinOverlap: two windows sharing at least this fraction of the shorter
	// one point at the same audio; less, and they are two candidates for the intro.
	sameWindowMinOverlap = 0.5
)

// defaultClusterParams returns the thresholds for a season. KMin is a fixed floor
// rather than a share of the season: an episode that matches nothing must not raise
// the bar for the others.
func defaultClusterParams(int) clusterParams {
	return clusterParams{
		// 12/32 bits, NOT the 6/32 some detectors use: tested 6/32 on a real
		// library and it broke cluster formation (a long-running series lost its
		// intro entirely) because cross-episode fingerprints from mixed sources
		// are noisy - dubs / repacks differ enough that the
		// theme exceeds 6 bits/frame across episodes. 12/32 is calibrated for that
		// noise; tightening it didn't sharpen the fused end anyway (the fusion's
		// scene-cut/silence votes dominate the boundary).
		MaxFrameBits: 12,
		MinRunFrames: 110, // ~13.6s @ 8.08fps - longer than discovery's 80 to reject short recaps
		// No 0:00 guard for the cluster: in ripped/remuxed media the intro very
		// often starts at the very beginning (no broadcast bumper to skip), so a
		// 25s floor (used by the per-episode discovery fallback) would miss those
		// entirely. The MinRunFrames length filter plus picking the longest shared
		// run are what keep a short recurring promo from posing as the intro.
		MinStartFrames:    0,
		SimThreshold:      0.65,
		KMin:              familyMinCarriers,
		MaxAnchors:        5,
		SecondPassAnchors: 3,
	}
}

// clusterCarrier is an episode that carries the season intro signature, with
// the offset (in fingerprint frames) where the signature sits in that episode.
type clusterCarrier struct {
	id           string
	offsetFrames int
	sim          float64
}

// seasonCluster is the winning intro signature plus the episodes carrying it.
type seasonCluster struct {
	sig      []uint32
	carriers []clusterCarrier
}

// chooseAnchorIndices spreads up to maxAnchors anchor positions evenly across
// [0, n), always including the first and last. Spreading (rather than taking
// the first few) catches intros that evolve mid-season and avoids anchoring
// only on early episodes. Returned indices are unique and ascending.
func chooseAnchorIndices(n, maxAnchors int) []int {
	if n <= 0 || maxAnchors <= 0 {
		return nil
	}
	if n <= maxAnchors || maxAnchors == 1 {
		idx := make([]int, 0, n)
		limit := n
		if maxAnchors == 1 {
			limit = 1
		}
		for i := range limit {
			idx = append(idx, i)
		}
		return idx
	}
	seen := make(map[int]bool, maxAnchors)
	idx := make([]int, 0, maxAnchors)
	for k := range maxAnchors {
		pos := k * (n - 1) / (maxAnchors - 1) // evenly spaced, inclusive of 0 and n-1
		if !seen[pos] {
			seen[pos] = true
			idx = append(idx, pos)
		}
	}
	return idx
}

// anchorProbe returns the longest run the anchor shares with any other episode
// (its candidate intro signature in the anchor's frame space), or nil when no
// shared run reaches MinRunFrames.
func anchorProbe(anchor episodeFP, eps []episodeFP, p clusterParams) []uint32 {
	bestStart, bestEnd, ok := 0, 0, false
	for i := range eps {
		if eps[i].id == anchor.id {
			continue
		}
		s, e, f := longestSharedRun(anchor.fp, eps[i].fp, p.MaxFrameBits, p.MinRunFrames, p.MinStartFrames)
		if f && (e-s) > (bestEnd-bestStart) {
			bestStart, bestEnd, ok = s, e, true
		}
	}
	if !ok {
		return nil
	}
	return anchor.fp[bestStart:bestEnd]
}

// scoreProbe finds every episode that carries the signature `probe` (sliding
// similarity >= SimThreshold) and records its per-episode offset.
func scoreProbe(probe []uint32, eps []episodeFP, p clusterParams) []clusterCarrier {
	var carriers []clusterCarrier
	for i := range eps {
		if len(eps[i].fp) < len(probe) {
			continue
		}
		off, sim := slidingChromaprint(probe, eps[i].fp)
		if sim >= p.SimThreshold && off >= 0 {
			carriers = append(carriers, clusterCarrier{id: eps[i].id, offsetFrames: off, sim: sim})
		}
	}
	return carriers
}

// familyMember is an episode served by a family: a carrier of its signature, or an
// episode attached through the carriers. offsetFrames places the signature in the
// episode; [start, end) is the initial window.
type familyMember struct {
	id           string
	family       int
	offsetFrames int
	start, end   int
	sim          float64
	attached     bool
	concordant   int
}

// familyDecision explains, per episode, why it is served or not.
type familyDecision struct {
	id         string
	admitted   bool
	reason     string
	family     int
	sim        float64
	concordant int
	rival      int // best competing family, -1 when none
	rivalSim   float64
}

// seasonFamilies is every distinct intro signature of a season with its members.
type seasonFamilies struct {
	families  []seasonCluster
	members   []familyMember
	decisions []familyDecision
}

// buildSeasonFamilies keeps every distinct signature that reaches KMin carriers,
// then gives each episode at most one family. The first pass ranks like the single
// winner it replaces, so the families it used to serve keep their carriers.
func buildSeasonFamilies(eps []episodeFP, p clusterParams) seasonFamilies {
	var out seasonFamilies
	if len(eps) >= p.KMin {
		var probes [][]uint32
		first := chooseAnchorIndices(len(eps), p.MaxAnchors)
		out.families = keepDistinctFamilies(nil, scoreFamilies(collectProbes(eps, first, &probes, p), eps, p))
		used := make(map[int]bool, len(first))
		for _, i := range first {
			used[i] = true
		}
		covered := make(map[string]bool)
		for _, f := range out.families {
			for _, c := range f.carriers {
				covered[c.id] = true
			}
		}
		var uncovered []int
		for i, ep := range eps {
			if !covered[ep.id] && !used[i] {
				uncovered = append(uncovered, i)
			}
		}
		var second []int
		for _, k := range chooseAnchorIndices(len(uncovered), p.SecondPassAnchors) {
			second = append(second, uncovered[k])
		}
		out.families = keepDistinctFamilies(out.families, scoreFamilies(collectProbes(eps, second, &probes, p), eps, p))
	}
	assignFamilies(eps, &out, p)
	return out
}

// collectProbes adds the anchors' candidate signatures that are not near-copies of
// one already collected, and returns the new ones.
func collectProbes(eps []episodeFP, anchors []int, seen *[][]uint32, p clusterParams) [][]uint32 {
	var added [][]uint32
	for _, ai := range anchors {
		probe := anchorProbe(eps[ai], eps, p)
		if probe == nil {
			continue
		}
		dup := false
		for _, kept := range *seen {
			if _, sim := slidingChromaprint(probe, kept); sim >= 0.9 {
				dup = true
				break
			}
		}
		if !dup {
			*seen = append(*seen, probe)
			added = append(added, probe)
		}
	}
	return added
}

// scoreFamilies scores each probe across the season and keeps those reaching KMin,
// most carriers first (tie: the longer, more specific signature).
func scoreFamilies(probes [][]uint32, eps []episodeFP, p clusterParams) []seasonCluster {
	var fams []seasonCluster
	for _, probe := range probes {
		if carriers := scoreProbe(probe, eps, p); len(carriers) >= p.KMin {
			fams = append(fams, seasonCluster{sig: probe, carriers: carriers})
		}
	}
	sort.SliceStable(fams, func(i, j int) bool {
		if len(fams[i].carriers) != len(fams[j].carriers) {
			return len(fams[i].carriers) > len(fams[j].carriers)
		}
		return len(fams[i].sig) > len(fams[j].sig)
	})
	return fams
}

// keepDistinctFamilies appends the candidates that are not a redundant view of a
// kept family: most of their carriers place both signatures at one consistent shift
// AND overlapping or adjacent, i.e. the same passage, or the next piece of it, seen
// from another anchor. Two passages a constant distance apart stay distinct.
func keepDistinctFamilies(kept, candidates []seasonCluster) []seasonCluster {
	for _, c := range candidates {
		redundant := false
		for _, k := range kept {
			if sameFamily(k, c) {
				redundant = true
				break
			}
		}
		if !redundant {
			kept = append(kept, c)
		}
	}
	return kept
}

func sameFamily(a, b seasonCluster) bool {
	aByID := carrierIndex(a.carriers)
	var shifts []int
	for _, cb := range b.carriers {
		ca, ok := aByID[cb.id]
		if !ok {
			continue
		}
		shifts = append(shifts, cb.offsetFrames-ca.offsetFrames)
	}
	if len(shifts) == 0 {
		return false
	}
	med := medianInt(shifts)
	// b placed at shift d from a touches it when d lies in [-len(b), len(a)], give or
	// take the tolerance.
	if med < -len(b.sig)-attachToleranceFrames || med > len(a.sig)+attachToleranceFrames {
		return false
	}
	consistent := 0
	for _, s := range shifts {
		if absInt(s-med) <= attachToleranceFrames {
			consistent++
		}
	}
	return 2*consistent > len(b.carriers)
}

// assignFamilies gives every episode its best family: the highest similarity among
// the families carrying it, else an attachment through the carriers. Two families
// placing the episode on different audio with close scores leave it without a hint.
func assignFamilies(eps []episodeFP, out *seasonFamilies, p clusterParams) {
	byID := make(map[string][]uint32, len(eps))
	for _, ep := range eps {
		byID[ep.id] = ep.fp
	}
	idx := make([]map[string]clusterCarrier, len(out.families))
	for fi, f := range out.families {
		idx[fi] = carrierIndex(f.carriers)
	}
	for _, ep := range eps {
		var cands []familyMember
		for fi, f := range out.families {
			if c, ok := idx[fi][ep.id]; ok {
				cands = append(cands, familyMember{id: ep.id, family: fi, offsetFrames: c.offsetFrames,
					start: c.offsetFrames, end: c.offsetFrames + len(f.sig), sim: c.sim})
			}
		}
		reason := "carrier"
		if len(cands) == 0 {
			reason = "attached"
			for fi, f := range out.families {
				if m, ok := attachToFamily(ep, f, byID, p); ok {
					m.family = fi
					cands = append(cands, m)
				}
			}
		}
		d := familyDecision{id: ep.id, family: -1, rival: -1}
		if len(cands) == 0 {
			d.reason = "no_family"
			if len(out.families) > 0 {
				d.reason = "no_concordant_carriers"
			}
			out.decisions = append(out.decisions, d)
			continue
		}
		best := 0
		for i := range cands {
			if cands[i].sim > cands[best].sim {
				best = i
			}
		}
		b := cands[best]
		d.family, d.sim, d.concordant = b.family, b.sim, b.concordant
		for i, c := range cands {
			if i == best || sameWindow(c.start, c.end, b.start, b.end) {
				continue
			}
			if d.rival < 0 || c.sim > d.rivalSim {
				d.rival, d.rivalSim = c.family, c.sim
			}
		}
		if d.rival >= 0 && b.sim-d.rivalSim <= conflictSimMargin {
			d.reason = "conflict"
			out.decisions = append(out.decisions, d)
			continue
		}
		d.admitted, d.reason = true, reason
		out.decisions = append(out.decisions, d)
		out.members = append(out.members, b)
	}
}

// attachToFamily compares an episode no signature reached with up to
// attachProbeCarriers carriers spread over the family. It is admitted when a strict
// majority of them share a run with it that covers their signature, lands at the same
// placement in the episode AND covers the same audio, as sameWindow means it: runs at
// one placement on disjoint pieces of the signature, or meeting on a few frames, agree
// on nothing. The window is the median of those runs, never their union.
func attachToFamily(ep episodeFP, f seasonCluster, byID map[string][]uint32, p clusterParams) (familyMember, bool) {
	var reps []clusterCarrier
	for _, k := range chooseAnchorIndices(len(f.carriers), attachProbeCarriers) {
		reps = append(reps, f.carriers[k])
	}
	type run struct{ start, end, sigOff int }
	var runs []run
	for _, r := range reps {
		s, e, shift, ok := longestSharedRunShift(ep.fp, byID[r.id], p.MaxFrameBits, p.MinRunFrames, p.MinStartFrames)
		if !ok || !rangesOverlap(s+shift, e+shift, r.offsetFrames, r.offsetFrames+len(f.sig)) {
			continue
		}
		runs = append(runs, run{start: s, end: e, sigOff: r.offsetFrames - shift})
	}
	var group []run
	for i, a := range runs {
		g := []run{a}
		lo, hi := a.start, a.end
		for j, b := range runs {
			if j == i || absInt(a.sigOff-b.sigOff) > attachToleranceFrames || !sameWindow(lo, hi, b.start, b.end) {
				continue
			}
			g = append(g, b)
			lo, hi = max(lo, b.start), min(hi, b.end)
		}
		if len(g) > len(group) {
			group = g
		}
	}
	if 2*len(group) <= len(reps) {
		return familyMember{}, false
	}
	starts, ends, offs := make([]int, len(group)), make([]int, len(group)), make([]int, len(group))
	for i, g := range group {
		starts[i], ends[i], offs[i] = g.start, g.end, g.sigOff
	}
	m := familyMember{id: ep.id, offsetFrames: medianInt(offs), start: medianInt(starts), end: medianInt(ends),
		attached: true, concordant: len(group)}
	if len(ep.fp) >= len(f.sig) {
		_, m.sim = slidingChromaprint(f.sig, ep.fp)
	}
	return m, true
}

// memberWindow is a member's served audio window, widened edge by edge where most
// carriers agree. An attached episode starts from the median of its concordant runs.
func memberWindow(eps []episodeFP, f seasonCluster, m familyMember) (int, int) {
	if m.attached {
		return extendSeededWindow(eps, f, m.id, m.offsetFrames, m.start, m.end)
	}
	return extendCarrierWindow(eps, f, clusterCarrier{id: m.id, offsetFrames: m.offsetFrames})
}

func carrierIndex(cs []clusterCarrier) map[string]clusterCarrier {
	m := make(map[string]clusterCarrier, len(cs))
	for _, c := range cs {
		m[c.id] = c
	}
	return m
}

func rangesOverlap(s1, e1, s2, e2 int) bool { return s1 < e2 && s2 < e1 }

func sameWindow(s1, e1, s2, e2 int) bool {
	shared := min(e1, e2) - max(s1, s2)
	return float64(shared) >= sameWindowMinOverlap*float64(min(e1-s1, e2-s2))
}

func medianInt(v []int) int {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[(len(s)-1)/2]
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Seeded extension: the strict cluster decides whether and where the intro is; a run
// that tolerates short gaps then widens each carrier's own window. A dub or remix breaks
// the strict run after ~14s on some seasons (Billions S06: 14s found of a 27s intro).
const (
	seedExtendMaxBits = 6 // strict per-frame match: gaps make a loose threshold chain noise
	seedExtendGapSec  = 3.5
)

// Each edge of a seeded window moves only when most of the compared carriers agree on
// it: one carrier sharing an episode's title card, or the tail of its cold open, must
// not stretch the window for the whole family. Not calibrated: a strict majority, and
// the same ~2s that tells two placements of one window apart.
const (
	edgeAgreeToleranceFrames = 16
	edgeAgreeMajority        = 0.5 // fraction of the compared carriers that must be exceeded
)

// extendCarrierWindow returns carrier c's window in frames: its signature placement,
// each edge widened where most other carriers share gap-tolerant audio past it.
func extendCarrierWindow(eps []episodeFP, cl seasonCluster, c clusterCarrier) (int, int) {
	return extendSeededWindow(eps, cl, c.id, c.offsetFrames, c.offsetFrames, c.offsetFrames+len(cl.sig))
}

// extendSeededWindow widens [s0, e0) of episode id, whose signature sits at offset.
// Every other carrier is compared at their mutual alignment; the run they share
// proposes a new start when it begins before s0 and a new end when it ends past e0.
// A run that does not overlap the window proposes nothing, so the extension can widen
// a confirmed intro but never move it or create one. Each edge moves to the median of
// the largest group of proposals within edgeAgreeToleranceFrames, when that group is
// a strict majority of ALL the carriers compared: one that keeps the edge is no vote
// for moving it. Without such a majority the edge stays put.
func extendSeededWindow(eps []episodeFP, cl seasonCluster, id string, offset, s0, e0 int) (int, int) {
	var self []uint32
	byID := make(map[string][]uint32, len(eps))
	for _, ep := range eps {
		byID[ep.id] = ep.fp
		if ep.id == id {
			self = ep.fp
		}
	}
	gap := msToFrames(seedExtendGapSec * 1000)
	var earlier, later []int
	compared := 0
	for _, o := range cl.carriers {
		if o.id == id {
			continue
		}
		compared++
		s, e := gapRunAtShift(self, byID[o.id], o.offsetFrames-offset, seedExtendMaxBits, gap)
		if e <= s || s >= e0 || e <= s0 {
			continue
		}
		if s < s0 {
			earlier = append(earlier, s)
		}
		if e > e0 {
			later = append(later, e)
		}
	}
	return agreedEdge(earlier, compared, s0), agreedEdge(later, compared, e0)
}

// agreedEdge is the median of the largest group of extensions lying within
// edgeAgreeToleranceFrames of one another, or fallback when that group is no strict
// majority of the compared carriers.
func agreedEdge(extensions []int, compared, fallback int) int {
	if len(extensions) == 0 {
		return fallback
	}
	sorted := slices.Clone(extensions)
	slices.Sort(sorted)
	best, bestLo := 0, 0
	lo := 0
	for hi := range sorted {
		for sorted[hi]-sorted[lo] > edgeAgreeToleranceFrames {
			lo++
		}
		if hi-lo+1 > best {
			best, bestLo = hi-lo+1, lo
		}
	}
	if float64(best) <= edgeAgreeMajority*float64(compared) {
		return fallback
	}
	return medianInt(sorted[bestLo : bestLo+best])
}

// gapRunAtShift is the longest run of a against b at ONE alignment (b index = a index +
// off) where frames match within maxBits and consecutive matches are at most gapFrames
// apart. Returns [start, end) in a, or (0, 0) when nothing matches.
func gapRunAtShift(a, b []uint32, off, maxBits, gapFrames int) (int, int) {
	bestS, bestE, runS, last := 0, 0, -1, -1
	for i := max(0, -off); i < min(len(a), len(b)-off); i++ {
		if bits.OnesCount32(a[i]^b[i+off]) > maxBits {
			continue
		}
		if runS >= 0 && i-last <= gapFrames {
			last = i
			continue
		}
		if runS >= 0 && last+1-runS > bestE-bestS {
			bestS, bestE = runS, last+1
		}
		runS, last = i, i
	}
	if runS >= 0 && last+1-runS > bestE-bestS {
		bestS, bestE = runS, last+1
	}
	return bestS, bestE
}

// seasonClusterEpisodeCap bounds how many episodes the clustering fingerprints,
// keeping the anchor/score passes affordable on very long single seasons.
const seasonClusterEpisodeCap = 40

// clusterSeasonIntro fingerprints every episode of the season once (cached) and
// clusters the recurring intro shared across the season. It returns a per-
// episode intro hint (a raw, un-refined window) keyed by media item id, or nil
// when the feature is off, audio is unavailable, or no signature reaches KMin
// carriers. It forks no ffmpeg beyond the cached Chromaprint compute - the
// per-carrier boundary refinement happens later, in the per-episode pipeline.
func (s *IntroDetectionService) clusterSeasonIntro(ctx context.Context, parentID string) map[string]domainlibrary.MediaSegment {
	hints, _ := s.clusterSeasonOutcomes(ctx, parentID)
	return hints
}

// seasonOutcome is an episode's final word from the season pass, after the start cap
// and the picture check: served with the bounds handed on, or why not.
type seasonOutcome struct {
	id             string
	served         bool
	reason         string
	family         int
	startMs, endMs int64
}

// Final reasons besides the family decisions' own.
const (
	outcomeNoFingerprint  = "no_fingerprint"
	outcomePastStartCap   = "past_start_cap"
	outcomeNotServedByRun = "not_served"
)

// clusterSeasonOutcomes is clusterSeasonIntro with one outcome per candidate episode,
// each also logged.
func (s *IntroDetectionService) clusterSeasonOutcomes(ctx context.Context, parentID string) (map[string]domainlibrary.MediaSegment, []seasonOutcome) {
	cfg := loadIntroConfig(ctx, s.configRepo)
	if !cfg.SeasonClusterEnabled || s.chromaprinter == nil {
		return nil, nil
	}
	episodeType := string(domainlibrary.Episode)
	var candidates []*domainlibrary.MediaItem
	for offset := 0; len(candidates) < seasonClusterEpisodeCap; offset += 200 {
		page, err := s.mediaItems.List(ctx, domainlibrary.ListMediaItemsFilter{
			ParentID: &parentID, Type: &episodeType, Limit: 200, Offset: offset,
		})
		if err != nil || len(page) == 0 {
			break
		}
		for _, ep := range page {
			if ep.File == nil || ep.File.Path == "" {
				continue
			}
			candidates = append(candidates, ep)
			if len(candidates) >= seasonClusterEpisodeCap {
				break
			}
		}
		if len(page) < 200 {
			break
		}
	}

	// One batched cache read for the whole season instead of one Get per
	// episode; only the misses (or stale entries) go through the per-episode
	// compute+upsert path.
	prefetched := s.prefetchAudioFingerprints(ctx, candidates, discoverWindowSec)
	var eps []episodeFP
	for _, ep := range candidates {
		fp, ok := prefetched[string(ep.ID)]
		if !ok {
			var ferr error
			fp, ferr = s.extractEpisodeAudioCached(ctx, ep, discoverWindowSec)
			if ferr != nil || len(fp) == 0 {
				continue
			}
		}
		eps = append(eps, episodeFP{id: string(ep.ID), fp: fp})
	}
	p := defaultClusterParams(len(eps))
	fams := buildSeasonFamilies(eps, p)
	logFamilyDecisions(ctx, parentID, eps, fams, p)
	paths := make(map[string]string, len(candidates))
	for _, ep := range candidates {
		paths[string(ep.ID)] = ep.File.Path
	}
	out := make(map[string]domainlibrary.MediaSegment, len(fams.members))
	drops := map[string]string{}
	for fi, fam := range fams.families {
		s.serveFamily(ctx, cfg, eps, len(candidates), fam, fi, fams.members, paths, out, drops)
	}
	// The episodes no family served: their title card may still place the intro.
	s.servePictureAnchored(ctx, cfg, parentID, candidates, eps, paths, out, drops)
	outcomes := seasonOutcomes(candidates, fams, out, drops)
	for _, o := range outcomes {
		slog.InfoContext(ctx, "intro_detection: season intro outcome",
			slog.String("parent_id", parentID),
			slog.String("media_id", o.id),
			slog.Bool("served", o.served),
			slog.String("reason", o.reason),
			slog.Int("family", o.family),
			slog.Int64("start_ms", o.startMs),
			slog.Int64("end_ms", o.endMs))
	}
	if len(out) == 0 {
		return nil, outcomes
	}
	return out, outcomes
}

// seasonOutcomes gives every candidate its final outcome: the family decision for
// those it did not admit, the serving filters' drop reason, or the served bounds.
func seasonOutcomes(candidates []*domainlibrary.MediaItem, fams seasonFamilies, out map[string]domainlibrary.MediaSegment, drops map[string]string) []seasonOutcome {
	decisions := make(map[string]familyDecision, len(fams.decisions))
	for _, d := range fams.decisions {
		decisions[d.id] = d
	}
	outcomes := make([]seasonOutcome, 0, len(candidates))
	for _, ep := range candidates {
		id := string(ep.ID)
		d, ok := decisions[id]
		o := seasonOutcome{id: id, family: -1, reason: outcomeNoFingerprint}
		switch {
		case !ok:
		case !d.admitted:
			o.reason = d.reason
		default:
			o.family, o.reason = d.family, d.reason
			if h, served := out[id]; served {
				o.served, o.startMs, o.endMs = true, h.StartMs, h.EndMs
			} else if r, dropped := drops[id]; dropped {
				o.reason = r
			} else {
				o.reason = outcomeNotServedByRun
			}
		}
		// The picture-anchored fallback serves or explains the episodes the
		// families left out.
		if h, served := out[id]; served && h.Source == SourcePictureAudio {
			o.served, o.reason, o.startMs, o.endMs = true, outcomePicture, h.StartMs, h.EndMs
		} else if r, dropped := drops[id]; dropped && !o.served && strings.HasPrefix(r, "picture_too") {
			o.reason = r
		}
		outcomes = append(outcomes, o)
	}
	return outcomes
}

// serveFamily turns one family's members into hints. The carriers go through the start
// cap, the extension and the picture check exactly as the single cluster did; attached
// episodes go through the cap and the picture check, judged against the carriers on a
// copy so the carriers' own hints do not move.
func (s *IntroDetectionService) serveFamily(ctx context.Context, cfg introConfig, eps []episodeFP, seasonSize int, fam seasonCluster, fi int, members []familyMember, paths map[string]string, out map[string]domainlibrary.MediaSegment, drops map[string]string) {
	hint := func(st, en int) domainlibrary.MediaSegment {
		return domainlibrary.MediaSegment{Type: "intro", StartMs: framesToMs(st), EndMs: framesToMs(en), Source: "audio_cluster", Confidence: 0.9}
	}
	carriers := make(map[string]domainlibrary.MediaSegment)
	attached := make(map[string]domainlibrary.MediaSegment)
	var carrierOrder, fullOrder []string
	// The family's profile, read on every carrier BEFORE the start cap: dropping the
	// deep carriers must not make a scattered family look regular.
	var starts []float64
	dropped := 0
	for _, m := range members {
		if m.family != fi {
			continue
		}
		var window [2]int
		if !m.attached {
			window[0], window[1] = memberWindow(eps, fam, m)
			starts = append(starts, float64(framesToMs(window[0]))/1000)
		}
		// Same cap as the pHash pass: a recurring segment sitting deeper than
		// MaxIntroStartMs is an in-episode element (chapter card, flashback),
		// not a title sequence.
		if cfg.MaxIntroStartMs > 0 && framesToMs(m.start) > cfg.MaxIntroStartMs {
			drops[m.id] = outcomePastStartCap
			dropped++
			continue
		}
		if m.attached {
			attached[m.id] = hint(memberWindow(eps, fam, m))
		} else {
			carriers[m.id] = hint(window[0], window[1])
			carrierOrder = append(carrierOrder, m.id)
		}
		fullOrder = append(fullOrder, m.id)
	}
	ambiguous := ambiguousSignature(float64(framesToMs(len(fam.sig)))/1000, starts)
	// A family short of half the season has no majority to vouch for it: an ambiguous
	// one is served only on pictures that were actually judged. The season counts
	// every candidate episode, fingerprinted or not.
	failClosed := 2*familySize(members, fi) < seasonSize
	if len(attached) > 0 {
		all := make(map[string]domainlibrary.MediaSegment, len(carriers)+len(attached))
		maps.Copy(all, carriers)
		maps.Copy(all, attached)
		attachedDrops := s.widenHintsByFrames(ctx, fullOrder, paths, all, ambiguous, failClosed)
		for id := range attached {
			if h, ok := all[id]; ok {
				out[id] = h
			} else if r, dropped := attachedDrops[id]; dropped {
				drops[id] = r
			}
		}
	}
	maps.Copy(drops, s.widenHintsByFrames(ctx, carrierOrder, paths, carriers, ambiguous, failClosed))
	maps.Copy(out, carriers)
	slog.InfoContext(ctx, "intro_detection: season family served",
		slog.Int("family", fi),
		slog.Int("carriers", len(carrierOrder)),
		slog.Int("attached", len(attached)),
		slog.Int("dropped_past_start_cap", dropped),
		slog.Int("sig_frames", len(fam.sig)))
}

func familySize(members []familyMember, fi int) int {
	n := 0
	for _, m := range members {
		if m.family == fi {
			n++
		}
	}
	return n
}

func logFamilyDecisions(ctx context.Context, parentID string, eps []episodeFP, fams seasonFamilies, p clusterParams) {
	carriers, attached, conflicts := 0, 0, 0
	for _, d := range fams.decisions {
		switch {
		case d.admitted && d.reason == "attached":
			attached++
		case d.admitted:
			carriers++
		case d.reason == "conflict":
			conflicts++
		}
		slog.InfoContext(ctx, "intro_detection: season family decision",
			slog.String("parent_id", parentID),
			slog.String("media_id", d.id),
			slog.Bool("admitted", d.admitted),
			slog.String("reason", d.reason),
			slog.Int("family", d.family),
			slog.Float64("sim", d.sim),
			slog.Int("concordant_carriers", d.concordant),
			slog.Int("rival_family", d.rival),
			slog.Float64("rival_sim", d.rivalSim))
	}
	slog.InfoContext(ctx, "intro_detection: season cluster",
		slog.String("parent_id", parentID),
		slog.Int("fingerprints", len(eps)),
		slog.Int("floor", p.KMin),
		slog.Int("families", len(fams.families)),
		slog.Int("carriers", carriers),
		slog.Int("attached", attached),
		slog.Int("conflicts", conflicts))
}
