package mkv

import "testing"

func TestHasIndexDefect_IndexSparse(t *testing.T) {
	d := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "index-sparse", Detail: "60s hole"}}}
	if !d.HasIndexDefect() {
		t.Fatal("index-sparse must count as an index defect: video cues exist but leave a hole too wide to seek into")
	}
}

func TestWrongContainer(t *testing.T) {
	wc := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "wrong-container", Remedy: "rename or remux to MP4"}}}
	if !wc.WrongContainer() {
		t.Fatal("a wrong-container finding must be reported: a .mkv that is really MP4/MOV")
	}
	if wc.HasIndexDefect() {
		t.Fatal("wrong-container is NOT an index defect: there is no Matroska Cues to build, the remedy is rename/remux")
	}
	if (&Diagnosis{Findings: []DiagnosisFinding{{Kind: "no-index"}}}).WrongContainer() {
		t.Fatal("an ordinary index defect must not be reported as wrong-container")
	}
}

func TestMaxAudioDelayMs(t *testing.T) {
	// Multiple tracks: the result must be the MAX, not the first/last/any entry
	// (map iteration order is random, so a "return any" mutant would survive a
	// single-entry test).
	d := &Diagnosis{AudioDelaysMs: map[uint64]int64{1: 200, 2: 900, 3: 50}}
	if got := d.MaxAudioDelayMs(); got != 900 {
		t.Fatalf("MaxAudioDelayMs = %d, want 900 (the maximum across tracks)", got)
	}
	if got := (&Diagnosis{}).MaxAudioDelayMs(); got != 0 {
		t.Fatalf("no tracks must yield 0, got %d", got)
	}
}

func TestTrailingJunk(t *testing.T) {
	// Surplus bytes past the declared Segment end: the media is complete, so
	// this is trailing-junk (harmless rewrite), NOT damaged (resync) nor
	// truncated (re-download).
	tj := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "trailing-junk", Detail: "512 byte(s) beyond the declared Segment end"}}}
	if !tj.TrailingJunk() {
		t.Fatal("a trailing-junk finding must be reported")
	}
	if tj.Damaged() {
		t.Fatal("trailing junk is NOT mid-Segment damage: it must not be reported as damaged")
	}
	// Mid-Segment corruption is damaged, not trailing junk.
	dmg := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "damaged", Detail: "1 damaged range"}}}
	if !dmg.Damaged() {
		t.Fatal("a damaged finding must be reported as damaged")
	}
	if dmg.TrailingJunk() {
		t.Fatal("mid-Segment damage must not be reported as trailing junk")
	}
}

func TestIndexSparse_DetailAndPictureMissing(t *testing.T) {
	// mkvgo's own sentence is what the operator reads; a bare finding still
	// reports sparse, with the kind as the placeholder.
	withDetail := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "index-sparse", Detail: "the video cues leave a 44s hole", Remedy: "reindex"}}}
	if !withDetail.IndexSparse() || withDetail.IndexSparseDetail() != "the video cues leave a 44s hole" {
		t.Fatalf("detail = %q, want mkvgo's sentence", withDetail.IndexSparseDetail())
	}
	if withDetail.IndexSparsePictureMissing() {
		t.Fatal("a reindexable hole is not a hole in the picture")
	}
	bare := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "no-index"}, {Kind: "index-sparse"}}}
	if !bare.IndexSparse() || bare.IndexSparseDetail() != "index-sparse" {
		t.Fatalf("bare finding: detail = %q, want the kind as placeholder", bare.IndexSparseDetail())
	}
	// The hole is in the VIDEO: mkvgo keeps the kind and says "re-acquire".
	picture := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "index-sparse", Detail: "no picture packets for 3m12s", Remedy: "Re-acquire the source"}}}
	if !picture.IndexSparsePictureMissing() {
		t.Fatal("a re-acquire remedy on a sparse index means the picture itself is missing (case-insensitive)")
	}
	// Other kinds never count, even with a re-acquire remedy.
	other := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "truncated", Remedy: "re-acquire the source"}}}
	if other.IndexSparse() || other.IndexSparsePictureMissing() || other.IndexSparseDetail() != "" {
		t.Fatal("a non-sparse finding must not read as sparse")
	}
	if (&Diagnosis{}).IndexSparse() {
		t.Fatal("no findings = not sparse")
	}
}

// Cues that point past the end of a file that is otherwise complete are a
// stale index, not a lost tail: a reindex rebuilds them from the clusters.
func TestHasIndexDefect_CuesStale(t *testing.T) {
	d := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "cues-stale"}}}
	if !d.HasIndexDefect() {
		t.Fatal("cues-stale must route the file to a reindex")
	}
}

func TestNullPaddingAndContainerDamage(t *testing.T) {
	padded := &Diagnosis{Findings: []DiagnosisFinding{{Kind: "null-padding"}}}
	if !padded.NullPadding() || padded.Damaged() {
		t.Fatal("null padding is its own finding, not damage")
	}
	for _, tc := range []struct {
		name string
		d    *Diagnosis
		want int64
	}{
		{"clean", &Diagnosis{Healthy: true}, 0},
		{"trailing junk alone", &Diagnosis{Findings: []DiagnosisFinding{{Kind: "trailing-junk"}}}, 0},
		{"null padding: no size, never clean", padded, 1},
		{"damaged, measured", &Diagnosis{Findings: []DiagnosisFinding{{Kind: "damaged"}}, DamagedBytes: 4096}, 4096},
		{"damaged, unmeasured", &Diagnosis{Findings: []DiagnosisFinding{{Kind: "damaged"}}}, 1},
		{"damaged and padded: the damage counts", &Diagnosis{Findings: []DiagnosisFinding{{Kind: "null-padding"}, {Kind: "damaged"}}, DamagedBytes: 6}, 6},
	} {
		if got := tc.d.ContainerDamage(); got != tc.want {
			t.Errorf("%s: ContainerDamage = %d, want %d", tc.name, got, tc.want)
		}
	}
}
