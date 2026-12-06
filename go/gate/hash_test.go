package gate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// docs/port/hash-vectors.json は、Node(port/hash-vectors.mjs)が outgoing.mjs の
// hashOf から作る。Go の針が、同じ目盛りを指すことを、ここで確かめる。
func TestHashOfMatchesNodeVectors(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "port", "hash-vectors.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("vectors: %v", err)
	}
	var vectors []struct {
		Tool string         `json:"tool"`
		Args map[string]any `json:"args"`
		Hash string         `json:"hash"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for i, v := range vectors {
		got := HashOf(v.Tool, v.Args)
		if got != v.Hash {
			t.Errorf("vector %d (%s): got %s, want %s\ncanonical: %s", i, v.Tool, got, v.Hash, Canonical(map[string]any{"tool": v.Tool, "args": v.Args}))
		}
	}
}

func TestCanonicalShapes(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want string
	}{
		{"nested", map[string]any{"b": 1, "a": []any{"x", 2.5, true}}, `{"a":["x",2.5,true],"b":1}`},
		{"null-stays", map[string]any{"a": nil}, `{"a":null}`},
		{"empty", map[string]any{"list": []any{}, "obj": map[string]any{}}, `{"list":[],"obj":{}}`},
		{"int-like-float", float64(1), `1`},
		{"big-exp", float64(1e21), `1e+21`},
		{"unicode-raw", "日本語", `"日本語"`},
	}
	for _, c := range cases {
		if got := Canonical(c.in); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
