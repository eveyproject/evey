// Package pluginjson reads and writes the free payloads of the plugin API:
// JSON objects carried in *_json strings, and the deprecated
// google.protobuf.Struct fields they replace.
package pluginjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
)

// MaxBytes bounds one *_json field, like the other per-message limits.
const MaxBytes = 1 << 20

var (
	ErrNotObject = errors.New("is not a JSON object")
	ErrTooBig    = fmt.Errorf("is larger than %d bytes", MaxBytes)
)

// DecodeObject reads a *_json field. An empty string (after trim) is absent:
// nil, nil. Anything but a JSON object of at most MaxBytes is an error naming
// the field.
func DecodeObject(field, s string) (map[string]any, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if len(s) > MaxBytes {
		return nil, fmt.Errorf("%s %w", field, ErrTooBig)
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, fmt.Errorf("%s %w: %w", field, ErrNotObject, err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s %w", field, ErrNotObject)
	}
	return m, nil
}

// EncodeObject writes a payload as a JSON object, "{}" when empty.
func EncodeObject(m map[string]any) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// OccurredAt is an event date as the API carries it: RFC 3339, UTC.
func OccurredAt(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// KindlessPaths lists the values of s that carry no kind (a Value left
// unset by the plugin): protojson refuses them and AsMap turns them into
// null. Paths are dotted, list indexes in brackets.
func KindlessPaths(s *structpb.Struct) []string {
	var out []string
	walkStruct(s, "", &out)
	slices.Sort(out)
	return out
}

func walkStruct(s *structpb.Struct, prefix string, out *[]string) {
	for k, v := range s.GetFields() {
		walkValue(v, join(prefix, k), out)
	}
}

func walkValue(v *structpb.Value, path string, out *[]string) {
	switch k := v.GetKind().(type) {
	case nil:
		*out = append(*out, path)
	case *structpb.Value_StructValue:
		walkStruct(k.StructValue, path, out)
	case *structpb.Value_ListValue:
		for i, e := range k.ListValue.GetValues() {
			walkValue(e, path+"["+strconv.Itoa(i)+"]", out)
		}
	}
}

func join(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}
