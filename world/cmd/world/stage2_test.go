package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"loka/world/internal/sukhi"
	"loka/world/internal/window"
)

// gateOf は、返事の result.gate を取り出す。
func gateOf(t *testing.T, res map[string]any) map[string]any {
	t.Helper()
	g, ok := res["gate"].(map[string]any)
	if !ok {
		t.Fatalf("no gate in %#v", res)
	}
	return g
}

func resultOf(t *testing.T, sc any) map[string]any {
	t.Helper()
	m, _ := sc.(map[string]any)
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %#v", sc)
	}
	return r
}

func TestShareGoesThroughTheGateOnce(t *testing.T) {
	cs := session(t)
	if r := callTool(t, cs, "desk", map[string]any{"do": "write", "path": "achievements/kakeibo/report.md", "text": "11月のまとめ"}); r.IsError {
		t.Fatal(text(r))
	}
	r := callTool(t, cs, "share", map[string]any{"do": "draft", "path": "achievements/kakeibo/report.md"})
	if r.IsError {
		t.Fatal(text(r))
	}
	res := resultOf(t, r.StructuredContent)
	if res["to"] != "shared_drive/kakeibo/report.md" {
		t.Fatalf("to = %v", res["to"])
	}
	g := gateOf(t, res)
	if g["status"] != "pending" {
		t.Fatalf("gate: %#v", g)
	}
	// 下書きだけでは、何も動かない。
	if r := callTool(t, cs, "desk", map[string]any{"do": "read", "path": "achievements/kakeibo/report.md"}); r.IsError {
		t.Fatal("draft must not move the file")
	}
	acc := map[string]any{"do": "accept", "path": "achievements/kakeibo/report.md", "id": g["id"], "hash": g["hash"]}
	if r := callTool(t, cs, "share", acc); r.IsError {
		t.Fatal(text(r))
	}
	if r := callTool(t, cs, "desk", map[string]any{"do": "read", "path": "shared_drive/kakeibo/report.md"}); r.IsError {
		t.Fatal(text(r))
	}
	if r := callTool(t, cs, "share", acc); !r.IsError {
		t.Fatal("second accept must be refused")
	}
}

func TestShareRefusesChangedContentAndSecrets(t *testing.T) {
	cs := session(t)
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/a.md", "text": "はじめ"})
	g := gateOf(t, resultOf(t, callTool(t, cs, "share", map[string]any{"do": "draft", "path": "desk/a.md"}).StructuredContent))
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/a.md", "text": "書きかえた"})
	r := callTool(t, cs, "share", map[string]any{"do": "accept", "path": "desk/a.md", "id": g["id"], "hash": g["hash"]})
	if !r.IsError || !strings.Contains(text(r), "下書きと違う") {
		t.Fatalf("changed content: %q", text(r))
	}

	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/key.md", "text": "token: ghp_aaaaaaaaaaaaaaaaaaaaaaaa"})
	g = gateOf(t, resultOf(t, callTool(t, cs, "share", map[string]any{"do": "draft", "path": "desk/key.md"}).StructuredContent))
	if g["status"] != "held" || !strings.Contains(g["reason"].(string), "GitHub") {
		t.Fatalf("secret: %#v", g)
	}

	if r := callTool(t, cs, "desk", map[string]any{"do": "write", "path": "shared_drive/x.md", "text": "x"}); !r.IsError || !strings.Contains(text(r), "share") {
		t.Fatalf("desk write to shared_drive: %q", text(r))
	}
}

// fakeSukhi は、Mastodon 互換の小さな広場。
type fakeSukhi struct {
	mu    sync.Mutex
	posts []map[string]any
}

func (f *fakeSukhi) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/statuses", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer voice" {
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.posts = append(f.posts, body)
		f.mu.Unlock()
		reply, _ := body["in_reply_to_id"].(string)
		json.NewEncoder(w).Encode(map[string]any{"id": "s9", "url": "https://sukhi.test/@shiro/s9", "visibility": body["visibility"], "in_reply_to_id": reply})
	})
	mux.HandleFunc("GET /api/v1/statuses/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "s1" {
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "s1", "visibility": "private", "account": map[string]any{"acct": "hinata"}})
	})
	mux.HandleFunc("GET /api/v1/notifications", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]any{map[string]any{"status": map[string]any{
			"id": "s1", "content": "<p>シロ、<br>おはよう &amp; よろしく</p>", "created_at": "2026-12-11T08:00:00Z",
			"account": map[string]any{"acct": "hinata"},
		}}})
	})
	return mux
}

func TestSukhiPostAndReplyThroughGate(t *testing.T) {
	f := &fakeSukhi{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	chk := &okChecker{}
	cs, _ := sessionWith(t, chk, &sukhi.Client{Base: srv.URL, Token: "voice", HTTP: srv.Client()})

	r := callTool(t, cs, "sukhi", map[string]any{"do": "mentions"})
	if r.IsError || !strings.Contains(text(r), "おはよう & よろしく") {
		t.Fatalf("mentions: %q", text(r))
	}

	draft := callTool(t, cs, "sukhi", map[string]any{"do": "post", "text": "こんにちは、世界。"})
	g := gateOf(t, resultOf(t, draft.StructuredContent))
	if g["status"] != "pending" || len(f.posts) != 0 {
		t.Fatalf("draft must not post: %#v %v", g, f.posts)
	}
	// いまの部屋(node/outgoing.mjs)と同じ hash。
	if g["hash"] != "7bb1c25d17ce6df6969c0d82703110c7abbd2042f7431df1ad5f4bb7d02423ee" {
		t.Fatalf("hash = %v", g["hash"])
	}
	if len(chk.texts) != 1 || chk.texts[0] != "こんにちは、世界。" {
		t.Fatalf("checker saw %v", chk.texts)
	}
	r = callTool(t, cs, "sukhi", map[string]any{"do": "post", "text": "こんにちは、世界。", "id": g["id"], "hash": g["hash"]})
	if r.IsError || len(f.posts) != 1 || f.posts[0]["visibility"] != "unlisted" {
		t.Fatalf("post: %q %v", text(r), f.posts)
	}

	// reply は元(private)より広げない。宛名を足す。
	args := map[string]any{"do": "reply", "status_id": "s1", "text": "おはよう", "visibility": "public"}
	g = gateOf(t, resultOf(t, callTool(t, cs, "sukhi", args).StructuredContent))
	args["id"], args["hash"] = g["id"], g["hash"]
	r = callTool(t, cs, "sukhi", args)
	if r.IsError {
		t.Fatal(text(r))
	}
	last := f.posts[len(f.posts)-1]
	if last["visibility"] != "private" || last["status"] != "@hinata おはよう" || last["in_reply_to_id"] != "s1" {
		t.Fatalf("reply: %v", last)
	}
}

func TestSukhiWithoutVoiceNamesNextMove(t *testing.T) {
	cs := session(t)
	r := callTool(t, cs, "sukhi", map[string]any{"do": "post", "text": "x"})
	if !r.IsError || !strings.Contains(text(r), "SUKHI_TOKEN") {
		t.Fatalf("%q", text(r))
	}
}

func TestSukhiHeldWithoutChecker(t *testing.T) {
	f := &fakeSukhi{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	cs, _ := sessionWith(t, nil, &sukhi.Client{Base: srv.URL, Token: "voice", HTTP: srv.Client()})
	g := gateOf(t, resultOf(t, callTool(t, cs, "sukhi", map[string]any{"do": "post", "text": "x"}).StructuredContent))
	if g["status"] != "held" || g["id"] != nil {
		t.Fatalf("no checker must hold: %#v", g)
	}
}

func TestWindowPeekNeedsReasonAndTellsTheResident(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, &sukhi.Client{})
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/kakeibo/plan.md", "text": "<script>x</script>"})
	srv := httptest.NewServer(http.StripPrefix("/window", (&window.Window{W: r.World, Key: "owner-key"}).Handler()))
	defer srv.Close()

	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(path string, cookie *http.Cookie) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	if code, _ := get("/window/peek?path=desk&reason=x", nil); code != 401 {
		t.Fatalf("no login: %d", code)
	}
	res, err := client.PostForm(srv.URL+"/window/login", url.Values{"key": {"wrong"}})
	if err != nil || res.StatusCode != 401 {
		t.Fatalf("wrong key: %v %d", err, res.StatusCode)
	}
	res, _ = client.PostForm(srv.URL+"/window/login", url.Values{"key": {"owner-key"}})
	var cookie *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "loka_window" {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || strings.Contains(cookie.Value, "owner-key") {
		t.Fatalf("cookie: %+v", cookie)
	}

	if code, body := get("/window/peek?path=desk/kakeibo/plan.md", cookie); code != 200 || !strings.Contains(body, "理由") {
		t.Fatalf("ask reason: %d", code)
	}
	if code, _ := get("/window/peek?path=shared_drive", cookie); code != 400 {
		t.Fatalf("shared via peek: %d", code)
	}
	code, body := get("/window/peek?path=desk/kakeibo/plan.md&reason="+url.QueryEscape("進み具合を見たい"), cookie)
	if code != 200 || !strings.Contains(body, "&lt;script&gt;") || strings.Contains(body, "<script>") {
		t.Fatalf("peek file: %d %s", code, body)
	}

	// 住人には、次の返事の終わりで一度だけ知らされる。
	first := text(callTool(t, cs, "welcome", nil))
	if !strings.Contains(first, "窓口: 持ち主が desk/kakeibo/plan.md を見た(理由: 進み具合を見たい") {
		t.Fatalf("resident not told: %s", first)
	}
	if strings.Contains(text(callTool(t, cs, "welcome", nil)), "窓口:") {
		t.Fatal("told twice")
	}
	if _, home := get("/window/", cookie); !strings.Contains(home, "進み具合を見たい") {
		t.Fatal("home should list the peek")
	}
}
