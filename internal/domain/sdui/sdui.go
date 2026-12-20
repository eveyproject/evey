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
	"slices"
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

	MaxLayers    = 12  // layers of a "layers" node
	MaxAssetPath = 200 // characters of an image's or a video's "src"
	MaxInput     = 100 // Unicode code points of an input's value
	MaxVideos    = 1   // "video" nodes per document: the one of the current state
	MaxOverlays  = 1   // "overlay" nodes per document: rain or snow over that video

	// MaxVideoBytes and MaxImageBytes bound the file behind a "video" and an
	// "image". The server measures the file before it sends the document; a
	// node over its limit is replaced by its fallback, like a node the
	// renderer does not know.
	MaxVideoBytes = 3 << 20
	MaxImageBytes = 2 << 20
)

// Asset kinds, as an AssetCheck receives them.
const (
	AssetImage = "image"
	AssetVideo = "video"
)

// AssetCheck reports whether the file a node names (kind is AssetImage or
// AssetVideo, path is relative to the plugin's web_root and already vetted
// by SafeAsset) may be shown: it exists, it is within the kind's size limit
// and, for a video, it is an H.264 MP4. The domain cannot see the disk, so
// the caller that can supplies it.
type AssetCheck func(kind, path string) bool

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
var NodeTypes = []string{"panel", "text", "kv", "table", "statBar", "link", "button", "image", "video", "overlay", "layers", "input", "options"}

// layerTypes are the node types one layer of a "layers" node may hold: what
// reads over a picture. Containers and controls that take text do not.
var layerTypes = map[string]bool{"text": true, "image": true, "video": true, "overlay": true, "kv": true, "statBar": true, "link": true, "button": true}

// Anchors lists where a layer sits in its "layers" node; "fill" covers it.
// Layers sharing an anchor stand one under the other, in their order.
var Anchors = []string{"fill", "top-start", "top", "top-end", "start", "center", "end", "bottom-start", "bottom", "bottom-end"}

// Ratios lists the shapes a "layers" node may take, width to height.
var Ratios = []string{"16:9", "21:9", "32:9", "4:3", "3:1", "1:1"}

// navPrefixes are the app routes a plugin may send the user to; the same list
// bounds the bridge's evey.navigate (hostProtocol.ts, ALLOWED_NAV_PREFIXES).
var navPrefixes = []string{"/home", "/library", "/media", "/player", "/settings", "/search"}

var (
	pathRe = regexp.MustCompile(`^/[A-Za-z0-9/._~-]*$`)
	nameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)
	// One or more path segments, each starting with a letter or a digit: no
	// leading dot, no "..", no scheme, no query.
	assetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)
	revRe   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)
)

var (
	imageExts = []string{".png", ".jpg", ".jpeg", ".webp"}
	videoExts = []string{".mp4"}
)

// SafeAsset is the trust boundary of a picture: a path relative to the
// plugin's web_root, served by this server's plugin asset route, with an
// extension of its kind. Never a URL: a document cannot make a client
// contact another host. Anything else is "".
func SafeAsset(v any, kind string) string {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > MaxAssetPath || strings.Contains(s, "..") || !assetRe.MatchString(s) {
		return ""
	}
	exts := imageExts
	if kind == AssetVideo {
		exts = videoExts
	}
	lower := strings.ToLower(s)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return s
		}
	}
	return ""
}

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
	return SanitizeWith(input, nil)
}

// SanitizeWith is Sanitize with the files behind the pictures checked: an
// "image" or a "video" whose file check refuses is replaced by its fallback
// or dropped. A nil check accepts every well-formed path, which is what a
// client does: the server already looked.
func SanitizeWith(input any, check AssetCheck) Document {
	root := object(input)
	doc := Empty()
	if !SupportedVersion(input) {
		return doc
	}
	if root["layout"] == "grid" {
		doc.Layout = "grid"
	}
	doc.Refresh = refresh(root["refresh"])
	s := &sanitizer{check: check}
	for _, raw := range array(root["nodes"], MaxArray) {
		if n := s.node(raw, 0); n != nil {
			doc.Nodes = append(doc.Nodes, n)
		}
	}
	return doc
}

// sanitizer carries what one document's walk counts.
type sanitizer struct {
	budget   int // nodes kept so far
	videos   int // "video" nodes kept so far
	overlays int // "overlay" nodes kept so far
	check    AssetCheck
}

// asset is SafeAsset followed by the file check, when there is one.
func (s *sanitizer) asset(v any, kind string) string {
	path := SafeAsset(v, kind)
	if path != "" && s.check != nil && !s.check(kind, path) {
		return ""
	}
	return path
}

// replace gives up on a node this renderer cannot draw (an unknown type, a
// picture that is refused): its node budget is reclaimed, and the fallback
// the author gave takes its place.
func (s *sanitizer) replace(n map[string]any, depth int) Node {
	s.budget--
	if fb, has := n["fallback"]; has && depth < MaxDepth {
		return s.node(fb, depth+1)
	}
	return nil
}

func (s *sanitizer) node(input any, depth int) Node {
	if s.budget >= MaxNodes {
		return nil
	}
	n, ok := input.(map[string]any)
	if !ok {
		return nil
	}
	s.budget++
	switch n["type"] {
	case "panel":
		children := []Node{}
		if depth < MaxDepth {
			for _, c := range array(n["children"], MaxArray) {
				if sc := s.node(c, depth+1); sc != nil {
					children = append(children, sc)
				}
			}
		}
		return Node{"type": "panel", "title": text(n["title"]), "subtitle": text(n["subtitle"]), "children": children}
	case "image":
		src := s.asset(n["src"], AssetImage)
		if src == "" {
			return s.replace(n, depth)
		}
		return Node{"type": "image", "src": src, "alt": text(n["alt"]), "fit": enum(n["fit"], "contain", "cover"), "size": enum(n["size"], "auto", "sm", "md", "lg", "fill"), "rev": rev(n["rev"])}
	case "video":
		src := ""
		if s.videos < MaxVideos {
			src = s.asset(n["src"], AssetVideo)
		}
		if src == "" {
			return s.replace(n, depth)
		}
		s.videos++
		return Node{"type": "video", "src": src, "poster": s.asset(n["poster"], AssetImage), "alt": text(n["alt"]), "rev": rev(n["rev"])}
	case "overlay":
		// A loop drawn over the layers under it in "screen": its black
		// vanishes, its light adds to the picture. A client that does not
		// know it skips it, rather than draw a black frame over the sky.
		src := ""
		if s.overlays < MaxOverlays {
			src = s.asset(n["src"], AssetVideo)
		}
		if src == "" {
			return s.replace(n, depth)
		}
		s.overlays++
		return Node{"type": "overlay", "src": src, "blend": enum(n["blend"], "screen"), "rev": rev(n["rev"])}
	case "layers":
		layers := []map[string]any{}
		if depth < MaxDepth {
			for _, l := range array(n["layers"], MaxLayers) {
				o := object(l)
				child := s.node(o["child"], depth+1)
				if child == nil || !layerTypes[child["type"].(string)] {
					continue
				}
				layers = append(layers, map[string]any{"anchor": enum(o["anchor"], "center", Anchors...), "child": child})
			}
		}
		return Node{"type": "layers", "ratio": enum(n["ratio"], "16:9", Ratios...), "layers": layers}
	case "input":
		name, _ := n["name"].(string)
		act := action(n["action"])
		if a, isInvoke := act.(map[string]any); !ValidName(name) || !isInvoke || a["type"] != "invoke" {
			// Without a name to send the value under, or an action to send
			// it with, the field is drawn disabled.
			name, act = "", nil
		}
		return Node{"type": "input", "name": name, "label": text(n["label"]), "placeholder": text(n["placeholder"]), "value": cut(text(n["value"]), MaxInput), "submit": text(n["submit"]), "action": act}
	case "options":
		items := []map[string]any{}
		for _, it := range array(n["items"], MaxArray) {
			o := object(it)
			items = append(items, map[string]any{"label": text(o["label"]), "detail": text(o["detail"]), "selected": o["selected"] == true, "action": action(o["action"])})
		}
		return Node{"type": "options", "label": text(n["label"]), "items": items}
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
		return Node{"type": "text", "value": text(n["value"]), "tone": tone(n["tone"]), "size": enum(n["size"], "md", "sm", "lg", "xl"), "weight": enum(n["weight"], "regular", "bold")}
	case "link":
		return Node{"type": "link", "label": text(n["label"]), "to": SafePath(n["to"]), "tone": tone(n["tone"])}
	case "button":
		return Node{"type": "button", "label": text(n["label"]), "tone": tone(n["tone"]), "action": action(n["action"])}
	default:
		// A type this version does not know.
		return s.replace(n, depth)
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

// enum is v when it is one of the values (the default included), def
// otherwise.
func enum(v any, def string, values ...string) string {
	s, ok := v.(string)
	if !ok {
		return def
	}
	if slices.Contains(values, s) {
		return s
	}
	return def
}

// rev is the revision of a picture: what a client adds to the file's address
// so a file rewritten in place is fetched again. "" when it is not one.
func rev(v any) string {
	s, ok := v.(string)
	if !ok || !revRe.MatchString(s) {
		return ""
	}
	return s
}

// cut shortens s to limit Unicode code points.
func cut(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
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
