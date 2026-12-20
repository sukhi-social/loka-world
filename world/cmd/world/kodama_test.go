package main

import (
	"strings"
	"testing"
)

func TestKodamaKeepTheirOwnThreadAndTalk(t *testing.T) {
	cs := session(t)
	call := func(tool string, args map[string]any) string { return text(callTool(t, cs, tool, args)) }
	set := func(k, p string) {
		call("shiori", map[string]any{"do": "set", "kodama": k, "project": p, "where": "途中", "next": "続き"})
	}
	set("a", "kakeibo")
	set("b", "niwa")
	if got := call("shiori", map[string]any{"do": "get", "kodama": "a"}); !strings.Contains(got, "しおり(kakeibo") {
		t.Fatalf("a のしおりは a のまま: %s", got)
	}
	call("shiori", map[string]any{"do": "say", "kodama": "a", "to": "b", "text": "表は触らないで"})
	call("shiori", map[string]any{"do": "say", "kodama": "a", "text": "みんなへ"})
	other := call("body", map[string]any{"do": "get", "kodama": "c"})
	if strings.Contains(other, "表は触らないで") || !strings.Contains(other, "みんなへ") || !strings.Contains(other, "ほかのこだま") {
		t.Fatalf("c: %s", other)
	}
	got := call("body", map[string]any{"do": "get", "kodama": "b"})
	if !strings.Contains(got, "表は触らないで") || !strings.Contains(got, "こだま: b") {
		t.Fatalf("b に届く: %s", got)
	}
	if again := call("body", map[string]any{"do": "get", "kodama": "b"}); strings.Contains(again, "表は触らないで") {
		t.Fatalf("言づては一度だけ: %s", again)
	}
	if got := call("body", map[string]any{"do": "get", "kodama": "だめ な名前"}); !strings.Contains(got, "断り") {
		t.Fatalf("空白の名前は断る: %s", got)
	}
	if got := call("shiori", map[string]any{"do": "who"}); strings.Contains(got, "だめ") {
		t.Fatalf("断った名前は残さない: %s", got)
	}
}

func TestPeekReachesEachKodamaOnce(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, nil)
	body := func(k string) string {
		return text(callTool(t, cs, "body", map[string]any{"do": "get", "kodama": k}))
	}
	body("a")
	body("b")
	if err := r.LogPeek("desk/x", "見たい"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"a", "b"} {
		if !strings.Contains(body(k), "desk/x") || strings.Contains(body(k), "desk/x") {
			t.Fatalf("%s には一度だけ知らせる", k)
		}
	}
	if strings.Contains(body("あとから"), "desk/x") {
		t.Fatal("誰かが読んだ知らせは、新しいこだまには出さない")
	}
}
