package pluginjson

import (
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestDecodeObject(t *testing.T) {
	m, err := DecodeObject("result_json", ` {"a": 1, "b": {"c": "d"}} `)
	if err != nil || m["a"] != float64(1) || m["b"].(map[string]any)["c"] != "d" {
		t.Fatalf("object: %v %v", m, err)
	}
	if empty, emptyErr := DecodeObject("result_json", " \n"); empty != nil || emptyErr != nil {
		t.Fatalf("empty is absent: %v %v", empty, emptyErr)
	}
	for name, s := range map[string]string{
		"array": `[]`, "number": `3`, "null": `null`, "malformed": `{"a":`, "trailing": `{}x`,
	} {
		_, objErr := DecodeObject("result_json", s)
		if !errors.Is(objErr, ErrNotObject) || !strings.Contains(objErr.Error(), "result_json is not a JSON object") {
			t.Errorf("%s: %v", name, objErr)
		}
	}
	_, err = DecodeObject("payload_json", `{"k":"`+strings.Repeat("x", MaxBytes)+`"}`)
	if !errors.Is(err, ErrTooBig) || !strings.Contains(err.Error(), "payload_json") {
		t.Errorf("too big: %v", err)
	}
}

func TestEncodeObject(t *testing.T) {
	if s, _ := EncodeObject(nil); s != "{}" {
		t.Errorf("nil: %q", s)
	}
	if s, _ := EncodeObject(map[string]any{"a": "b"}); s != `{"a":"b"}` {
		t.Errorf("object: %q", s)
	}
}

func TestOccurredAtIsRFC3339UTC(t *testing.T) {
	at := time.Unix(1_000_000_000, 6).In(time.FixedZone("x", 3600))
	got := OccurredAt(at)
	if !strings.HasSuffix(got, "Z") {
		t.Fatalf("not UTC: %q", got)
	}
	back, err := time.Parse(time.RFC3339, got)
	if err != nil || !back.Equal(at.Truncate(time.Second)) {
		t.Fatalf("got %q: %v", got, err)
	}
}

func TestKindlessPaths(t *testing.T) {
	s, err := structpb.NewStruct(map[string]any{"ok": 1, "list": []any{"a", map[string]any{}}, "sub": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	s.Fields["top"] = &structpb.Value{}
	s.Fields["sub"].GetStructValue().Fields["deep"] = &structpb.Value{}
	s.Fields["list"].GetListValue().Values = append(s.Fields["list"].GetListValue().Values, &structpb.Value{})
	got := KindlessPaths(s)
	want := []string{"list[2]", "sub.deep", "top"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
	if KindlessPaths(nil) != nil {
		t.Fatal("nil struct")
	}
}
