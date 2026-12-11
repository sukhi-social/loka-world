package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"loka/world/internal/sukhi"
	"loka/world/internal/window"
)

func TestRhythmPortions(t *testing.T) {
	cs := session(t)
	callTool(t, cs, "review", map[string]any{"do": "add", "prompt": "loka の意味は?", "answer": "世界", "keep_days": 0})
	callTool(t, cs, "task", map[string]any{"do": "add", "content": "12月の表", "project": "kakeibo"})

	m := resultOf(t, callTool(t, cs, "welcome", map[string]any{"do": "morning"}).StructuredContent)
	if m["part"] != "朝" || m["tasks"] == nil {
		t.Fatalf("morning: %#v", m)
	}
	n := resultOf(t, callTool(t, cs, "welcome", map[string]any{"do": "night"}).StructuredContent)
	if n["tidy"] == nil || n["tasks"] != nil {
		t.Fatalf("night: %#v", n)
	}
	again := text(callTool(t, cs, "welcome", map[string]any{"do": "morning"}))
	if !strings.Contains(again, "もう済んでいる") {
		t.Fatalf("second morning: %s", again)
	}
	if r := callTool(t, cs, "welcome", map[string]any{"do": "midnight"}); !r.IsError {
		t.Fatal("unknown part must be refused")
	}
	if !strings.Contains(text(callTool(t, cs, "welcome", nil)), "ここは、シロの部屋") {
		t.Fatal("plain welcome must stay the guide")
	}
}

const sumTool = `
def run(args):
    total = 0
    for line in read(args["file"]).strip().split("\n"):
        total += int(line.split(",")[1])
    return total
`

func TestCraftGrowsAndOnlyTheOwnerPromotes(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, &sukhi.Client{})
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/kakeibo/nov.csv", "text": "食費,1200\n本,800"})
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/kakeibo/tools/sum_csv.star", "text": sumTool})

	tr := callTool(t, cs, "craft", map[string]any{"do": "try", "path": "desk/kakeibo/tools/sum_csv.star", "args": map[string]any{"file": "nov.csv"}})
	if tr.IsError || fmt.Sprint(resultOf(t, tr.StructuredContent)["value"]) != "2000" {
		t.Fatalf("try: %s", text(tr))
	}
	if r := callTool(t, cs, "craft", map[string]any{"do": "use", "name": "sum_csv", "project": "kakeibo"}); !r.IsError {
		t.Fatal("not promoted yet")
	}
	if r := callTool(t, cs, "craft", map[string]any{"do": "propose", "path": "desk/kakeibo/tools/sum_csv.star"}); !r.IsError {
		t.Fatal("propose needs a note")
	}
	if r := callTool(t, cs, "craft", map[string]any{"do": "propose", "path": "desk/kakeibo/tools/sum_csv.star", "note": "CSV の二列目を足す"}); r.IsError {
		t.Fatal(text(r))
	}

	srv := httptest.NewServer(http.StripPrefix("/window", (&window.Window{W: r.World, Key: "owner-key"}).Handler()))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, _ := client.PostForm(srv.URL+"/window/login", url.Values{"key": {"owner-key"}})
	cookie := res.Cookies()[0]
	post := func(form url.Values) int {
		req, _ := http.NewRequest("POST", srv.URL+"/window/craft/promote", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(cookie)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	page := func(path string) string {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.AddCookie(cookie)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := res.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		return b.String()
	}

	if home := page("/window/"); !strings.Contains(home, "sum_csv") || !strings.Contains(home, "CSV の二列目を足す") {
		t.Fatal("home should list the proposal")
	}
	body := page("/window/craft?name=sum_csv")
	if !strings.Contains(body, "read(args[&#34;file&#34;])") {
		t.Fatalf("source must be shown escaped: %s", body)
	}
	i := strings.Index(body, `name="sha" value="`)
	sha := body[i+len(`name="sha" value="`) : i+len(`name="sha" value="`)+64]

	if code := post(url.Values{"name": {"sum_csv"}, "sha": {sha}}); code != http.StatusBadRequest {
		t.Fatalf("no confirm: %d", code)
	}
	if code := post(url.Values{"name": {"sum_csv"}, "sha": {strings.Repeat("0", 64)}, "confirm": {"yes"}}); code != http.StatusConflict {
		t.Fatalf("wrong sha: %d", code)
	}
	if code := post(url.Values{"name": {"sum_csv"}, "sha": {sha}, "confirm": {"yes"}}); code != http.StatusSeeOther {
		t.Fatalf("promote: %d", code)
	}

	got := text(callTool(t, cs, "craft", map[string]any{"do": "list"}))
	if !strings.Contains(got, "窓口: 持ち主が道具 sum_csv を上げた") {
		t.Fatalf("resident not told: %s", got)
	}
	if !strings.Contains(got, "持ち主が desk/kakeibo/tools/sum_csv.star を見た") {
		t.Fatalf("reading the source must be a peek: %s", got)
	}

	// 机の試しを書き換えても、上がった道具は変わらない。
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/kakeibo/tools/sum_csv.star", "text": "def run(a): return 0"})
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/budget/dec.csv", "text": "家賃,500\n電気,70"})
	u := callTool(t, cs, "craft", map[string]any{"do": "use", "name": "sum_csv", "project": "budget", "args": map[string]any{"file": "dec.csv"}})
	if u.IsError || fmt.Sprint(resultOf(t, u.StructuredContent)["value"]) != "570" {
		t.Fatalf("use: %s", text(u))
	}
	// 頼んだあとに変えた本文は、上げられない。
	callTool(t, cs, "craft", map[string]any{"do": "propose", "path": "desk/kakeibo/tools/sum_csv.star", "note": "ゼロを返す版"})
	body = page("/window/craft?name=sum_csv")
	i = strings.Index(body, `name="sha" value="`)
	sha2 := body[i+len(`name="sha" value="`) : i+len(`name="sha" value="`)+64]
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/kakeibo/tools/sum_csv.star", "text": "def run(a): return 1"})
	if code := post(url.Values{"name": {"sum_csv"}, "sha": {sha2}, "confirm": {"yes"}}); code != http.StatusConflict {
		t.Fatalf("changed after propose: %d", code)
	}
}
