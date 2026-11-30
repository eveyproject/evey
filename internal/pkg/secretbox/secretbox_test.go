package secretbox

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mustRing(t *testing.T, keys ...Key) *Keyring {
	t.Helper()
	r, err := NewKeyring(keys)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mustKey(t *testing.T) Key {
	t.Helper()
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSealOpenRoundTrip(t *testing.T) {
	r := mustRing(t, mustKey(t))
	for _, plain := range []string{"", "tmdb-token", "with spaces and ünïcode", strings.Repeat("x", 5000)} {
		sealed, err := r.Seal("server_config:api.tmdb_key", plain)
		if err != nil {
			t.Fatal(err)
		}
		if !IsSealed(sealed) || !strings.HasPrefix(sealed, Prefix+r.CurrentKID()+":") {
			t.Fatalf("bad format %q", sealed)
		}
		if plain != "" && strings.Contains(sealed, plain) {
			t.Fatal("plaintext visible in the sealed value")
		}
		got, err := r.Open("server_config:api.tmdb_key", sealed)
		if err != nil || got != plain {
			t.Fatalf("open = %q, %v", got, err)
		}
	}
}

func TestSealIsRandomized(t *testing.T) {
	r := mustRing(t, mustKey(t))
	a, _ := r.Seal("x", "same")
	b, _ := r.Seal("x", "same")
	if a == b {
		t.Fatal("two seals of the same value are identical: nonce reused")
	}
}

func TestOpenWrongAADFails(t *testing.T) {
	r := mustRing(t, mustKey(t))
	sealed, _ := r.Seal(PluginConfigAAD("a", "token"), "s3cret")
	for _, aad := range []string{PluginConfigAAD("b", "token"), PluginConfigAAD("a", "other"), PluginLanAAD("a", "src-1"), ""} {
		if _, err := r.Open(aad, sealed); !errors.Is(err, ErrOpen) {
			t.Fatalf("aad %q: err = %v, want ErrOpen", aad, err)
		}
	}
}

func TestOpenWrongKeyFails(t *testing.T) {
	k1 := mustKey(t)
	sealed, _ := mustRing(t, k1).Seal("x", "s3cret")

	// Same id, other bytes: a replaced key file.
	k2 := mustKey(t)
	k2.ID = k1.ID
	if _, err := mustRing(t, k2).Open("x", sealed); !errors.Is(err, ErrOpen) {
		t.Fatalf("err = %v, want ErrOpen", err)
	}
	// Other id: a lost key file replaced by a new one.
	if _, err := mustRing(t, mustKey(t)).Open("x", sealed); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestOpenDamagedOrUnsealed(t *testing.T) {
	r := mustRing(t, mustKey(t))
	sealed, _ := r.Seal("x", "s3cret")
	for _, v := range []string{"plain", Prefix, Prefix + r.CurrentKID() + ":", Prefix + r.CurrentKID() + ":!!!", sealed[:len(sealed)-3]} {
		if _, err := r.Open("x", v); err == nil {
			t.Fatalf("%q opened", v)
		}
	}
	var nilRing *Keyring
	if _, err := nilRing.Seal("x", "y"); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
}

func TestRotationOldKeyStillOpens(t *testing.T) {
	old := mustKey(t)
	sealed, _ := mustRing(t, old).Seal("x", "s3cret")
	cur := mustKey(t)
	rotated := mustRing(t, cur, old)
	got, err := rotated.Open("x", sealed)
	if err != nil || got != "s3cret" {
		t.Fatalf("open with old key = %q, %v", got, err)
	}
	resealed, _ := rotated.Seal("x", got)
	if kid, _ := KeyID(resealed); kid != cur.ID {
		t.Fatalf("resealed with %s, want current %s", kid, cur.ID)
	}
}

func TestKeyFileRoundTrip(t *testing.T) {
	keys := []Key{mustKey(t), mustKey(t)}
	got, err := ParseKeyFile(FormatKeyFile(keys))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != keys[0].ID || got[1].ID != keys[1].ID {
		t.Fatalf("parsed %+v", got)
	}
}

func TestParseKeyFileMalformed(t *testing.T) {
	for _, data := range []string{"", "# only a comment\n", "nokid\n", "abcd:not base64!\n", "abcd:AAAA\n", "ZZZZ:" + strings.Repeat("A", 44) + "\n"} {
		if _, err := ParseKeyFile([]byte(data)); !errors.Is(err, ErrMalformedKeyFile) {
			t.Fatalf("%q: err = %v", data, err)
		}
	}
}

func TestLoadOrCreateAbsentCreates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys", "secrets.key")
	res := LoadOrCreate(path)
	if res.Err != nil || !res.Created || res.Keyring == nil {
		t.Fatalf("res = %+v", res)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	di, _ := os.Stat(filepath.Dir(path))
	if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
		t.Fatalf("modes file %v dir %v", fi.Mode().Perm(), di.Mode().Perm())
	}
	again := LoadOrCreate(path)
	if again.Err != nil || again.Created || again.Keyring.CurrentKID() != res.Keyring.CurrentKID() {
		t.Fatalf("second load %+v", again)
	}
}

func TestLoadOrCreateMalformedNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.key")
	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := LoadOrCreate(path)
	if res.Err == nil || res.Keyring != nil || res.Created {
		t.Fatalf("res = %+v", res)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "garbage" {
		t.Fatal("malformed key file was overwritten")
	}
}

func TestLoadOrCreateUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file")
	}
	path := filepath.Join(t.TempDir(), "secrets.key")
	k := mustKey(t)
	if err := os.WriteFile(path, FormatKeyFile([]Key{k}), 0o000); err != nil {
		t.Fatal(err)
	}
	res := LoadOrCreate(path)
	if res.Err == nil || res.Keyring != nil {
		t.Fatalf("res = %+v", res)
	}
	_ = os.Chmod(path, 0o600)
	data, _ := os.ReadFile(path)
	if keys, err := ParseKeyFile(data); err != nil || keys[0].ID != k.ID {
		t.Fatal("unreadable key file was overwritten")
	}
}
