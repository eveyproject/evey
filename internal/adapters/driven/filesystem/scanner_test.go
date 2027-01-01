package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/domain/library"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScan_FindsVideoFiles(t *testing.T) {
	dir := t.TempDir()

	files := []string{
		"movie.mkv", "show.mp4", "clip.avi",
		"document.pdf", "image.jpg", "readme.txt",
	}
	for _, f := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, f), []byte("x"), 0644))
	}

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, 3)

	names := make(map[string]bool)
	for _, f := range found {
		names[filepath.Base(f.Path)] = true
	}
	assert.True(t, names["movie.mkv"])
	assert.True(t, names["show.mp4"])
	assert.True(t, names["clip.avi"])
}

func TestScan_FlagsEmptyFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "full.mkv"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty.mkv"), nil, 0644))

	found, err := NewScanner().Scan(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, found, 2)
	for _, f := range found {
		assert.Equal(t, filepath.Base(f.Path) == "empty.mkv", f.Empty, f.Path)
	}
}

func TestScan_SkipsHiddenDirs(t *testing.T) {
	dir := t.TempDir()

	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".hidden"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".hidden", "secret.mkv"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "visible.mkv"), []byte("x"), 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, 1)
	assert.Equal(t, "visible.mkv", filepath.Base(found[0].Path))
}

func TestScan_SkipsHiddenFiles(t *testing.T) {
	dir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".hidden.mkv"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "normal.mkv"), []byte("x"), 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, 1)
	assert.Equal(t, "normal.mkv", filepath.Base(found[0].Path))
}

func TestScan_RecursiveSubdirs(t *testing.T) {
	dir := t.TempDir()

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Season 1"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Season 2"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Season 1", "ep1.mkv"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Season 2", "ep1.mkv"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "movie.mp4"), []byte("x"), 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, 3)
}

func TestScan_EmptyDir(t *testing.T) {
	dir := t.TempDir()

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Empty(t, found)
}

func TestScan_AllVideoExtensions(t *testing.T) {
	dir := t.TempDir()

	exts := []string{".mkv", ".mp4", ".avi", ".mov", ".wmv", ".flv", ".webm", ".m4v", ".ts", ".m2ts", ".mpg", ".mpeg", ".3gp", ".ogv", ".vob"}
	for _, ext := range exts {
		// .ts and .m2ts now require the MPEG-TS sync byte (0x47) at offset 0.
		content := []byte("x")
		if ext == ".ts" || ext == ".m2ts" {
			content = []byte{0x47}
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, "video"+ext), content, 0644))
	}

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, len(exts))
}

func TestScan_RejectsTextFileWithTsExtension(t *testing.T) {
	dir := t.TempDir()

	// TypeScript source masquerading as a transport stream.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "front-bridge.ts"), []byte("export interface FrontModule {}\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.m2ts"), []byte("import x from 'y'\n"), 0644))
	// Real TS / M2TS streams pass through.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "real.ts"), []byte{0x47, 0x00, 0x00, 0x00, 0x00}, 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "real.m2ts"), []byte{0x00, 0x00, 0x00, 0x00, 0x47}, 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, found, 2)

	names := map[string]bool{}
	for _, f := range found {
		names[filepath.Base(f.Path)] = true
	}
	assert.True(t, names["real.ts"])
	assert.True(t, names["real.m2ts"])
}

func TestScan_CaseInsensitiveExtension(t *testing.T) {
	dir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dir, "movie.MKV"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "movie.Mp4"), []byte("x"), 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	assert.Len(t, found, 2)
}

func TestScan_NonexistentDir(t *testing.T) {
	s := NewScanner()
	found, err := s.Scan(context.Background(), "/nonexistent/path/12345")
	require.Error(t, err)
	assert.Empty(t, found)
}

func TestScan_ContextCancellation(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("x"), 0644))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	s := NewScanner()
	_, err := s.Scan(ctx, dir)
	assert.Error(t, err)
}

func TestScan_FileSize(t *testing.T) {
	dir := t.TempDir()

	content := make([]byte, 1024)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "movie.mkv"), content, 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, int64(1024), found[0].Size)
}

func TestParseYear_FileThenFolder(t *testing.T) {
	s := NewScanner()
	require.NotNil(t, s.ParseYear("/media/Caminandes Llama Drama (2013).mkv"))
	assert.Equal(t, 2013, *s.ParseYear("/media/Caminandes Llama Drama (2013).mkv"))
	require.NotNil(t, s.ParseYear("/media/Dune (2021)/movie.mkv"))
	assert.Equal(t, 2021, *s.ParseYear("/media/Dune (2021)/movie.mkv"))
	assert.Nil(t, s.ParseYear("/media/untitled/movie.mkv"))
}

// A library root that is a symbolic link is walked through the link: the walk
// does not follow links by itself, so a linked root used to be visited as one
// file and yield nothing, which read as an empty mount. The paths found keep
// the configured root as their prefix, the one the catalog is keyed on.
func TestScan_SymlinkedRootIsWalked(t *testing.T) {
	target := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(target, "movie.mkv"), []byte("x"), 0644))
	link := filepath.Join(t.TempDir(), "movies")
	require.NoError(t, os.Symlink(target, link))

	found, err := NewScanner().Scan(context.Background(), link)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, filepath.Join(link, "movie.mkv"), found[0].Path)
}

// A film reached through a symbolic link is recorded with the size and date of
// the film: the link's own would never match what the later steps read on disk.
// A link to a folder is left out; a link whose target is absent is reported
// as such, so its film is not taken for deleted.
func TestScan_LinkedFileCarriesItsTargetSizeAndDate(t *testing.T) {
	target := filepath.Join(t.TempDir(), "elsewhere.mkv")
	require.NoError(t, os.WriteFile(target, make([]byte, 4096), 0644))
	want, err := os.Stat(target)
	require.NoError(t, err)
	root := t.TempDir()
	require.NoError(t, os.Symlink(target, filepath.Join(root, "movie.mkv")))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "folder.mkv")))
	require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "broken.mkv")))

	found, err := NewScanner().Scan(context.Background(), root)
	require.NoError(t, err)
	require.Len(t, found, 2)
	assert.Equal(t, library.ScannedFile{Path: filepath.Join(root, "broken.mkv"), TargetMissing: true}, found[0])
	assert.Equal(t, filepath.Join(root, "movie.mkv"), found[1].Path)
	assert.False(t, found[1].TargetMissing)
	assert.Equal(t, int64(4096), found[1].Size)
	assert.True(t, want.ModTime().Equal(found[1].ModTime))
}

// A root that resolves to a file is not a library: said as an error, so the
// scan reports the path instead of walking nothing in silence.
func TestScan_RootThatIsAFileIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "movie.mkv")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0644))

	_, err := NewScanner().Scan(context.Background(), file)
	require.Error(t, err)
}

func TestScan_SeasonFolderLayoutYieldsEpisodes(t *testing.T) {
	dir := t.TempDir()
	show := filepath.Join(dir, "Show Name (2019)", "Season 2")
	require.NoError(t, os.MkdirAll(show, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(show, "03 - Pilot.mkv"), []byte("x"), 0644))

	s := NewScanner()
	found, err := s.Scan(context.Background(), dir)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, library.Episode, found[0].Type)
	assert.Equal(t, "Show Name", found[0].Title)
	require.NotNil(t, found[0].Season)
	assert.Equal(t, 2, *found[0].Season)
	require.NotNil(t, found[0].Episode)
	assert.Equal(t, 3, *found[0].Episode)
	require.NotNil(t, found[0].Year)
	assert.Equal(t, 2019, *found[0].Year)
	assert.True(t, found[0].FolderSeason)
	assert.Equal(t, "03 Pilot", found[0].NameTitle)
	// The heal reads the file name's title: a movie is named by its file.
	assert.Equal(t, "03 Pilot", s.ParseTitle(found[0].Path))
}

// A sample is never indexed, in any library; another extra is listed with
// its kind, for the TV scan to leave out and a movie library to keep.
func TestScan_SkipsSamplesAndMarksExtras(t *testing.T) {
	dir := t.TempDir()
	season := filepath.Join(dir, "Show", "Season 1")
	require.NoError(t, os.MkdirAll(filepath.Join(season, "Sample"), 0o755))
	for _, f := range []string{
		filepath.Join(season, "Show.S01E01.mkv"),
		filepath.Join(season, "show-sample.mkv"),
		filepath.Join(season, "Sample", "show.mkv"),
		filepath.Join(season, "Trailer.mkv"),
		filepath.Join(dir, "Sample.2019.mkv"),
	} {
		require.NoError(t, os.WriteFile(f, []byte("x"), 0o644))
	}

	found, err := NewScanner().Scan(context.Background(), dir)
	require.NoError(t, err)
	extra := map[string]string{}
	for _, f := range found {
		rel, relErr := filepath.Rel(dir, f.Path)
		require.NoError(t, relErr)
		extra[rel] = f.Extra
	}
	assert.Equal(t, map[string]string{
		filepath.Join("Show", "Season 1", "Show.S01E01.mkv"): "",
		filepath.Join("Show", "Season 1", "Trailer.mkv"):     "extra",
		"Sample.2019.mkv": "",
	}, extra)
}

func TestPlaceEpisode_ShowFromTheNameElseFromTheFolders(t *testing.T) {
	s := NewScanner()
	named := s.PlaceEpisode("/tv/Any folder/S02/Show the long story S02E08 - 1080P.mkv")
	assert.Equal(t, "Show the long story", named.Show, "a name with a marker states its show, whatever folder holds it")
	assert.Equal(t, "/tv/Any folder", named.ShowFolder, "the folder above the season folder")
	require.NotNil(t, named.Season)
	require.NotNil(t, named.Episode)
	assert.Equal(t, []int{2, 8}, []int{*named.Season, *named.Episode})

	flat := s.PlaceEpisode("/tv/Show/Show S01E02.mkv")
	assert.Equal(t, "/tv/Show", flat.ShowFolder, "no season folder: the file's own folder")

	byFolder := s.PlaceEpisode("/tv/Show (2019)/Season 2/03 - Third.mkv")
	assert.Equal(t, "Show", byFolder.Show)
	assert.Equal(t, "/tv/Show (2019)", byFolder.ShowFolder)
	require.NotNil(t, byFolder.Episode)
	assert.Equal(t, 3, *byFolder.Episode)
}

func TestRetitleEpisode_ReplacesWhatPrecedesTheMarker(t *testing.T) {
	s := NewScanner()
	for _, c := range []struct {
		name, show string
		want       []string
	}{
		{"Show the long story S02E08 - 1080P.mkv", "Show", []string{"Show S02E08 - 1080P.mkv"}},
		{"Show.The.Long.Story.S02E08.1080p.WEB.x264-GRP.mkv", "The Show", []string{"The.Show.S02E08.1080p.WEB.x264-GRP.mkv"}},
		{"Show_long_2x08.mkv", "Show", []string{"Show_2x08.mkv"}},
		{"Show long - S02 E08.mkv", "Show", []string{"Show - S02 E08.mkv"}},
		{"The Twilight Zone (1959) - S01E01.mkv", "Twilight Zone", []string{"Twilight Zone (1959) - S01E01.mkv", "Twilight Zone - S01E01.mkv"}},
		{"Show.Long.-.S01E01.mkv", "Show", []string{"Show.-.S01E01.mkv"}},
		{"Show long (2019)S01E01.mkv", "Show", []string{"Show (2019) S01E01.mkv", "Show S01E01.mkv"}},
		{"Show long S02E08.fr.srt", "Show", []string{"Show S02E08.fr.srt"}},
		{"Show the long story (2019) S01E01.mkv", "Show", []string{"Show (2019) S01E01.mkv", "Show S01E01.mkv"}},
		{"Show.Long.(2019).S01E01.mkv", "Show", []string{"Show.(2019).S01E01.mkv", "Show.S01E01.mkv"}},
		{"Show long 2019 S01E01.mkv", "Show", []string{"Show S01E01.mkv"}},
	} {
		got := s.RetitleEpisode(c.name, c.show)
		assert.Equal(t, c.want, got, c.name)
		was := s.PlaceEpisode("/tv/x/" + c.name)
		for _, name := range got {
			now := s.PlaceEpisode("/tv/x/" + name)
			if was.Season != nil {
				require.NotNil(t, now.Season, name)
				assert.Equal(t, *was.Season, *now.Season, name)
				assert.Equal(t, *was.Episode, *now.Episode, name)
				assert.Equal(t, strings.ToLower(c.show), strings.ToLower(now.Show), name)
			}
		}
	}
	for _, name := range []string{"03 - Third.mkv", "S02E08.mkv", "Pilot.mkv"} {
		assert.Empty(t, s.RetitleEpisode(name, "Show"), "%s states no show before a marker", name)
	}
	assert.Empty(t, s.RetitleEpisode("Show long S02E08.mkv", "  "))
}
