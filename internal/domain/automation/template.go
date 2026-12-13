package automation

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Value is what a variable holds for one event. Raw values are JSON already
// (a list of seasons, the event payload) and are inserted as they are in a
// JSON body; every other value is text.
type Value struct {
	Text string
	Raw  bool
}

// Vars maps a variable name to its value for one event.
type Vars map[string]Value

// Variables a media request event fills in.
var RequestVariables = []string{
	"tmdb_id", "tvdb_id", "imdb_id", "musicbrainz_id", "title", "year", "media_type", "seasons", "requested_by", "request_id",
}

// Variables every event fills in.
var CommonVariables = []string{"event", "occurred_at", "payload"}

// KnownVariable reports whether name is a variable a template may use.
func KnownVariable(name string) bool {
	return slices.Contains(RequestVariables, name) || slices.Contains(CommonVariables, name)
}

var varRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// ErrUnknownVariable: a template names a variable no event fills in.
var ErrUnknownVariable = errors.New("unknown template variable")

// TemplateVariables lists the variables a template uses, in order of first
// appearance.
func TemplateVariables(tmpl string) []string {
	var out []string
	for _, m := range varRe.FindAllStringSubmatch(tmpl, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// CheckTemplate refuses a template that names an unknown variable.
func CheckTemplate(tmpl string) error {
	for _, name := range TemplateVariables(tmpl) {
		if !KnownVariable(name) {
			return fmt.Errorf("%w: %s", ErrUnknownVariable, name)
		}
	}
	return nil
}

// jsonText escapes s for the inside of a JSON string, without the quotes.
func jsonText(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

func render(tmpl string, vars Vars, escape func(Value) string) string {
	return varRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		name := varRe.FindStringSubmatch(m)[1]
		v, ok := vars[name]
		if !ok {
			return ""
		}
		return escape(v)
	})
}

// ErrBodyNotJSON: a body sent as JSON does not parse once filled in.
var ErrBodyNotJSON = errors.New("the request body is not valid JSON once filled in")

// numberVariables hold a number: where a value is expected they are written
// bare, so a missing one leaves a body that does not parse and is not sent.
var numberVariables = []string{"tmdb_id", "tvdb_id", "year"}

// jsonValue is a variable written where JSON expects a value: a raw value
// as it is (null when missing), a number bare, any other text as a quoted
// string.
func jsonValue(name string, v Value) string {
	switch {
	case v.Raw:
		if v.Text == "" {
			return "null"
		}
		return v.Text
	case slices.Contains(numberVariables, name):
		return v.Text
	}
	return `"` + jsonText(v.Text) + `"`
}

// endsInString reports whether text, read from a place that is inside a JSON
// string or not, ends inside one.
func endsInString(text string, in bool) bool {
	for i := 0; i < len(text); i++ {
		switch {
		case in && text[i] == '\\':
			i++
		case text[i] == '"':
			in = !in
		}
	}
	return in
}

// renderJSON fills a JSON template. A variable inside a string becomes text
// escaped for that string; a variable where a value is expected becomes the
// whole value, quotes included when it is text.
func renderJSON(tmpl string, vars Vars) string {
	var b strings.Builder
	last, in := 0, false
	for _, m := range varRe.FindAllStringSubmatchIndex(tmpl, -1) {
		b.WriteString(tmpl[last:m[0]])
		in = endsInString(tmpl[last:m[0]], in)
		last = m[1]
		name := tmpl[m[2]:m[3]]
		v, ok := vars[name]
		switch {
		case !ok:
		case in && v.Raw && v.Text == "":
			b.WriteString("null")
		case in && v.Raw:
			b.WriteString(v.Text)
		case in:
			b.WriteString(jsonText(v.Text))
		default:
			b.WriteString(jsonValue(name, v))
		}
	}
	b.WriteString(tmpl[last:])
	return b.String()
}

// RenderBody fills the body template. In a JSON body a variable written
// where a value is expected is the whole value (text gets its quotes, a
// number stays bare, a raw value is inserted as it is), and a variable
// inside a string is text escaped for it, so a title carrying a quote cannot
// close the string it sits in. The body must parse once filled in. In a form
// body (isForm) a value is escaped as one field's value, so a title carrying
// "&" or "=" cannot add a field. Another body gets the values as they are.
func RenderBody(tmpl string, vars Vars, isJSON, isForm bool) (string, error) {
	if isForm {
		return render(tmpl, vars, func(v Value) string { return url.QueryEscape(v.Text) }), nil
	}
	if !isJSON {
		return render(tmpl, vars, func(v Value) string { return v.Text }), nil
	}
	out := renderJSON(tmpl, vars)
	if strings.TrimSpace(out) != "" && !json.Valid([]byte(out)) {
		return "", ErrBodyNotJSON
	}
	return out, nil
}

// RenderPath fills a path template: values are escaped for the path before
// the "?" and for the query after it, so no value can add a segment, a
// parameter or a host.
func RenderPath(tmpl string, vars Vars) string {
	path, query, hasQuery := strings.Cut(tmpl, "?")
	out := render(path, vars, func(v Value) string { return url.PathEscape(v.Text) })
	if hasQuery {
		out += "?" + render(query, vars, func(v Value) string { return url.QueryEscape(v.Text) })
	}
	return out
}
