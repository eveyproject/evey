package contractguard

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Streaming spec gate: docs/api/public/streaming.swagger.json is written by
// hand, because the routes it describes are registered on the HTTP mux and
// not generated from a proto. A hand-written spec drifts silently, so this
// file holds it to the code on three points:
//
//   - every operation in the spec is a route the mux registers, with the same
//     method, path and path parameters, behind the middleware the spec names
//     (x-evey-auth: stream, session or public);
//   - every route of the playback surface (the prefixes below) is in the spec
//     or in streamingUndocumented with the reason it is left out;
//   - the query parameters an operation lists, plus the ones it marks as
//     written by the server (x-evey-reserved-query), are exactly the ones the
//     route's handler reads.
//
// How the query reads are found: from the handler expression of the route's
// registration, every function and method it can reach inside the http adapter
// package is scanned for r.URL.Query().Get/Has, a variable assigned from
// Query(), and the parseIntQuery/splitCSVQuery/gateClosed helpers, with string
// constants resolved. Honest limits:
//   - method calls are resolved by a small local type inference (receivers,
//     composite literals, constructor results, struct fields); a call on a
//     value it cannot type follows the method only when its name is unique in
//     the package, otherwise it is not followed;
//   - calls into other packages are not followed: a query read moved out of
//     the adapter is invisible here;
//   - a key built at run time is not seen.

const streamingSpecPath = "docs/api/public/streaming.swagger.json"

// streamingSurface are the route prefixes a playback client uses outside the
// gRPC gateway. Every route registered under them is in the spec or below.
var streamingSurface = []string{
	"GET /api/v1/media/{id}/",
	"POST /api/v1/media/{id}/",
	"DELETE /api/v1/media/{id}/",
	"GET /api/v1/profiles/{id}/",
	"POST /api/v1/profiles/{id}/",
}

// streamingUndocumented are the routes of that surface deliberately left out
// of the spec. Adding one is deciding it is not part of what a third-party
// playback client may rely on.
var streamingUndocumented = map[string]string{
	"GET /api/v1/media/{id}/remux.mp4":                   "progressive MP4 for the web player of a browser without MSE; a client is pointed at the HLS master instead",
	"POST /api/v1/media/{id}/stream":                     "same handler as GET, kept for an older cast receiver; GET is the contract",
	"POST /api/v1/media/{id}/player-event":               "player telemetry of the first-party apps, its shape follows their players",
	"POST /api/v1/media/{id}/artwork/{artworkId}/select": "library editing, not playback",
	"GET /api/v1/media/{id}/download":                    "offline download, a separate feature with its own permission",
	"POST /api/v1/media/{id}/compat-download":            "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/compat-download/status":      "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/compat-download":             "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/reduced-download/plan":       "offline download, a separate feature with its own permission",
	"POST /api/v1/media/{id}/reduced-download":           "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/reduced-download/status":     "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/reduced-download/slice/{n}":  "offline download, a separate feature with its own permission",
	"DELETE /api/v1/media/{id}/reduced-download":         "offline download, a separate feature with its own permission",
	"GET /api/v1/media/{id}/snapshot":                    "one frame for the first-party editors (poster from a frame), not playback",
	"POST /api/v1/media/{id}/prewarm-next":               "a warm-up hint of the first-party players; nothing breaks without it",
	"POST /api/v1/media/{id}/cast-next":                  "the cast receiver's own door, it refuses everything but a cast token",
	"GET /api/v1/profiles/{id}/parental":                 "parental settings are edited by the account owner, a playback client only switches profiles",
	"PUT /api/v1/profiles/{id}/parental":                 "same",
	"POST /api/v1/profiles/{id}/parental/reset-lockout":  "account administration",
	"PUT /api/v1/profiles/{id}/schedule":                 "editing the opening hours is account administration; reading and unlocking them is documented",
	"GET /api/v1/profiles/{profileId}/avatar":            "an image the profile picker shows; documented with the profiles in the gateway spec",
	"POST /api/v1/profiles/{profileId}/avatar":           "profile editing",
	"GET /api/v1/media/{id}/subtitles/search":            "searching a subtitle provider, a library task of the first-party apps",
	"POST /api/v1/media/{id}/subtitles/download":         "same: adds a downloaded subtitle to the library",
	"GET /api/v1/media/{id}/subtitles":                   "same: lists the downloaded subtitles; a player reads the tracks from the media item",
	"DELETE /api/v1/media/{id}/subtitles/{subtitleId}":   "same",
}

type streamingSpec struct {
	Paths      map[string]map[string]streamingSpecOp `json:"paths"`
	Parameters map[string]streamingSpecParam         `json:"parameters"`
}

type streamingSpecOp struct {
	OperationID   string               `json:"operationId"`
	Parameters    []streamingSpecParam `json:"parameters"`
	Auth          string               `json:"x-evey-auth"`
	ReservedQuery []string             `json:"x-evey-reserved-query"`
	Responses     map[string]any       `json:"responses"`
}

type streamingSpecParam struct {
	Ref  string `json:"$ref"`
	Name string `json:"name"`
	In   string `json:"in"`
}

func loadStreamingSpec(t *testing.T) streamingSpec {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot, streamingSpecPath))
	if err != nil {
		t.Fatalf("read %s: %v", streamingSpecPath, err)
	}
	var spec streamingSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse %s: %v", streamingSpecPath, err)
	}
	if len(spec.Paths) == 0 {
		t.Fatalf("%s has no paths", streamingSpecPath)
	}
	// Resolve the shared parameters (#/parameters/<name>) in place.
	for path, verbs := range spec.Paths {
		for verb, op := range verbs {
			for i, prm := range op.Parameters {
				if prm.Ref == "" {
					continue
				}
				shared, ok := spec.Parameters[strings.TrimPrefix(prm.Ref, "#/parameters/")]
				if !ok {
					t.Fatalf("%s %s: unresolved parameter %s", verb, path, prm.Ref)
				}
				op.Parameters[i] = shared
			}
			verbs[verb] = op
		}
	}
	return spec
}

// specOps flattens the spec to "METHOD /path" -> operation.
func (s streamingSpec) ops() map[string]streamingSpecOp {
	out := map[string]streamingSpecOp{}
	for path, verbs := range s.Paths {
		for verb, op := range verbs {
			out[strings.ToUpper(verb)+" "+path] = op
		}
	}
	return out
}

var streamingPathParamRe = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// --- package index -----------------------------------------------------------

type httpRoute struct {
	pattern  string
	handler  ast.Expr
	file     *ast.File
	encl     *ast.FuncDecl
	authKind string // stream, session, admin, public
}

type httpPkg struct {
	files   []*ast.File
	funcs   map[string]*ast.FuncDecl            // package-level funcs by name
	methods map[string]map[string]*ast.FuncDecl // method name -> receiver type -> decl
	fields  map[string]map[string]string        // struct type -> field -> named type
	consts  map[string]string                   // package-level string constants
	routes  []httpRoute
}

var (
	httpPkgOnce sync.Once
	httpPkgVal  *httpPkg
	httpPkgErr  error
)

func loadHTTPPkg(t *testing.T) *httpPkg {
	t.Helper()
	httpPkgOnce.Do(func() { httpPkgVal, httpPkgErr = parseHTTPPkg() })
	if httpPkgErr != nil {
		t.Fatalf("parse http adapter: %v", httpPkgErr)
	}
	return httpPkgVal
}

// typeName returns the bare named type of a type expression (*T, T), or "".
func namedTypeOf(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return namedTypeOf(v.X)
	case *ast.Ident:
		return v.Name
	}
	return ""
}

var authCtorKind = map[string]string{
	"httpStreamAuthMiddleware":    "stream",
	"httpAuthMiddleware":          "session",
	"httpAdminMiddleware":         "admin",
	"httpScrapeOrAdminMiddleware": "admin",
}

func parseHTTPPkg() (*httpPkg, error) {
	dir := filepath.Join(repoRoot, "internal/adapters/driving/http")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	p := &httpPkg{
		funcs:   map[string]*ast.FuncDecl{},
		methods: map[string]map[string]*ast.FuncDecl{},
		fields:  map[string]map[string]string{},
		consts:  map[string]string{},
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if perr != nil {
			return nil, perr
		}
		p.files = append(p.files, f)
		for _, d := range f.Decls {
			switch decl := d.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil || len(decl.Recv.List) == 0 {
					p.funcs[decl.Name.Name] = decl
					continue
				}
				recv := namedTypeOf(decl.Recv.List[0].Type)
				if p.methods[decl.Name.Name] == nil {
					p.methods[decl.Name.Name] = map[string]*ast.FuncDecl{}
				}
				p.methods[decl.Name.Name][recv] = decl
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch s := spec.(type) {
					case *ast.ValueSpec:
						if decl.Tok != token.CONST {
							continue
						}
						for i, name := range s.Names {
							if i < len(s.Values) {
								if lit, ok := s.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
									p.consts[name.Name], _ = strconv.Unquote(lit.Value)
								}
							}
						}
					case *ast.TypeSpec:
						st, ok := s.Type.(*ast.StructType)
						if !ok {
							continue
						}
						fm := map[string]string{}
						for _, fld := range st.Fields.List {
							for _, n := range fld.Names {
								fm[n.Name] = namedTypeOf(fld.Type)
							}
						}
						p.fields[s.Name.Name] = fm
					}
				}
			}
		}
	}
	for _, f := range p.files {
		p.collectRoutes(f)
	}
	return p, nil
}

// collectRoutes records every mux.HandleFunc/Handle registration with a string
// literal pattern, its handler expression and the auth middleware wrapping it.
func (p *httpPkg) collectRoutes(f *ast.File) {
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		aliases := map[string]string{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i, rhs := range as.Rhs {
				call, ok := rhs.(*ast.CallExpr)
				if !ok || i >= len(as.Lhs) {
					continue
				}
				id, ok := call.Fun.(*ast.Ident)
				if !ok {
					continue
				}
				if kind, ok := authCtorKind[id.Name]; ok {
					if lhs, ok := as.Lhs[i].(*ast.Ident); ok {
						aliases[lhs.Name] = kind
					}
				}
			}
			return true
		})
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			if id, isIdent := sel.X.(*ast.Ident); !isIdent || id.Name != "mux" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			pattern, _ := strconv.Unquote(lit.Value)
			p.routes = append(p.routes, httpRoute{
				pattern:  pattern,
				handler:  call.Args[1],
				file:     f,
				encl:     fd,
				authKind: handlerAuthKind(call.Args[1], aliases),
			})
			return true
		})
	}
}

// handlerAuthKind is the outermost auth middleware applied to a handler.
func handlerAuthKind(expr ast.Expr, aliases map[string]string) string {
	kind := "public"
	ast.Inspect(expr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok {
			if k, ok := aliases[id.Name]; ok {
				kind = k
				return false
			}
			if k, ok := authCtorKind[id.Name]; ok {
				kind = k
				return false
			}
		}
		return true
	})
	return kind
}

// imports returns the identifiers naming imported packages in f.
func fileImports(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = true
	}
	return out
}

// localTypes infers the named type of the local variables of fd: receivers,
// parameters, and assignments from composite literals, new(T) and package
// constructors with a single named result.
func (p *httpPkg) localTypes(fd *ast.FuncDecl) map[string]string {
	out := map[string]string{}
	if fd.Recv != nil {
		for _, fld := range fd.Recv.List {
			for _, n := range fld.Names {
				out[n.Name] = namedTypeOf(fld.Type)
			}
		}
	}
	if fd.Type.Params != nil {
		for _, fld := range fd.Type.Params.List {
			for _, n := range fld.Names {
				out[n.Name] = namedTypeOf(fld.Type)
			}
		}
	}
	exprType := func(e ast.Expr) string {
		switch v := e.(type) {
		case *ast.UnaryExpr:
			if cl, ok := v.X.(*ast.CompositeLit); ok {
				return namedTypeOf(cl.Type)
			}
		case *ast.CompositeLit:
			return namedTypeOf(v.Type)
		case *ast.CallExpr:
			if id, ok := v.Fun.(*ast.Ident); ok {
				if id.Name == "new" && len(v.Args) == 1 {
					return namedTypeOf(v.Args[0])
				}
				if fn, ok := p.funcs[id.Name]; ok && fn.Type.Results != nil && len(fn.Type.Results.List) == 1 {
					return namedTypeOf(fn.Type.Results.List[0].Type)
				}
			}
		}
		return ""
	}
	if fd.Body == nil {
		return out
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			if len(v.Lhs) != len(v.Rhs) {
				return true
			}
			for i, lhs := range v.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					if tn := exprType(v.Rhs[i]); tn != "" {
						out[id.Name] = tn
					}
				}
			}
		case *ast.ValueSpec:
			for _, n := range v.Names {
				if tn := namedTypeOf(v.Type); tn != "" {
					out[n.Name] = tn
				}
			}
		}
		return true
	})
	return out
}

// exprNamedType types x.y.z chains through locals and struct fields.
func (p *httpPkg) exprNamedType(e ast.Expr, locals map[string]string) string {
	switch v := e.(type) {
	case *ast.Ident:
		return locals[v.Name]
	case *ast.SelectorExpr:
		if base := p.exprNamedType(v.X, locals); base != "" {
			return p.fields[base][v.Sel.Name]
		}
	case *ast.ParenExpr:
		return p.exprNamedType(v.X, locals)
	case *ast.StarExpr:
		return p.exprNamedType(v.X, locals)
	}
	return ""
}

// localCtors maps the locals of fd assigned from a package function call
// (h := mediaHandler(...), a, b := trickplayRouteHandlers(...)) to that
// function: a route registered with such a local runs what the call returned.
func (p *httpPkg) localCtors(fd *ast.FuncDecl) map[string]*ast.FuncDecl {
	out := map[string]*ast.FuncDecl{}
	if fd.Body == nil {
		return out
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 {
			return true
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		ctor, ok := p.funcs[id.Name]
		if !ok {
			return true
		}
		for _, lhs := range as.Lhs {
			if lid, ok := lhs.(*ast.Ident); ok {
				out[lid.Name] = ctor
			}
		}
		return true
	})
	return out
}

// wiringReceiver is the server type whose methods build handlers and their
// dependencies; they run once at boot, not per request, and are not followed
// (s.PlaybackDecider() would otherwise pull the whole HLS pipeline into
// playback-info).
const wiringReceiver = "HTTPServer"

// edges lists the package functions and methods node references, typed in the
// context of encl.
func (p *httpPkg) edges(node ast.Node, f *ast.File, encl *ast.FuncDecl) []*ast.FuncDecl {
	imports := fileImports(f)
	locals := p.localTypes(encl)
	ctors := p.localCtors(encl)
	var out []*ast.FuncDecl
	ast.Inspect(node, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := v.X.(*ast.Ident); ok && imports[id.Name] && locals[id.Name] == "" {
				return false // another package
			}
			byRecv, ok := p.methods[v.Sel.Name]
			if !ok {
				return true
			}
			if recv := p.exprNamedType(v.X, locals); recv != "" {
				if fd, ok := byRecv[recv]; ok && recv != wiringReceiver {
					out = append(out, fd)
				}
				return true
			}
			if len(byRecv) == 1 {
				for recv, fd := range byRecv {
					if recv != wiringReceiver {
						out = append(out, fd)
					}
				}
			}
		case *ast.Ident:
			fd, ok := p.funcs[v.Name]
			if !ok {
				fd, ok = ctors[v.Name]
			}
			// The auth middlewares are x-evey-auth's business, not the route's
			// parameters: the session one reads ?token= only to refuse it.
			if ok && authCtorKind[fd.Name.Name] == "" {
				out = append(out, fd)
			}
		}
		return true
	})
	return out
}

var queryHelpers = map[string]int{"parseIntQuery": 1, "splitCSVQuery": 1, "gateClosed": 1}

// queryReads lists the query keys node reads directly.
func (p *httpPkg) queryReads(node ast.Node) []string {
	key := func(e ast.Expr) string {
		switch v := e.(type) {
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				s, _ := strconv.Unquote(v.Value)
				return s
			}
		case *ast.Ident:
			return p.consts[v.Name]
		}
		return ""
	}
	isQueryCall := func(e ast.Expr) bool {
		c, ok := e.(*ast.CallExpr)
		if !ok {
			return false
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		return ok && s.Sel.Name == "Query" && len(c.Args) == 0
	}
	queryVars := map[string]bool{}
	ast.Inspect(node, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for i, rhs := range as.Rhs {
				if isQueryCall(rhs) {
					if id, ok := as.Lhs[i].(*ast.Ident); ok {
						queryVars[id.Name] = true
					}
				}
			}
		}
		return true
	})
	var out []string
	ast.Inspect(node, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.SelectorExpr:
			if (fn.Sel.Name == "Get" || fn.Sel.Name == "Has") && len(call.Args) == 1 {
				recvIsQuery := isQueryCall(fn.X)
				if id, ok := fn.X.(*ast.Ident); ok && queryVars[id.Name] {
					recvIsQuery = true
				}
				if recvIsQuery {
					if k := key(call.Args[0]); k != "" {
						out = append(out, k)
					}
				}
			}
		case *ast.Ident:
			if idx, ok := queryHelpers[fn.Name]; ok && len(call.Args) > idx {
				if k := key(call.Args[idx]); k != "" {
					out = append(out, k)
				}
			}
		}
		return true
	})
	return out
}

func (p *httpPkg) fileOf(fd *ast.FuncDecl) *ast.File {
	for _, f := range p.files {
		if f.Pos() <= fd.Pos() && fd.End() <= f.End() {
			return f
		}
	}
	return nil
}

// routeQueryReads is every query key the route's handler can read.
func (p *httpPkg) routeQueryReads(rt httpRoute) map[string]bool {
	reads := map[string]bool{}
	for _, k := range p.queryReads(rt.handler) {
		reads[k] = true
	}
	seen := map[*ast.FuncDecl]bool{}
	queue := p.edges(rt.handler, rt.file, rt.encl)
	for len(queue) > 0 {
		fd := queue[0]
		queue = queue[1:]
		if seen[fd] || fd.Body == nil {
			continue
		}
		seen[fd] = true
		for _, k := range p.queryReads(fd.Body) {
			reads[k] = true
		}
		queue = append(queue, p.edges(fd.Body, p.fileOf(fd), fd)...)
	}
	return reads
}

func (p *httpPkg) route(pattern string) (httpRoute, bool) {
	for _, rt := range p.routes {
		if rt.pattern == pattern {
			return rt, true
		}
	}
	return httpRoute{}, false
}

// streamingScanOverreach are reads the scan attributes to a route that cannot
// reach them at run time, each with the reason. They are removed from the
// route's set before the comparison.
var streamingScanOverreach = map[string][]string{
	// mediaHandler serves the artwork and the file from one closure that
	// branches on {artType}; the scan follows both branches.
	"GET /api/v1/media/{id}/stream": {"w"},
}

// --- tests -------------------------------------------------------------------

// TestStreamingSpecRoutesExist fails when an operation of the spec is not a
// route the mux registers, or its path parameters or auth differ.
func TestStreamingSpecRoutesExist(t *testing.T) {
	spec := loadStreamingSpec(t)
	pkg := loadHTTPPkg(t)
	for pattern, op := range spec.ops() {
		rt, ok := pkg.route(pattern)
		if !ok {
			t.Errorf("%s (%s) is in %s but no route registers it", pattern, op.OperationID, streamingSpecPath)
			continue
		}
		var want []string
		for _, m := range streamingPathParamRe.FindAllStringSubmatch(pattern, -1) {
			want = append(want, m[1])
		}
		var got []string
		for _, prm := range op.Parameters {
			if prm.In == "path" {
				got = append(got, prm.Name)
			}
		}
		sort.Strings(want)
		sort.Strings(got)
		if !slices.Equal(want, got) {
			t.Errorf("%s: path parameters in the spec %v, in the route %v", pattern, got, want)
		}
		if op.Auth != rt.authKind {
			t.Errorf("%s: spec says x-evey-auth %q, the route is wrapped as %q", pattern, op.Auth, rt.authKind)
		}
	}
}

// TestStreamingSurfaceIsDocumented fails when a route of the playback surface
// is neither in the spec nor in streamingUndocumented.
func TestStreamingSurfaceIsDocumented(t *testing.T) {
	spec := loadStreamingSpec(t).ops()
	pkg := loadHTTPPkg(t)
	registered := map[string]bool{}
	for _, rt := range pkg.routes {
		registered[rt.pattern] = true
		inSurface := false
		for _, prefix := range streamingSurface {
			if strings.HasPrefix(rt.pattern, prefix) {
				inSurface = true
			}
		}
		if !inSurface {
			continue
		}
		_, documented := spec[rt.pattern]
		_, excluded := streamingUndocumented[rt.pattern]
		switch {
		case documented && excluded:
			t.Errorf("%s is both in the spec and in streamingUndocumented", rt.pattern)
		case !documented && !excluded:
			t.Errorf("%s is a playback route missing from %s: document it, or list it in streamingUndocumented with the reason", rt.pattern, streamingSpecPath)
		}
	}
	for pattern := range streamingUndocumented {
		if !registered[pattern] {
			t.Errorf("streamingUndocumented lists %s, which no route registers any more: drop the line", pattern)
		}
	}
}

// TestStreamingSpecQueryParamsMatchCode fails when the query parameters an
// operation lists (plus its x-evey-reserved-query) differ from those its handler
// reads: a parameter renamed or dropped in the code, or a new one read and not
// documented.
func TestStreamingSpecQueryParamsMatchCode(t *testing.T) {
	spec := loadStreamingSpec(t)
	pkg := loadHTTPPkg(t)
	for pattern, op := range spec.ops() {
		rt, ok := pkg.route(pattern)
		if !ok {
			continue // reported by TestStreamingSpecRoutesExist
		}
		code := pkg.routeQueryReads(rt)
		for _, k := range streamingScanOverreach[pattern] {
			delete(code, k)
		}
		if rt.authKind == "stream" {
			// Read by the stream-token middleware in front of every such route.
			code["token"] = true
		}
		documented := map[string]bool{}
		for _, prm := range op.Parameters {
			if prm.In == "query" {
				documented[prm.Name] = true
			}
		}
		for _, k := range op.ReservedQuery {
			if documented[k] {
				t.Errorf("%s: %q is both a documented parameter and in x-evey-reserved-query", pattern, k)
			}
			documented[k] = true
		}
		var missing, stale []string
		for k := range code {
			if !documented[k] {
				missing = append(missing, k)
			}
		}
		for k := range documented {
			if !code[k] {
				stale = append(stale, k)
			}
		}
		sort.Strings(missing)
		sort.Strings(stale)
		if len(missing) > 0 {
			t.Errorf("%s: the handler reads query parameters the spec does not list: %v (document them, or list them in x-evey-reserved-query when a client must not set them itself)", pattern, missing)
		}
		if len(stale) > 0 {
			t.Errorf("%s: the spec lists query parameters the handler no longer reads: %v", pattern, stale)
		}
	}
}

// TestStreamingSpecQueryScanSeesKnownReads keeps the scanner honest: if it
// stops finding reads it is known to find, every comparison above would pass
// on an empty set.
func TestStreamingSpecQueryScanSeesKnownReads(t *testing.T) {
	pkg := loadHTTPPkg(t)
	cases := map[string][]string{
		"GET /api/v1/media/{id}/playback-info": {"videoCodecs", "audioTrack", "subtitleTrack", "maxBitrate"},
		"GET /api/v1/media/{id}/hls/{file}":    {"videoCodecs", "fp", "startSec", "screenHeight"},
		"POST /api/v1/media/{id}/stream-token": {"purpose"},
	}
	for pattern, want := range cases {
		rt, ok := pkg.route(pattern)
		if !ok {
			t.Errorf("route %s not found", pattern)
			continue
		}
		got := pkg.routeQueryReads(rt)
		for _, k := range want {
			if !got[k] {
				t.Errorf("%s: the scan no longer sees the read of %q", pattern, k)
			}
		}
	}
}
