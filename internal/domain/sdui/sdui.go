// Package sdui holds the schema of a plugin's server-driven UI surface and the
// sanitizer every plugin answer goes through before a client sees it.
//
// A plugin describes UI as data: a tree of nodes of a closed list of types.
// The clients render that tree with their own components (web, phone,
// television, third-party clients), so the same answer works where a WebView
// does not exist. Sanitize is the server-side trust boundary; its TypeScript
// twin (frontend/packages/client/src/sdui/schema.ts) runs again in each
// client. Both replay the vectors of
// frontend/packages/client/src/sdui/conformance.json, which is what keeps them
// giving the same answer.
package sdui

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Version is the schema version this server speaks.
const Version = 1

// Limits of a document. A plugin answer beyond them is cut, never refused.
const (
	MaxNodes   = 250  // nodes across the tree
	MaxDepth   = 5    // panel nesting
	MaxString  = 500  // Unicode code points per string
	MaxArray   = 100  // items, rows, pairs, children per collection
	MaxCells   = 12   // columns of a table, cells of a row
	MaxParams  = 16   // parameters of an invoke action
	MinRefresh = 10   // seconds
	MaxRefresh = 3600 // seconds
)

// Node is one sanitized node: its "type" and the fields of that type.
type Node map[string]any

// Document is a sanitized SDUI document, ready to be sent to a client.
type Document struct {
	Version int    `json:"version"`
	Layout  string `json:"layout"`
	// Refresh is the number of seconds between two automatic reloads while
	// the surface is on screen; 0 for none.
	Refresh int    `json:"refresh"`
	Nodes   []Node `json:"nodes"`
}

// Empty is the document of a surface with nothing to show.
func Empty() Document {
	return Document{Version: Version, Layout: "stack", Refresh: 0, Nodes: []Node{}}
}

// NodeTypes lists every node type of the schema, in the order the reference
// documents them.
var NodeTypes = []string{"panel", "text", "kv", "table", "statBar", "link", "button"}

// navPrefixes are the app routes a plugin may send the user to; the same list
// bounds the bridge's evey.navigate (hostProtocol.ts, ALLOWED_NAV_PREFIXES).
var navPrefixes = []string{"/home", "/library", "/media", "/player", "/settings", "/search"}

var (
	pathRe = regexp.MustCompile(`^/[A-Za-z0-9/._~-]*$`)
	nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)
)

// ValidName reports whether s can name an invoke action or one of its
// parameters.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// SupportedVersion reports whether input declares a schema version this
// server speaks. A document without a version counts as version 1.
func SupportedVersion(input any) bool {
	v, present := object(input)["version"]
	if !present {
		return true
	}
	f, ok := v.(float64)
	return ok && f == Version
}

// Sanitize turns an untrusted plugin answer (decoded JSON) into a document
// that is safe to render. Unknown node types are replaced by their fallback
// or dropped, strings are bounded, enums are closed and navigation targets
// are internal app routes. A document of another version comes back empty.
func Sanitize(input any) Document {
	root := object(input)
	doc := Empty()
	if !SupportedVersion(input) {
		return doc
	}
	if root["layout"] == "grid" {
		doc.Layout = "grid"
	}
	doc.Refresh = refresh(root["refresh"])
	budget := 0
	for _, raw := range array(root["nodes"], MaxArray) {
		if n := sanitizeNode(raw, 0, &budget); n != nil {
			doc.Nodes = append(doc.Nodes, n)
		}
	}
	return doc
}

func sanitizeNode(input any, depth int, budget *int) Node {
	if *budget >= MaxNodes {
		return nil
	}
	n, ok := input.(map[string]any)
	if !ok {
		return nil
	}
	*budget++
	switch n["type"] {
	case "panel":
		children := []Node{}
		if depth < MaxDepth {
			for _, c := range array(n["children"], MaxArray) {
				if sc := sanitizeNode(c, depth+1, budget); sc != nil {
					children = append(children, sc)
				}
			}
		}
		return Node{"type": "panel", "title": text(n["title"]), "subtitle": text(n["subtitle"]), "children": children}
	case "statBar":
		items := []map[string]any{}
		for _, it := range array(n["items"], MaxArray) {
			o := object(it)
			items = append(items, map[string]any{"label": text(o["label"]), "value": number(o["value"]), "max": math.Max(1, number(o["max"]))})
		}
		return Node{"type": "statBar", "items": items}
	case "table":
		rows := []map[string]any{}
		for _, r := range array(n["rows"], MaxArray) {
			o := object(r)
			rows = append(rows, map[string]any{"cells": texts(o["cells"], MaxCells), "tone": tone(o["tone"]), "to": SafePath(o["to"])})
		}
		return Node{"type": "table", "columns": texts(n["columns"], MaxCells), "rows": rows}
	case "kv":
		pairs := []map[string]any{}
		for _, p := range array(n["pairs"], MaxArray) {
			o := object(p)
			pairs = append(pairs, map[string]any{"k": text(o["k"]), "v": text(o["v"]), "tone": tone(o["tone"])})
		}
		return Node{"type": "kv", "pairs": pairs}
	case "text":
		return Node{"type": "text", "value": text(n["value"]), "tone": tone(n["tone"])}
	case "link":
		return Node{"type": "link", "label": text(n["label"]), "to": SafePath(n["to"]), "tone": tone(n["tone"])}
	case "button":
		return Node{"type": "button", "label": text(n["label"]), "tone": tone(n["tone"]), "action": action(n["action"])}
	default:
		// A type this version does not know: its node budget is reclaimed,
		// and the fallback the author gave for older renderers takes its
		// place.
		*budget--
		if fb, has := n["fallback"]; has && depth < MaxDepth {
			return sanitizeNode(fb, depth+1, budget)
		}
		return nil
	}
}

// action returns the sanitized action, or nil when it is not understood: a
// client draws the control disabled.
func action(v any) any {
	a := object(v)
	switch a["type"] {
	case "navigate":
		to := SafePath(a["to"])
		if to == "" {
			return nil
		}
		return map[string]any{"type": "navigate", "to": to}
	case "refresh":
		return map[string]any{"type": "refresh"}
	case "invoke":
		name, ok := a["name"].(string)
		if !ok || !ValidName(name) {
			return nil
		}
		raw := object(a["params"])
		keys := make([]string, 0, len(raw))
		for k := range raw {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		params := map[string]any{}
		for _, k := range keys {
			if len(params) >= MaxParams {
				break
			}
			if !ValidName(k) {
				continue
			}
			switch raw[k].(type) {
			case string, float64:
				params[k] = text(raw[k])
			}
		}
		return map[string]any{"type": "invoke", "name": name, "params": params}
	default:
		return nil
	}
}

// SafePath is the trust boundary of SDUI navigation: an internal absolute app
// path under a prefix a plugin may send the user to, or "".
func SafePath(v any) string {
	s, ok := v.(string)
	if !ok || s == "" || utf8.RuneCountInString(s) > MaxString {
		return ""
	}
	if s[0] != '/' || strings.HasPrefix(s, "//") || strings.Contains(s, "..") || !pathRe.MatchString(s) {
		return ""
	}
	for _, p := range navPrefixes {
		if s == p || strings.HasPrefix(s, p+"/") {
			return s
		}
	}
	return ""
}

func object(v any) map[string]any {
	if o, ok := v.(map[string]any); ok {
		return o
	}
	return map[string]any{}
}

func array(v any, limit int) []any {
	a, ok := v.([]any)
	if !ok {
		return nil
	}
	if len(a) > limit {
		return a[:limit]
	}
	return a
}

func texts(v any, limit int) []string {
	out := []string{}
	for _, c := range array(v, limit) {
		out = append(out, text(c))
	}
	return out
}

// text is a string cut to MaxString code points; a number is written in plain
// decimal digits, the one form the TypeScript sanitizer writes the same way.
func text(v any) string {
	switch t := v.(type) {
	case string:
		if utf8.RuneCountInString(t) <= MaxString {
			return t
		}
		return string([]rune(t)[:MaxString])
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return ""
		}
		if t == 0 {
			return "0"
		}
		if abs := math.Abs(t); abs < 1e-6 || abs >= 1e21 {
			return ""
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return ""
	}
}

func number(v any) float64 {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

func tone(v any) string {
	switch v {
	case "accent", "ok", "warn", "muted":
		return v.(string)
	default:
		return "default"
	}
}

func refresh(v any) int {
	n := math.Floor(number(v))
	if n <= 0 {
		return 0
	}
	return int(math.Min(MaxRefresh, math.Max(MinRefresh, n)))
}
