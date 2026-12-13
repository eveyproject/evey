package mbid_test

import (
	"testing"

	"github.com/eveyproject/evey/internal/pkg/mbid"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"f5093c06-23e3-404f-aeaa-40f72885ee3a":    "f5093c06-23e3-404f-aeaa-40f72885ee3a",
		" F5093C06-23E3-404F-AEAA-40F72885EE3A\n": "f5093c06-23e3-404f-aeaa-40f72885ee3a",
		"f5093c0623e3404faeaa40f72885ee3a":        "",
		"g5093c06-23e3-404f-aeaa-40f72885ee3a":    "",
		"":                                        "",
	} {
		if got := mbid.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
