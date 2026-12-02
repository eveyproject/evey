package historyimport

// resolve.go - the conflict rules between an Evey watch state and the
// imported one. One pure function: the preview shows what it computes and the
// apply writes exactly that.

// Resolve is the state an import leaves, given the Evey state (Exists false:
// no row) and the import's merged decision for the same profile and item.
// write is false when the result is the Evey state as it stands.
//
//   - completed: Evey's OR the import's, an import never unmarks;
//   - position: the most recent wins, the import's only when strictly newer;
//   - play count: on the false to true completion, max(Evey + 1, import),
//     else max(Evey, import);
//   - last played: the latest.
func Resolve(evey, imp WatchState) (final WatchState, write bool) {
	final = WatchState{
		Exists:       true,
		Completed:    evey.Completed || imp.Completed,
		PositionMs:   evey.PositionMs,
		LastPlayedAt: evey.LastPlayedAt,
	}
	if !evey.Exists || imp.LastPlayedAt.After(evey.LastPlayedAt) {
		final.PositionMs = imp.PositionMs
		final.LastPlayedAt = imp.LastPlayedAt
	}
	if final.Completed && !evey.Completed {
		final.PlayCount = max(evey.PlayCount+1, imp.PlayCount)
	} else {
		final.PlayCount = max(evey.PlayCount, imp.PlayCount)
	}
	return final, !evey.Exists || !sameState(evey, final)
}

// sameState compares the stored values of two states.
func sameState(a, b WatchState) bool {
	return a.Exists == b.Exists && a.Completed == b.Completed && a.PositionMs == b.PositionMs &&
		a.PlayCount == b.PlayCount && a.LastPlayedAt.Equal(b.LastPlayedAt)
}

// tally classifies one row of a preview; change is "" for a row not written.
func tally(evey, imp, final WatchState, write bool) (t Tally, change string) {
	if evey.Completed && imp.Completed {
		t.AlreadyWatched = 1
	}
	if evey.PositionMs > 0 && imp.PositionMs != evey.PositionMs && final.PositionMs == evey.PositionMs {
		t.PositionsKept = 1
	}
	if !write {
		return t, ""
	}
	t.Changes = 1
	newly := final.Completed && !evey.Completed
	// A raised count is news only on a title Evey already had as watched: a
	// newly watched one is counted as that alone.
	raised := final.PlayCount > evey.PlayCount && !newly && (evey.Completed || evey.PlayCount > 0)
	if raised {
		t.PlayCountsRaised = 1
	}
	if evey.PositionMs == 0 && final.PositionMs > 0 {
		t.PositionsNew = 1
	}
	if evey.PositionMs > 0 && final.PositionMs != evey.PositionMs {
		t.PositionsReplaced = 1
	}
	switch {
	case newly:
		t.NewlyWatched = 1
		change = ChangeWatched
	case t.PositionsReplaced == 1:
		change = ChangePositionReplaced
	case t.PositionsNew == 1:
		change = ChangePositionNew
	case final.PlayCount > evey.PlayCount:
		change = ChangePlayCount
	default:
		// Same completion, position and count: only the date moved.
		t.LastPlayedUpdated = 1
		change = ChangeLastPlayed
	}
	return t, change
}

// mergeState folds two import decisions on the same profile and item: the
// newest date and its position, completed if either is, the higher count.
func mergeState(a, b WatchState) WatchState {
	newest, other := a, b
	if b.LastPlayedAt.After(a.LastPlayedAt) {
		newest, other = b, a
	}
	out := newest
	out.Completed = a.Completed || b.Completed
	out.PlayCount = max(newest.PlayCount, other.PlayCount)
	return out
}
