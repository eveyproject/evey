//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestSettleSeparatedPlugin_SocketReachableByTheGroup(t *testing.T) {
	t.Setenv("HOME", "/tmp")
	t.Setenv("TMPDIR", "")
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })

	root := t.TempDir()
	dir, err := settleSeparatedPlugin(os.Getuid(), root)
	if err != nil {
		t.Fatal(err)
	}

	// The socket the plugin then creates keeps group write, which connect(2) needs.
	sock := filepath.Join(t.TempDir(), "plugin.sock")
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if err = syscall.Bind(fd, &syscall.SockaddrUnix{Name: sock}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o770 {
		t.Fatalf("socket mode %o, want 770: group read and write, nothing for others", got)
	}

	want := filepath.Join(root, "evey-plugin-"+strconv.Itoa(os.Getuid()))
	if dir != want || os.Getenv("HOME") != want || os.Getenv("TMPDIR") != want {
		t.Fatalf("HOME=%q TMPDIR=%q, want both %q", os.Getenv("HOME"), os.Getenv("TMPDIR"), want)
	}
	if !ownedPrivateDir(want, os.Getuid()) {
		t.Fatalf("%s is not a 0700 directory of the plugin uid", want)
	}
}

func TestPrivateTmp_ReusesItsOwnDirectory(t *testing.T) {
	root := t.TempDir()
	first, err := privateTmp(root, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	again, err := privateTmp(root, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	if first != again {
		t.Fatalf("made %s, then %s: the plugin's own directory is not reused", first, again)
	}
}

func TestPrivateTmp_DoesNotReuseAnOpenOrLinkedName(t *testing.T) {
	uid := os.Getuid()
	name := "evey-plugin-" + strconv.Itoa(uid)
	fresh := func(t *testing.T, root string) {
		t.Helper()
		dir, err := privateTmp(root, uid)
		if err != nil {
			t.Fatal(err)
		}
		if dir == filepath.Join(root, name) || !strings.HasPrefix(filepath.Base(dir), name+"-") {
			t.Fatalf("reused or misnamed %s", dir)
		}
		if !ownedPrivateDir(dir, uid) {
			t.Fatalf("%s is not a 0700 directory of the plugin uid", dir)
		}
	}

	t.Run("left open to the group", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, name), 0o770); err != nil {
			t.Fatal(err)
		}
		fresh(t, root)
	})

	t.Run("a link to elsewhere", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Symlink(t.TempDir(), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		fresh(t, root)
	})

	t.Run("owned by another uid", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
		if ownedPrivateDir(filepath.Join(root, name), uid+1) {
			t.Fatal("a directory of another uid is taken as the plugin's own")
		}
	})
}
