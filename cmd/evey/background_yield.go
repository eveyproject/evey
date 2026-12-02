package main

// playbackCounts is the serving side's two counts: ffmpeg sessions alone, and
// every media being read (ffmpeg, mkvgo, direct play).
type playbackCounts interface {
	ActiveSessionCount() int
	ActivePlaybackCount() int
}

// diskPressure reports whether a disk is saturated right now.
type diskPressure interface {
	Saturated() bool
}

// backgroundYield is the "someone is watching" signal background analysis
// yields on, reduced to the cases where it actually competes with a viewer:
//
//   - an ffmpeg session is encoding: background decodes take the CPU it needs,
//     so the work yields as before;
//   - a viewer reads without encoding (direct play, mkvgo copy): that costs
//     disk reads only, so the work yields only while a disk is saturated.
//
// Yielding to every viewer whatever the load kept the background work off for
// as long as anyone watched, on disks a few percent busy, and parked a whole
// series as having no intro when one stuck viewer held it off for a night.
type backgroundYield struct {
	counts playbackCounts
	disk   diskPressure
}

// ActivePlaybackCount is the count background workers read, under the name they
// already call: the live count when they must yield, 0 when they need not.
func (b backgroundYield) ActivePlaybackCount() int {
	if b.counts.ActiveSessionCount() > 0 {
		return b.counts.ActivePlaybackCount()
	}
	if n := b.counts.ActivePlaybackCount(); n > 0 && b.disk.Saturated() {
		return n
	}
	return 0
}
