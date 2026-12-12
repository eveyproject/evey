package sdui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// conformancePath is the vector file the TypeScript sanitizer replays too.
var conformancePath = filepath.Join("..", "..", "..", "frontend", "packages", "client", "src", "sdui", "conformance.json")

type conformanceFile struct {
	Version int `json:"version"`
	Vectors []struct {
		Name   string `json:"name"`
		Input  any    `json:"input"`
		Output any    `json:"output"`
	} `json:"vectors"`
}

// roundTrip is the document as a client receives it: encoded, then decoded.
func roundTrip(t *testing.T, doc Document) any {
	t.Helper()
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func TestSanitize_ConformanceVectors(t *testing.T) {
	raw, err := os.ReadFile(conformancePath)
	require.NoError(t, err)
	var file conformanceFile
	require.NoError(t, json.Unmarshal(raw, &file))
	assert.Equal(t, Version, file.Version)
	require.GreaterOrEqual(t, len(file.Vectors), 30, "the vector file lost entries")

	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			assert.Equal(t, v.Output, roundTrip(t, Sanitize(v.Input)))
		})
	}
}

// The vectors must exercise every node type, or a type could drift between
// the two implementations unseen.
func TestConformanceVectors_CoverEveryNodeType(t *testing.T) {
	raw, err := os.ReadFile(conformancePath)
	require.NoError(t, err)
	for _, typ := range NodeTypes {
		assert.Contains(t, string(raw), `"type": "`+typ+`"`)
	}
}

func decode(t *testing.T, doc string) any {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal([]byte(doc), &v))
	return v
}

func TestSanitize_CapsNodeCount(t *testing.T) {
	nodes := make([]any, 0, 60)
	for range 60 {
		children := make([]any, 0, 10)
		for range 10 {
			children = append(children, map[string]any{"type": "text", "value": "x"})
		}
		nodes = append(nodes, map[string]any{"type": "panel", "children": children})
	}
	doc := Sanitize(map[string]any{"version": float64(1), "nodes": nodes})

	total := 0
	for _, n := range doc.Nodes {
		total += 1 + len(n["children"].([]Node))
	}
	assert.Equal(t, MaxNodes, total)
}

func TestSanitize_CapsCollections(t *testing.T) {
	many := make([]any, 0, MaxArray+50)
	for range MaxArray + 50 {
		many = append(many, map[string]any{"type": "text", "value": "x"})
	}
	assert.Len(t, Sanitize(map[string]any{"nodes": many}).Nodes, MaxArray)

	pairs := make([]any, 0, MaxArray+1)
	for range MaxArray + 1 {
		pairs = append(pairs, map[string]any{"k": "a", "v": "b"})
	}
	doc := Sanitize(map[string]any{"nodes": []any{map[string]any{"type": "kv", "pairs": pairs}}})
	assert.Len(t, doc.Nodes[0]["pairs"], MaxArray)
}

// An unknown type gives its node budget back: 300 of them do not starve the
// nodes that follow.
func TestSanitize_UnknownTypesDoNotSpendTheBudget(t *testing.T) {
	nodes := make([]any, 0, MaxArray)
	for range MaxArray - 1 {
		nodes = append(nodes, map[string]any{"type": "hologram"})
	}
	nodes = append(nodes, map[string]any{"type": "text", "value": "last"})
	doc := Sanitize(map[string]any{"nodes": nodes})
	require.Len(t, doc.Nodes, 1)
	assert.Equal(t, "last", doc.Nodes[0]["value"])
}

// A chain of fallbacks is bounded by the nesting depth, not followed forever.
func TestSanitize_FallbackChainIsBounded(t *testing.T) {
	var node any = map[string]any{"type": "text", "value": "end"}
	for range 50 {
		node = map[string]any{"type": "hologram", "fallback": node}
	}
	assert.Empty(t, Sanitize(map[string]any{"nodes": []any{node}}).Nodes)
}

func TestSanitize_EmptyDocumentEncodesAnArray(t *testing.T) {
	raw, err := json.Marshal(Sanitize(nil))
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":1,"layout":"stack","refresh":0,"nodes":[]}`, string(raw))
}

func TestSupportedVersion(t *testing.T) {
	assert.True(t, SupportedVersion(decode(t, `{"nodes":[]}`)))
	assert.True(t, SupportedVersion(decode(t, `{"version":1}`)))
	assert.False(t, SupportedVersion(decode(t, `{"version":2}`)))
	assert.False(t, SupportedVersion(decode(t, `{"version":"1"}`)))
	assert.False(t, SupportedVersion(decode(t, `{"version":null}`)))
}

func TestSafePath(t *testing.T) {
	assert.Equal(t, "/media/abc", SafePath("/media/abc"))
	assert.Empty(t, SafePath("/media/"+strings.Repeat("a", MaxString)))
	assert.Empty(t, SafePath("/admin"))
	assert.Empty(t, SafePath(nil))
}

func TestValidName(t *testing.T) {
	assert.True(t, ValidName("vote.up"))
	assert.True(t, ValidName("a"))
	assert.False(t, ValidName(""))
	assert.False(t, ValidName("_private"))
	assert.False(t, ValidName("9lives"))
	assert.False(t, ValidName(strings.Repeat("a", 65)))
}
