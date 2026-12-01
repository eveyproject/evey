package demo

import "testing"

// The preview of missing-title requests spends the operator's catalog source
// quota on ids the caller chooses, for a creation the demo locks anyway.
func TestPreviewMissingRequests_IsLockedInTheDemo(t *testing.T) {
	const method = "/evey.v1.AdminMediaRequestService/PreviewMissingRequests"
	if reason, ok := OpenAdminRPCs[method]; ok {
		t.Errorf("%s is open in the demo (%q)", method, reason)
	}
	if LockedAdminRPCs[method] == "" {
		t.Errorf("%s is not locked in the demo, with a reason", method)
	}
}

// Merging two entries of a series moves media files and removes an entry for
// every visitor, and its preview lists file paths of the host.
func TestMergeSeries_IsLockedInTheDemo(t *testing.T) {
	for _, method := range []string{
		"/evey.v1.AdminMediaService/PreviewMergeSeries",
		"/evey.v1.AdminMediaService/MergeSeries",
	} {
		if reason, ok := OpenAdminRPCs[method]; ok {
			t.Errorf("%s is open in the demo (%q)", method, reason)
		}
		if LockedAdminRPCs[method] == "" {
			t.Errorf("%s is not locked in the demo, with a reason", method)
		}
	}
}

// The poster of a trashed file goes with the trash list, locked in the demo.
func TestTrashPoster_IsLockedInTheDemo(t *testing.T) {
	if !RouteLocked("GET", "/api/v1/admin/media/trash/poster") {
		t.Error("GET /api/v1/admin/media/trash/poster is not locked in the demo")
	}
}
