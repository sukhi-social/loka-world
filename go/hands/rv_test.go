package main

import (
	"encoding/json"
	"testing"
)

func TestResolveInterpolation(t *testing.T) {
	task := Task{ID: 1, Content: "流れの、二度目"}
	var got any = task
	data, _ := json.Marshal(got)
	var m any
	_ = json.Unmarshal(data, &m)
	c := flowCtx{"t": map[string]any{"ok": true, "result": m}}
	out := resolveVal("${t.result.content} の途中", c)
	if out != "流れの、二度目 の途中" {
		t.Fatalf("got %q", out)
	}
	out = resolveVal("x${t.result.content}y", c)
	if out != "x流れの、二度目y" {
		t.Fatalf("mid: %q", out)
	}
}
