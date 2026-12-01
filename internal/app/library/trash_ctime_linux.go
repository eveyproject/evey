//go:build linux

package library

import (
	"io/fs"
	"syscall"
	"time"
)

// changeTime is when the file's entry last changed: a move into the trash
// keeps the file's own date and changes this one.
func changeTime(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	}
	return info.ModTime()
}
