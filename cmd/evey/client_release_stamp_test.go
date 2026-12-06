package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The server advertises the build a store serves, not the one a commit
// builds, for as long as the store has not published it: a viewer sent to a
// store page that does not offer the build yet has nothing to install.
func TestClientReleaseStamp_AdvertisesTheBuildTheStoreServes(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	stamp := func(t *testing.T, tvStore, mobileStore string) string {
		t.Helper()
		dir := t.TempDir()
		write := func(app, name, body string) {
			require.NoError(t, os.MkdirAll(filepath.Join(dir, app), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, app, name), []byte(body), 0o644))
		}
		write("tv", "app.json", "{\n  \"expo\": {\n    \"version\": \"2.0.0\",\n    \"android\": {\n      \"versionCode\": 20\n    }\n  }\n}\n")
		write("mobile", "app.json", "{\n  \"expo\": {\n    \"version\": \"1.0.0\",\n    \"android\": {\n      \"versionCode\": 21\n    }\n  }\n}\n")
		if tvStore != "" {
			write("tv", "store-release.json", tvStore)
		}
		if mobileStore != "" {
			write("mobile", "store-release.json", mobileStore)
		}
		out, err := exec.Command("sh", "../../scripts/client-release-ldflags.sh",
			filepath.Join(dir, "tv", "app.json"), filepath.Join(dir, "mobile", "app.json"), filepath.Join(dir, "none")).Output()
		require.NoError(t, err)
		return string(out)
	}

	t.Run("no store file: the build of the commit", func(t *testing.T) {
		assert.Equal(t, "-X main.tvVersion=2.0.0 -X main.tvVersionCode=20 -X main.mobileVersion=1.0.0 -X main.mobileVersionCode=21\n", stamp(t, "", ""))
	})
	t.Run("a store file names the build still served", func(t *testing.T) {
		got := stamp(t, "{\n  \"version\": \"1.9.0\",\n  \"versionCode\": 18\n}\n", "")
		assert.Equal(t, "-X main.tvVersion=1.9.0 -X main.tvVersionCode=18 -X main.mobileVersion=1.0.0 -X main.mobileVersionCode=21\n", got)
	})
	t.Run("each app has its own", func(t *testing.T) {
		got := stamp(t, "", "{\n  \"version\": \"0.9.0\",\n  \"versionCode\": 19\n}\n")
		assert.Equal(t, "-X main.tvVersion=2.0.0 -X main.tvVersionCode=20 -X main.mobileVersion=0.9.0 -X main.mobileVersionCode=19\n", got)
	})
	t.Run("a store build newer than the commit's is no stamp at all", func(t *testing.T) {
		assert.Empty(t, stamp(t, "{\n  \"version\": \"3.0.0\",\n  \"versionCode\": 30\n}\n", ""))
	})
	t.Run("an incomplete store file is no stamp at all", func(t *testing.T) {
		assert.Empty(t, stamp(t, "{\n  \"version\": \"1.9.0\"\n}\n", ""))
	})
}
