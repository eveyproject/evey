package langcode

import (
	"os"
	"regexp"
	"testing"
)

func TestNormalize_ALeadingSeparatorIsNoRegion(t *testing.T) {
	if got := Normalize("-fr"); got != "-fr" {
		t.Fatalf("Normalize(-fr) = %q, want it unchanged", got)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		// already ISO 639-1 -> pass through
		"fr": "fr", "en": "en", "tr": "tr", "nl": "nl",
		// 639-2/B bibliographic whose 2-letter form is NOT a prefix (the bug class)
		"tur": "tr", "dut": "nl", "gre": "el", "per": "fa", "rum": "ro",
		"cze": "cs", "may": "ms", "slo": "sk", "ice": "is", "wel": "cy",
		"ger": "de", "fre": "fr",
		// 639-2/T terminological variants
		"deu": "de", "fra": "fr", "nld": "nl", "ces": "cs", "ell": "el",
		"fas": "fa", "ron": "ro", "msa": "ms",
		// straightforward 639-2 -> 639-1
		"eng": "en", "spa": "es", "jpn": "ja", "rus": "ru", "swe": "sv",
		"dan": "da", "fin": "fi", "ukr": "uk", "vie": "vi", "tha": "th",
		"ind": "id", "hun": "hu", "hrv": "hr", "ara": "ar", "heb": "he",
		// Chinese macrolanguage tags + legacy
		"chi": "zh", "zho": "zh", "cmn": "zh", "yue": "zh",
		// English names
		"french": "fr", "german": "de", "turkish": "tr", "dutch": "nl",
		// BCP-47 region/script subtags dropped to the primary language
		"fr-fr": "fr", "en-en": "en", "pt-br": "pt", "en-US": "en",
		"cmn-hans": "zh", "zh-hant": "zh", "es-419": "es",
		// case / whitespace insensitivity
		"FRE": "fr", " Eng ": "en", "TUR": "tr",
		// unknown exotic codes pass through unchanged
		"tlh": "tlh", "xx": "xx", "": "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// The server picks the default audio track and the players pick theirs: a tag
// the two tables fold differently is a film that starts in the wrong language.
func TestNormalize_SameFoldingAsThePlayers(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/packages/api/src/langCodes.ts")
	if err != nil {
		t.Skipf("frontend sources not here: %v", err)
	}
	table := func(name string) map[string]string {
		block := regexp.MustCompile(`(?s)const ` + name + `: Record<string, string> = \{(.*?)\n\};`).FindSubmatch(src)
		if block == nil {
			t.Fatalf("table %s not found", name)
		}
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`(\w+): "(\w+)"`).FindAllSubmatch(block[1], -1) {
			out[string(m[1])] = string(m[2])
		}
		return out
	}
	codes, comparedAs := table("ISO_639_2_TO_1"), table("COMPARED_AS")
	client := func(code string) string {
		if v, ok := comparedAs[code]; ok {
			return v
		}
		if v, ok := codes[code]; ok {
			return v
		}
		return code
	}
	for _, known := range []map[string]string{codes, comparedAs, iso6392to1} {
		for code := range known {
			if got, want := client(code), Normalize(code); got != want {
				t.Errorf("%q: the players read %q, the server %q", code, got, want)
			}
		}
	}
}
