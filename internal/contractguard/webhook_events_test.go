package contractguard

import (
	appautomation "github.com/eveyproject/evey/internal/app/automation"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The webhook forms (web and phone) offer the events of one shared list,
// frontend/packages/client/src/lib/webhookEvents.ts. It must name exactly the
// events the server publishes: the webhook service subscribes to "*" and
// delivers every published event (ADR-0010, 2026-09-23 amendment), so a
// missing name is an event nobody can subscribe to by name, and an extra one
// is a checkbox that never fires - the form offered three of those until
// 2026-09-26.
var (
	eventNameDeclRe = regexp.MustCompile(`EventName\(\) string \{ return "([a-z._]+)" \}`)
	webhookListRe   = regexp.MustCompile(`"([a-z][a-z._]+)",`)
)

func TestWebhookFormListsExactlyThePublishedEvents(t *testing.T) {
	server := map[string]bool{}
	root := filepath.Join(repoRoot, "internal", "domain")
	walkErr := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, m := range eventNameDeclRe.FindAllStringSubmatch(string(b), -1) {
			server[m[1]] = true
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk internal/domain: %v", walkErr)
	}
	if len(server) < 40 {
		t.Fatalf("found only %d event declarations: the scan is broken, not the list", len(server))
	}

	b, err := os.ReadFile(filepath.Join(repoRoot, "frontend", "packages", "client", "src", "lib", "webhookEvents.ts"))
	if err != nil {
		t.Fatalf("read the webhook event list: %v", err)
	}
	listed := map[string]bool{}
	for _, m := range webhookListRe.FindAllStringSubmatch(string(b), -1) {
		listed[m[1]] = true
	}

	var missing, extra []string
	for name := range server {
		if !listed[name] {
			missing = append(missing, name)
		}
	}
	for name := range listed {
		if !server[name] {
			extra = append(extra, name)
		}
	}
	slices.Sort(missing)
	slices.Sort(extra)
	if len(missing) > 0 {
		t.Errorf("published but not offered in the webhook form: %v", missing)
	}
	if len(extra) > 0 {
		t.Errorf("offered in the webhook form but never published: %v", extra)
	}
}

// An automation starts on any event a webhook can subscribe to, plus "a
// media request was approved": the two lists must not drift.
func TestAutomationTriggersAreTheWebhookEvents(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot, "frontend", "packages", "client", "src", "lib", "webhookEvents.ts"))
	if err != nil {
		t.Fatalf("read the webhook event list: %v", err)
	}
	want := []string{"media.request.approved"}
	for _, m := range webhookListRe.FindAllStringSubmatch(string(b), -1) {
		want = append(want, m[1])
	}
	got := slices.Clone(appautomation.Triggers)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("automation triggers %v, want the webhook events plus media.request.approved %v", got, want)
	}
}

// The automation form names each trigger in the administrator's language and
// falls back to the raw event name: a trigger without a label in a locale
// shows up as "library.scan.completed" in the middle of translated ones.
func TestEveryAutomationTriggerHasALabelInEveryLocale(t *testing.T) {
	locales, err := filepath.Glob(filepath.Join(repoRoot, "i18n", "*", "admin.yaml"))
	if err != nil || len(locales) == 0 {
		t.Fatalf("find the admin locales: %v", err)
	}
	for _, path := range locales {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		_, block, found := strings.Cut(string(b), "\n  triggerLabel:\n")
		if !found {
			t.Errorf("%s has no automations.triggerLabel block", path)
			continue
		}
		for _, tr := range appautomation.Triggers {
			if !strings.Contains(block, "\n    "+strings.ReplaceAll(tr, ".", "_")+": \"") && !strings.HasPrefix(block, "    "+strings.ReplaceAll(tr, ".", "_")+": \"") {
				t.Errorf("%s: no label for the trigger %s", path, tr)
			}
		}
	}
}
