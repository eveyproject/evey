//go:build linux

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// separatedUmask keeps group write on what the plugin creates. A plugin moved
// to its own uid still listens on plugin.sock for the server, which reaches it
// through the shared group, and connect(2) on a Unix socket needs write on the
// socket file: under the usual umask 022 the socket is created 0755 and the
// server is refused (EACCES), so no plugin answers.
const separatedUmask = 0o007

// settleSeparatedPlugin finishes the uid separation of a plugin, once the
// launcher runs under the plugin's own uid. It sets the umask above, then moves
// HOME and TMPDIR to a directory only that uid can open. The runner points them
// at the plugin's own directory, which belongs to the server and which this uid
// cannot write; and every plugin shares the server's group, so files written in
// a shared temporary directory under that umask would be open to the others.
//
// It returns that directory, for the launcher to add to the Landlock paths
// the plugin may write. The umask is set even when the directory cannot be
// made, so the plugin stays reachable; the error is for the launcher to report.
func settleSeparatedPlugin(uid int, tmpRoot string) (string, error) {
	syscall.Umask(separatedUmask)
	dir, err := privateTmp(tmpRoot, uid)
	if err != nil {
		return "", fmt.Errorf("private temporary directory: %w", err)
	}
	if err := os.Setenv("HOME", dir); err != nil {
		return "", err
	}
	if err := os.Setenv("TMPDIR", dir); err != nil {
		return "", err
	}
	return dir, nil
}

// privateTmp returns evey-plugin-<uid> under root, made 0700 for the calling
// uid, or reused when it already is one. Plugin uids are predictable, so
// another plugin may have made that name first, or made it a link: the
// directory is then not reused, and a fresh one with a random suffix is made.
func privateTmp(root string, uid int) (string, error) {
	dir := filepath.Join(root, fmt.Sprintf("evey-plugin-%d", uid))
	err := os.Mkdir(dir, 0o700)
	if err == nil {
		return dir, nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	if ownedPrivateDir(dir, uid) {
		return dir, nil
	}
	return os.MkdirTemp(root, fmt.Sprintf("evey-plugin-%d-", uid))
}

// ownedPrivateDir reports whether dir is a real directory (not a link) owned by
// uid and closed to group and others.
func ownedPrivateDir(dir string, uid int) bool {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid && fi.Mode().Perm()&0o077 == 0
}
