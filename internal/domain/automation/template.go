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
	"tmdb_id", "tvdb_id", "imdb_id", "title", "year", "media_type", "seasons", "requested_by", "request_id",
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

// RenderBody fills the body template. A JSON body gets each text value
// escaped for a JSON string and each raw value as is, and must parse once
// filled in: a title carrying a quote cannot close the string it sits in.
// Another body gets the values as they are.
func RenderBody(tmpl string, vars Vars, isJSON bool) (string, error) {
	if !isJSON {
		return render(tmpl, vars, func(v Value) string { return v.Text }), nil
	}
	out := render(tmpl, vars, func(v Value) string {
		if v.Raw {
			if v.Text == "" {
				return "null"
			}
			return v.Text
		}
		return jsonText(v.Text)
	})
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
