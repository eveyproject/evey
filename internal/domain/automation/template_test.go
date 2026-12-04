package automation_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/eveyproject/evey/internal/domain/automation"
)

func TestRenderBody_JSONEscapesTextAndKeepsRaw(t *testing.T) {
	vars := automation.Vars{
		"title":   {Text: `Say "hi"` + "\n" + `\o/`},
		"tmdb_id": {Text: "603"},
		"seasons": {Text: "[1,2]", Raw: true},
	}
	out, err := automation.RenderBody(`{"title":"{{title}}","tmdbId":{{ tmdb_id }},"seasons":{{seasons}}}`, vars, true, false)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	var got struct {
		Title   string `json:"title"`
		TmdbID  int    `json:"tmdbId"`
		Seasons []int  `json:"seasons"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("rendered body does not parse: %v (%s)", err, out)
	}
	if got.Title != vars["title"].Text || got.TmdbID != 603 || len(got.Seasons) != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestRenderBody_ATitleCannotBreakOutOfItsString(t *testing.T) {
	vars := automation.Vars{"title": {Text: `x","admin":true,"y":"`}}
	out, err := automation.RenderBody(`{"title":"{{title}}"}`, vars, true, false)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["title"] != vars["title"].Text {
		t.Fatalf("the title escaped its string: %s", out)
	}
}

// Written where a value is expected, a text variable brings its own quotes,
// a number stays a number, and the same variable inside a string is still
// only text: nobody has to write "{{title}}".
func TestRenderBody_AVariableOutsideAStringIsAWholeValue(t *testing.T) {
	vars := automation.Vars{
		"title":   {Text: `Say "hi" \ {{year}}`},
		"year":    {Text: "1984"},
		"tmdb_id": {Text: "603"},
		"seasons": {Text: "[1,2]", Raw: true},
	}
	out, err := automation.RenderBody(
		`{"title": {{title}}, "label": "Request \"{{title}}\" ({{year}})", "year": {{year}}, "tmdbId": {{tmdb_id}}, "list": [{{title}}, {{seasons}}]}`, vars, true, false)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	var got struct {
		Title  string `json:"title"`
		Label  string `json:"label"`
		Year   int    `json:"year"`
		TmdbID int    `json:"tmdbId"`
		List   []any  `json:"list"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("rendered body does not parse: %v (%s)", err, out)
	}
	title := vars["title"].Text
	if got.Title != title || got.Label != `Request "`+title+`" (1984)` || got.Year != 1984 || got.TmdbID != 603 ||
		len(got.List) != 2 || got.List[0] != title {
		t.Fatalf("got %+v from %s", got, out)
	}
}

func TestRenderBody_InvalidJSONOnceFilledIsRefused(t *testing.T) {
	_, err := automation.RenderBody(`{"tvdbId": {{tvdb_id}}}`, automation.Vars{}, true, false)
	if !errors.Is(err, automation.ErrBodyNotJSON) {
		t.Fatalf("err = %v, want ErrBodyNotJSON", err)
	}
}

func TestRenderBody_MissingRawIsNull(t *testing.T) {
	out, err := automation.RenderBody(`{"s":{{seasons}}}`, automation.Vars{"seasons": {Raw: true}}, true, false)
	if err != nil || out != `{"s":null}` {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestRenderBody_TextModeIsVerbatim(t *testing.T) {
	out, err := automation.RenderBody("title={{title}}", automation.Vars{"title": {Text: `a"b`}}, false, false)
	if err != nil || out != `title=a"b` {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestRenderPath_ValuesCannotAddSegmentsOrParameters(t *testing.T) {
	vars := automation.Vars{"title": {Text: "a/b?c=d&e#f"}, "tmdb_id": {Text: "1&admin=1"}}
	got := automation.RenderPath("/api/{{title}}?id={{tmdb_id}}", vars)
	want := "/api/a%2Fb%3Fc=d&e%23f?id=1%26admin%3D1"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCheckTemplate(t *testing.T) {
	if err := automation.CheckTemplate(`{"a":"{{title}}","b":{{ payload }}}`); err != nil {
		t.Fatalf("known variables refused: %v", err)
	}
	if err := automation.CheckTemplate(`{{secret}}`); !errors.Is(err, automation.ErrUnknownVariable) {
		t.Fatalf("err = %v, want ErrUnknownVariable", err)
	}
}

// In a form body a value is one field's value: a title carrying "&" or "="
// cannot add a field of its own.
func TestRenderBody_FormValuesCannotAddAField(t *testing.T) {
	out, err := automation.RenderBody("title={{title}}&monitored=true", automation.Vars{"title": {Text: "x&monitored=false"}}, false, true)
	if err != nil || out != "title=x%26monitored%3Dfalse&monitored=true" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}
