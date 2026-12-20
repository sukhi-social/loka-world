package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"loka/world/internal/pages"
)

const testPage = `
載せる = ["しおり:kakeibo", "file:achievements/r.md"]
題 = "家計簿"
def page(data):
    body = 本文(data["file:achievements/r.md"])
    return 縦([
        リンク(カード(見出し(data["しおり:kakeibo"]["次に"])), 内部=("案件", "kakeibo")),
        紐づけ(body, "やること", "t9"),
        リンク(本文("外"), 外部="https://example.org"),
    ])
`

func TestPagePublishNeedsApprovalAndKeepsSnapshot(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, nil)
	call := func(tool string, args map[string]any) string { return text(callTool(t, cs, tool, args)) }
	call("shiori", map[string]any{"do": "set", "project": "kakeibo", "where": "表", "next": "集計"})
	call("desk", map[string]any{"do": "write", "path": "achievements/r.md", "text": "<b>報告</b>"})
	call("desk", map[string]any{"do": "write", "path": "desk/kakeibo/pages/top.star", "text": testPage})

	mux := http.NewServeMux()
	mux.Handle("GET /p/{project}/{name}", pages.PublicHandler(r.World))
	get := func() (int, string) {
		rw := httptest.NewRecorder()
		mux.ServeHTTP(rw, httptest.NewRequest("GET", "/p/kakeibo/top", nil))
		return rw.Code, rw.Body.String()
	}

	got := call("page", map[string]any{"do": "request", "path": "desk/kakeibo/pages/top.star"})
	if !strings.Contains(got, "kakeibo/top") {
		t.Fatal(got)
	}
	if code, _ := get(); code != 404 {
		t.Fatalf("承認の前は出さない: %d", code)
	}
	req, _ := r.PageRequests()
	s := req["kakeibo/top"]
	if err := r.PageApprove(s.Key, "ちがう"); err == nil {
		t.Fatal("読んでいない写しは公開しない")
	}
	if err := r.PageApprove(s.Key, s.SHA256); err != nil {
		t.Fatal(err)
	}
	// 承認のあとで机が変わっても、外は写しのまま
	call("desk", map[string]any{"do": "write", "path": "achievements/r.md", "text": "あとから足した秘密"})
	code, body := get()
	if code != 200 || !strings.Contains(body, "&lt;b&gt;報告") || strings.Contains(body, "あとから") {
		t.Fatalf("%d %s", code, body)
	}
	for _, leak := range []string{"data-kind", "t9", "/window/", "achievements/"} {
		if strings.Contains(body, leak) {
			t.Errorf("外に %q が出ている: %s", leak, body)
		}
	}
	if !strings.Contains(body, `href="https://example.org"`) {
		t.Error("外部のリンクは残る")
	}
	// あとから「載せない」に足すと、公開中でも出さない
	if err := r.PageDenySet("報告", true); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(); code != 404 {
		t.Fatalf("載せない語: %d", code)
	}
	if got := call("page", map[string]any{"do": "request", "path": "desk/kakeibo/pages/top.star"}); !strings.Contains(got, "断り") {
		// 中身は差し替わっているが、宣言や字に語が無ければ通る
		t.Log(got)
	}
	r.PageDenySet("achievements/", true)
	if got := call("page", map[string]any{"do": "request", "path": "desk/kakeibo/pages/top.star"}); !strings.Contains(got, "断り") {
		t.Fatalf("載せない場所は申請できない: %s", got)
	}
}

func TestPageSourceCannotReachTheRoomOrBlowUp(t *testing.T) {
	cs := session(t)
	call := func(tool string, args map[string]any) string { return text(callTool(t, cs, tool, args)) }
	for name, src := range map[string]string{
		"read":  "載せる = []\ndef page(data):\n    return 本文(read('desk/x'))\n",
		"trash": "載せる = ['file:.trash/x']\ndef page(data):\n    return 本文('a')\n",
		"state": "載せる = ['file:../state/page_deny.json']\ndef page(data):\n    return 本文('a')\n",
		"boom":  "載せる = []\ndef page(data):\n    x = 本文('aaaaaaaaaa')\n    for i in range(40):\n        x = 縦([x, x])\n    return x\n",
	} {
		p := "desk/p/pages/" + name + ".star"
		call("desk", map[string]any{"do": "write", "path": p, "text": src})
		if got := call("page", map[string]any{"do": "preview", "path": p}); !strings.Contains(got, "断り") {
			t.Errorf("%s: %s", name, got)
		}
	}
}
