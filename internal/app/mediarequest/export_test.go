package mediarequest

import "time"

// SetMissingLookupBudget shortens the time one preview gives the catalog
// source, and returns the call that puts it back.
func SetMissingLookupBudget(d time.Duration) (restore func()) {
	old := missingLookupBudget
	missingLookupBudget = d
	return func() { missingLookupBudget = old }
}

// SetFulfillerClock sets the fulfiller's clock.
func SetFulfillerClock(f *Fulfiller, now func() time.Time) { f.now = now }
