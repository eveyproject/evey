package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Only the host-enforced permissions leave through the public list; token
// scopes and backend permissions stay private.
func TestGrantedHostPermissions_OnlyHostOnes(t *testing.T) {
	assert.Equal(t, []string{"media.trash"}, GrantedHostPermissions([]string{"public", "media.files", "media.trash", "network"}))
	assert.Equal(t, []string{"media.request", "media.trash"}, GrantedHostPermissions([]string{"media.request", "prefs", "media.trash"}))
	assert.Equal(t, []string{"media.merge", "media.gaps"}, GrantedHostPermissions([]string{"public", "media.merge", "media.gaps"}))
	assert.Equal(t, []string{"media.gaps"}, GrantedHostPermissions([]string{"media.files", "media.gaps", "prefs"}), "the host answers a call of its own for media.gaps")
	assert.Equal(t, []string{}, GrantedHostPermissions(nil))
}
