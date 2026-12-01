package mediarequest

import "time"

// SetMissingLookupBudget shortens the time one preview gives the catalog
// source, and returns the call that puts it back.
func SetMissingLookupBudget(d time.Duration) (restore func()) {
	old := missingLookupBudget
	missingLookupBudget = d
	return func() { missingLookupBudget = old }
}
