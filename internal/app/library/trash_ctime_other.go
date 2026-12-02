//go:build !linux

package library

import (
	"io/fs"
	"time"
)

// changeTime falls back on the file's own date where the entry's change
// date is not read.
func changeTime(info fs.FileInfo) time.Time { return info.ModTime() }
