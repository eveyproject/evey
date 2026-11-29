package plugin

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/pkg/secretbox"
)

type forgetLog []string

func (f *forgetLog) ForgetSource(pluginID, sourceID string) {
	*f = append(*f, pluginID+"/"+sourceID)
}

// addSource adds a plain HTTP source; plex.lan answers beside media.lan.
func (f *lanFixture) addSource(t *testing.T, label, kind, host, ip string) *plugin.LanDestination {
	t.Helper()
	f.answers[host] = []net.IP{net.ParseIP(ip)}
	res, err := f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", Label: label, ServerKind: kind, URL: "http://" + host + ":8096", ConfirmedIP: ip,
		InjectMode: "header", InjectName: "X-Api-Key", Secret: "key-of-" + host,
	})
	if err != nil {
		t.Fatalf("add %s: %v", label, err)
	}
	if res.Action != LanActionGrant || res.Current == nil {
		t.Fatalf("add %s: %+v", label, res)
	}
	return res.Current
}

func TestLanSources_SeveralSourcesSideBySide(t *testing.T) {
	f := newLanFixture(t)
	a := f.addSource(t, " Living room ", "Jellyfin", "media.lan", "192.168.1.20")
	b := f.addSource(t, "Home", "plex", "plex.lan", "192.168.1.21")
	if !strings.HasPrefix(a.SourceID, plugin.LanSourceIDPrefix) || a.SourceID == b.SourceID {
		t.Fatalf("ids %q %q", a.SourceID, b.SourceID)
	}
	if a.Label != "Living room" || a.ServerKind != "jellyfin" || b.ServerKind != "plex" {
		t.Fatalf("stored %+v / %+v", a, b)
	}
	list, err := f.svc.List(context.Background(), "plg-1")
	if err != nil || !list.PermissionDeclared || len(list.Sources) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	for _, v := range list.Sources {
		if v.Destination.Secret == "" || !v.PermissionDeclared {
			t.Fatalf("view %+v", v)
		}
	}
	v, err := f.svc.Get(context.Background(), "plg-1", b.SourceID)
	if err != nil || v.Destination.Host != "plex.lan" {
		t.Fatalf("get %+v %v", v, err)
	}
	if _, gerr := f.svc.Get(context.Background(), "plg-1", "src-gone"); !errors.Is(gerr, ErrLanSourceNotFound) {
		t.Fatalf("get unknown: %v", gerr)
	}

	// A change keeps the source's label when none is typed, and its own key.
	res, err := f.svc.Set(context.Background(), LanSetInput{
		PluginID: "plg-1", SourceID: a.SourceID, URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20",
		InjectMode: "header", InjectName: "Authorization",
	})
	if err != nil || res.Action != LanActionChange || res.Current.Label != "Living room" || res.Current.SourceID != a.SourceID {
		t.Fatalf("change %+v %v", res, err)
	}
	if got := f.repo.rows["plg-1/"+a.SourceID].Secret; got != "key-of-media.lan" {
		t.Fatalf("key of a = %q", got)
	}
	if res.Current.ServerKind != "" {
		t.Fatalf("server kind not taken from the request: %q", res.Current.ServerKind)
	}
}

func TestLanSources_LabelAndServerKindRules(t *testing.T) {
	f := newLanFixture(t)
	a := f.addSource(t, "Living room", "", "media.lan", "192.168.1.20")
	base := LanSetInput{PluginID: "plg-1", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"}
	cases := []struct {
		name string
		mod  func(in *LanSetInput)
		want error
	}{
		{"no label on create", func(in *LanSetInput) {}, ErrLanInvalidLabel},
		{"blank label", func(in *LanSetInput) { in.Label = "   " }, ErrLanInvalidLabel},
		{"label too long", func(in *LanSetInput) { in.Label = strings.Repeat("a", plugin.MaxLanLabelLen+1) }, ErrLanInvalidLabel},
		{"label with control", func(in *LanSetInput) { in.Label = "a\nb" }, ErrLanInvalidLabel},
		{"label taken whatever the case", func(in *LanSetInput) { in.Label = " LIVING ROOM " }, ErrLanLabelTaken},
		{"bad server kind", func(in *LanSetInput) { in.Label = "Other"; in.ServerKind = "jelly fin" }, ErrLanInvalidServerKind},
		{"server kind too long", func(in *LanSetInput) { in.Label = "Other"; in.ServerKind = strings.Repeat("k", 33) }, ErrLanInvalidServerKind},
		{"unknown source", func(in *LanSetInput) { in.SourceID = "src-gone"; in.Label = "Other" }, ErrLanSourceNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.mod(&in)
			if _, err := f.svc.Set(context.Background(), in); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if n := len(f.repo.rows); n != 1 {
		t.Fatalf("a refused Set wrote a row: %d rows", n)
	}
	// 80 characters exactly is fine; renaming a source to its own label
	// (another case) is fine too.
	if _, err := f.svc.Set(context.Background(), LanSetInput{PluginID: "plg-1", Label: strings.Repeat("é", plugin.MaxLanLabelLen),
		URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"}); err != nil {
		t.Fatalf("80 characters: %v", err)
	}
	if _, err := f.svc.Set(context.Background(), LanSetInput{PluginID: "plg-1", SourceID: a.SourceID, Label: "LIVING ROOM",
		URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"}); err != nil {
		t.Fatalf("own label: %v", err)
	}
	// Another source cannot take a's label.
	b := f.addSource(t, "Home", "", "plex.lan", "192.168.1.21")
	if _, err := f.svc.Set(context.Background(), LanSetInput{PluginID: "plg-1", SourceID: b.SourceID, Label: "living room",
		URL: "http://plex.lan:8096", ConfirmedIP: "192.168.1.21"}); !errors.Is(err, ErrLanLabelTaken) {
		t.Fatalf("rename onto a: %v", err)
	}
}

func TestLanSources_TooManySources(t *testing.T) {
	f := newLanFixture(t)
	for i := range MaxLanSources {
		f.addSource(t, "Server "+string(rune('A'+i)), "", "media.lan", "192.168.1.20")
	}
	_, err := f.svc.Set(context.Background(), LanSetInput{PluginID: "plg-1", Label: "One more", URL: "http://media.lan:8096", ConfirmedIP: "192.168.1.20"})
	if !errors.Is(err, ErrLanTooManySources) {
		t.Fatalf("want ErrLanTooManySources, got %v", err)
	}
}

func TestLanSources_FetchSourceSelection(t *testing.T) {
	f := newLanFixture(t)
	ctx := context.Background()
	if _, err := f.svc.ResolveForFetch(ctx, "plg-1", ""); !errors.Is(err, ErrLanNotGranted) {
		t.Fatalf("no source: %v", err)
	}
	a := f.addSource(t, "Living room", "jellyfin", "media.lan", "192.168.1.20")
	d, err := f.svc.ResolveForFetch(ctx, "plg-1", "")
	if err != nil || d.SourceID != a.SourceID {
		t.Fatalf("only source by default: %+v %v", d, err)
	}
	b := f.addSource(t, "Home", "plex", "plex.lan", "192.168.1.21")
	if _, err := f.svc.ResolveForFetch(ctx, "plg-1", ""); !errors.Is(err, ErrLanSourceAmbiguous) {
		t.Fatalf("several sources, none named: %v", err)
	}
	for _, want := range []*plugin.LanDestination{a, b} {
		d, err := f.svc.ResolveForFetch(ctx, "plg-1", want.SourceID)
		if err != nil || d.Host != want.Host || d.Secret != "key-of-"+want.Host {
			t.Fatalf("named %s: %+v %v", want.SourceID, d, err)
		}
	}
	if _, err := f.svc.ResolveForFetch(ctx, "plg-1", "src-gone"); !errors.Is(err, ErrLanNotGranted) {
		t.Fatalf("unknown source: %v", err)
	}
	if _, err := f.svc.ResolveForFetch(ctx, "plg-other", a.SourceID); !errors.Is(err, ErrLanNotGranted) {
		t.Fatalf("another plugin's source: %v", err)
	}
}

// The key is bound to its source: a sealed key copied onto another source
// of the same plugin does not open there.
func TestLanSources_KeyBoundToItsSource(t *testing.T) {
	f := newLanFixture(t)
	f.svc.box = lanTestBox(t)
	a := f.addSource(t, "Living room", "", "media.lan", "192.168.1.20")
	b := f.addSource(t, "Home", "", "plex.lan", "192.168.1.21")
	ka := f.repo.rows["plg-1/"+a.SourceID].Secret
	if !secretbox.IsSealed(ka) {
		t.Fatalf("not sealed: %q", ka)
	}
	if plain, ok := f.svc.box.Open(secretbox.PluginLanAAD("plg-1", b.SourceID), ka); ok || plain != "" {
		t.Fatal("a's key opens under b's context")
	}
	rowB := f.repo.rows["plg-1/"+b.SourceID]
	rowB.Secret = ka
	f.repo.rows["plg-1/"+b.SourceID] = rowB
	d, err := f.svc.ResolveForFetch(context.Background(), "plg-1", b.SourceID)
	if err != nil || d.Secret != "" {
		t.Fatalf("copied key reached the broker: %q %v", d.Secret, err)
	}
	v, err := f.svc.Get(context.Background(), "plg-1", b.SourceID)
	if err != nil || !v.SecretNeedsReentry {
		t.Fatalf("view %+v %v", v, err)
	}
	d, err = f.svc.ResolveForFetch(context.Background(), "plg-1", a.SourceID)
	if err != nil || d.Secret != "key-of-media.lan" {
		t.Fatalf("a's own key: %q %v", d.Secret, err)
	}
}

func TestLanSources_RevokeOneSourceForgetsOnlyIt(t *testing.T) {
	f := newLanFixture(t)
	var forgot forgetLog
	f.svc.SetSourceForgetter(&forgot)
	a := f.addSource(t, "Living room", "", "media.lan", "192.168.1.20")
	b := f.addSource(t, "Home", "", "plex.lan", "192.168.1.21")
	ctx := context.Background()
	if _, err := f.svc.Set(ctx, LanSetInput{PluginID: "plg-1", Revoke: true}); !errors.Is(err, ErrLanSourceRequired) {
		t.Fatalf("revoke without a source: %v", err)
	}
	res, err := f.svc.Set(ctx, LanSetInput{PluginID: "plg-1", SourceID: a.SourceID, Revoke: true})
	if err != nil || res.Action != LanActionRevoke || res.Previous == nil || res.Previous.SourceID != a.SourceID {
		t.Fatalf("revoke a: %+v %v", res, err)
	}
	if len(forgot) != 1 || forgot[0] != "plg-1/"+a.SourceID {
		t.Fatalf("forgotten %v", forgot)
	}
	list, _ := f.svc.List(ctx, "plg-1")
	if len(list.Sources) != 1 || list.Sources[0].Destination.SourceID != b.SourceID {
		t.Fatalf("left %+v", list.Sources)
	}
	// Revoking it again does nothing and forgets nothing more.
	res, err = f.svc.Set(ctx, LanSetInput{PluginID: "plg-1", SourceID: a.SourceID, Revoke: true})
	if err != nil || res.Action != "" || len(forgot) != 1 {
		t.Fatalf("second revoke: %+v %v %v", res, err, forgot)
	}
	// Now the only source, b is the default of FetchLan again.
	if d, err := f.svc.ResolveForFetch(ctx, "plg-1", ""); err != nil || d.SourceID != b.SourceID {
		t.Fatalf("default after revoke: %+v %v", d, err)
	}
}

func TestLanSources_PermissionChangeRevokesEverySource(t *testing.T) {
	f := newLanFixture(t)
	var forgot forgetLog
	f.svc.SetSourceForgetter(&forgot)
	f.addSource(t, "Living room", "", "media.lan", "192.168.1.20")
	f.addSource(t, "Home", "", "plex.lan", "192.168.1.21")
	removed, err := f.svc.RevokeOnPermissionChange(context.Background(), "plg-1",
		[]string{plugin.PermissionNetworkLAN}, []string{plugin.PermissionNetworkLAN, "media.files"}, "update to 2.0.0")
	if err != nil || !removed {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
	if len(f.repo.rows) != 0 || len(forgot) != 2 || len(f.revoked) != 2 {
		t.Fatalf("rows %d forgotten %v audited %v", len(f.repo.rows), forgot, f.revoked)
	}
}
