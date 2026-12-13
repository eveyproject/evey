package mediarequest_test

import (
	"errors"
	"testing"

	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/shared"
)

func TestNewRequest(t *testing.T) {
	t.Run("valid movie request stamps defaults", func(t *testing.T) {
		r, err := mediarequest.NewRequest("req-1", "prf-1", "usr-1", mediarequest.MediaTypeMovie, "Some Movie",
			mediarequest.WithYear(2021), mediarequest.WithProvider("tmdb", "438631"))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if r.Status != mediarequest.StatusPending {
			t.Errorf("status = %q, want pending", r.Status)
		}
		if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() {
			t.Error("timestamps not stamped")
		}
		if r.Year == nil || *r.Year != 2021 {
			t.Error("year option not applied")
		}
		if r.Provider != "tmdb" || r.ProviderID != "438631" {
			t.Error("provider option not applied")
		}
	})

	t.Run("missing required fields fail", func(t *testing.T) {
		cases := map[string]struct {
			id, profile, user, title string
			mt                       mediarequest.MediaType
		}{
			"no id":      {"", "prf-1", "usr-1", "T", mediarequest.MediaTypeMovie},
			"no profile": {"req-1", "", "usr-1", "T", mediarequest.MediaTypeMovie},
			"no user":    {"req-1", "prf-1", "", "T", mediarequest.MediaTypeMovie},
			"no title":   {"req-1", "prf-1", "usr-1", "", mediarequest.MediaTypeMovie},
			"bad type":   {"req-1", "prf-1", "usr-1", "T", mediarequest.MediaType("book")},
		}
		for name, c := range cases {
			if _, err := mediarequest.NewRequest(c.id, shared.ProfileID(c.profile), c.user, c.mt, c.title); err == nil {
				t.Errorf("%s: expected error, got nil", name)
			}
		}
	})
}

func TestAnswer(t *testing.T) {
	t.Run("valid decision transitions and stamps", func(t *testing.T) {
		r, _ := mediarequest.NewRequest("req-1", "prf-1", "usr-1", mediarequest.MediaTypeMovie, "Some Movie")
		if err := r.Answer(mediarequest.StatusApproved, "on it", "prf-admin"); err != nil {
			t.Fatalf("Answer: %v", err)
		}
		if r.Status != mediarequest.StatusApproved || r.AdminNote != "on it" {
			t.Error("status/note not set")
		}
		if r.AnsweredBy != "prf-admin" || r.AnsweredAt == nil {
			t.Error("answeredBy/answeredAt not set")
		}
	})

	t.Run("pending is not a valid answer state", func(t *testing.T) {
		r, _ := mediarequest.NewRequest("req-1", "prf-1", "usr-1", mediarequest.MediaTypeMovie, "Some Movie")
		if err := r.Answer(mediarequest.StatusPending, "", "prf-admin"); err == nil {
			t.Error("expected error answering with pending")
		}
	})
}

func TestStatusAndMediaTypeValidity(t *testing.T) {
	for _, s := range []mediarequest.Status{mediarequest.StatusPending, mediarequest.StatusApproved, mediarequest.StatusRejected, mediarequest.StatusLater} {
		if !s.IsValid() {
			t.Errorf("status %q should be valid", s)
		}
	}
	if mediarequest.Status("nope").IsValid() {
		t.Error("unknown status should be invalid")
	}
	if mediarequest.StatusPending.IsAnswer() {
		t.Error("pending is not an answer")
	}
	for _, m := range []mediarequest.MediaType{mediarequest.MediaTypeMovie, mediarequest.MediaTypeTV, mediarequest.MediaTypeMusic} {
		if !m.IsValid() {
			t.Errorf("media type %q should be valid", m)
		}
	}
	if mediarequest.MediaType("book").IsValid() {
		t.Error("unknown media type should be invalid")
	}
}

// Only a request whose title arrived can be asked again, and reopening it is
// a new approval: the arrival and the earlier note are gone.
func TestRequest_Reopen(t *testing.T) {
	arrived := func(status mediarequest.Status) *mediarequest.Request {
		r, err := mediarequest.NewRequest("req-1", "prf-1", "usr-1", mediarequest.MediaTypeMovie, "Some Movie", mediarequest.WithProvider("tmdb", "1"))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		at := r.CreatedAt
		r.Status, r.AdminNote, r.AnsweredBy, r.AvailableAt, r.MediaItemID = status, "soon", "prf-old", &at, "mi-1"
		return r
	}

	r := arrived(mediarequest.StatusAvailable)
	if err := r.Reopen("prf-admin"); err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if r.Status != mediarequest.StatusApproved || r.AnsweredBy != shared.ProfileID("prf-admin") || r.AnsweredAt == nil ||
		r.AvailableAt != nil || r.MediaItemID != "" || r.AdminNote != "" || !r.UpdatedAt.Equal(*r.AnsweredAt) {
		t.Errorf("reopened = %+v", r)
	}

	for _, st := range []mediarequest.Status{mediarequest.StatusPending, mediarequest.StatusApproved, mediarequest.StatusLater, mediarequest.StatusRejected} {
		r := arrived(st)
		if err := r.Reopen("prf-admin"); !errors.Is(err, mediarequest.ErrNotReopenable) {
			t.Errorf("Reopen from %s: err = %v, want ErrNotReopenable", st, err)
		}
		if r.Status != st || r.AnsweredBy != "prf-old" || r.AvailableAt == nil {
			t.Errorf("a refused Reopen from %s changed the request: %+v", st, r)
		}
	}
}

func TestIsMusicBrainzID(t *testing.T) {
	for id, want := range map[string]bool{
		"f5093c06-23e3-404f-aeaa-40f72885ee3a":  true,
		"F5093C06-23E3-404F-AEAA-40F72885EE3A":  false,
		"f5093c0623e3404faeaa40f72885ee3a":      false,
		"f5093c06-23e3-404f-aeaa-40f72885ee3":   false,
		"f5093c06-23e3-404f-aeaa-40f72885ee3a0": false,
		"g5093c06-23e3-404f-aeaa-40f72885ee3a":  false,
		`f5093c06-23e3-404f-aeaa-40f72885ee"a`:  false,
		"":                                      false,
	} {
		if got := mediarequest.IsMusicBrainzID(id); got != want {
			t.Errorf("IsMusicBrainzID(%q) = %v", id, got)
		}
	}
}
