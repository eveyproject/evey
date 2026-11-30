package historyimport

import (
	"context"
	"errors"
	"testing"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The typed history_users is read first; the JSON next to it is ignored.
func TestListSourceUsers_TypedAnswer(t *testing.T) {
	h := newHarness(t)
	h.asker.typed = func(_ context.Context, _, event string, _ map[string]any) (plugin.Answer, error) {
		require.Equal(t, UsersEvent, event)
		return plugin.Answer{
			Handled: true,
			HistoryUsers: &plugin.HistoryUsersAnswer{Users: []plugin.HistoryUser{
				{ID: " a ", Name: "Alice"}, {ID: "a", Name: "dup"}, {ID: "", Name: "nobody"}, {ID: "1", Name: "Owner"},
			}},
			JSON: map[string]any{"error": "ignored"},
		}, nil
	}
	users, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	require.NoError(t, err)
	assert.Equal(t, []SourceUser{{ID: "a", Name: "Alice"}, {ID: "1", Name: "Owner"}}, users)

	h.asker.typed = func(context.Context, string, string, map[string]any) (plugin.Answer, error) {
		return plugin.Answer{Handled: true, HistoryUsers: &plugin.HistoryUsersAnswer{Error: " the source refused the key "}}, nil
	}
	_, err = h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	var pe *PluginError
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, "the source refused the key", pe.Message)
}

// An answer the runner refused (result_json not an object) reaches the admin
// as the plugin's error.
func TestListSourceUsers_RefusedAnswerIsThePluginsError(t *testing.T) {
	h := newHarness(t)
	h.asker.typed = func(context.Context, string, string, map[string]any) (plugin.Answer, error) {
		return plugin.Answer{}, errors.New("plugin p: result_json is not a JSON object")
	}
	_, err := h.svc.ListSourceUsers(context.Background(), testPlugin, testSource)
	var pe *PluginError
	require.ErrorAs(t, err, &pe)
	assert.Contains(t, pe.Message, "result_json is not a JSON object")
}

// The typed history_export error is recorded per user, the JSON one is not
// read when the typed answer is there.
func TestStartPreview_TypedExportAnswer(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	_, err := h.svc.SetMapping(ctx, testPlugin, testSource, []MappingEntry{alice, bob})
	require.NoError(t, err)
	h.asker.users = []plugin.HistoryUser{}
	h.asker.typed = func(_ context.Context, _, event string, payload map[string]any) (plugin.Answer, error) {
		require.Equal(t, ExportEvent, event)
		if payload["source_user_id"] == alice.SourceUserID {
			return plugin.Answer{Handled: true, HistoryExport: &plugin.HistoryExportAnswer{Error: "timeout"}}, nil
		}
		return plugin.Answer{Handled: true, HistoryExport: &plugin.HistoryExportAnswer{Sent: 0}, JSON: map[string]any{"error": "ignored"}}, nil
	}
	_, err = h.svc.StartPreview(ctx, testPlugin, testSource, "admin")
	require.NoError(t, err)
	st := waitPhase(t, h.svc)
	assert.Equal(t, 2, st.UsersDone)
	assert.Equal(t, []string{"Alice: timeout"}, st.Errors)
}
