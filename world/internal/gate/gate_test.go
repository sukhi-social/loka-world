package gate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"loka/world/internal/clock"
)

type fakeChecker struct {
	v     Verdict
	calls int
	texts []string
}

func (f *fakeChecker) Check(_ context.Context, _ string, text string) Verdict {
	f.calls++
	f.texts = append(f.texts, text)
	return f.v
}

func open(t *testing.T, c Checker) (*Gate, *clock.Fixed) {
	t.Helper()
	fc := &clock.Fixed{T: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	g, err := Open(t.TempDir(), fc, c, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	return g, fc
}

var post = Item{Tool: "sukhi_post", Args: map[string]any{"text": "こんにちは、世界。"}, Text: "こんにちは、世界。"}

func TestDraftThenAcceptOnce(t *testing.T) {
	g, _ := open(t, &fakeChecker{v: Verdict{Answered: true}})
	out, err := g.Draft(context.Background(), post)
	if err != nil || out.Status != "pending" {
		t.Fatalf("draft: %+v %v", out, err)
	}
	// node/outgoing.mjs と同じ hash(docs/port/hash-vectors.json の一つめ)。
	if out.Hash != "7bb1c25d17ce6df6969c0d82703110c7abbd2042f7431df1ad5f4bb7d02423ee" {
		t.Fatalf("hash = %s", out.Hash)
	}
	if err := g.Accept(post.Tool, post.Args, out.ID, out.Hash); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := g.Accept(post.Tool, post.Args, out.ID, out.Hash); err == nil || !strings.Contains(err.Error(), "もう使った") {
		t.Fatalf("second accept should fail: %v", err)
	}
}

func TestAcceptRefusesChangedArgs(t *testing.T) {
	g, _ := open(t, &fakeChecker{v: Verdict{Answered: true}})
	out, _ := g.Draft(context.Background(), post)
	err := g.Accept(post.Tool, map[string]any{"text": "こんにちは、世界!"}, out.ID, out.Hash)
	if err == nil || !strings.Contains(err.Error(), "下書きと違う") {
		t.Fatalf("changed args: %v", err)
	}
	// 違う引数で一度触れたら、その下書きはもう使えない。
	if err := g.Accept(post.Tool, post.Args, out.ID, out.Hash); err == nil {
		t.Fatal("draft should be spent")
	}
}

func TestAcceptRefusesExpired(t *testing.T) {
	g, fc := open(t, &fakeChecker{v: Verdict{Answered: true}})
	out, _ := g.Draft(context.Background(), post)
	fc.Advance(PendingFor)
	if err := g.Accept(post.Tool, post.Args, out.ID, out.Hash); err == nil || !strings.Contains(err.Error(), "期限") {
		t.Fatalf("expired: %v", err)
	}
}

func TestSecretsHeldBeforeChecker(t *testing.T) {
	fc := &fakeChecker{v: Verdict{Answered: true}}
	g, _ := open(t, fc)
	it := Item{Tool: "share", Args: map[string]any{"path": "desk/a.md"}, Scan: []string{"api_key = abcdefghijklmnop"}}
	out, _ := g.Draft(context.Background(), it)
	if out.Status != "held" || !strings.Contains(out.Reason, "鍵らしい代入") {
		t.Fatalf("secret: %+v", out)
	}
	if fc.calls != 0 {
		t.Fatal("secret must not reach the checker")
	}
}

func TestOwnSecretHeld(t *testing.T) {
	fc := &clock.Fixed{T: time.Now()}
	g, _ := Open(t.TempDir(), fc, nil, func(k string) string {
		if k == "SUKHI_TOKEN" {
			return "zzzzzzzzzzzzzzzz"
		}
		return ""
	})
	out, _ := g.Draft(context.Background(), Item{Tool: "share", Args: map[string]any{}, Scan: []string{"x zzzzzzzzzzzzzzzz y"}})
	if out.Status != "held" || !strings.Contains(out.Reason, "SUKHI_TOKEN") {
		t.Fatalf("own secret: %+v", out)
	}
}

func TestNoCheckerHoldsText(t *testing.T) {
	g, _ := open(t, nil)
	out, _ := g.Draft(context.Background(), post)
	if out.Status != "held" || !strings.Contains(out.Reason, "検査できないものは出さない") {
		t.Fatalf("no checker: %+v", out)
	}
	// 本文の無いもの(ファイルの移し)は、鍵の形を見たうえで通す。
	out, _ = g.Draft(context.Background(), Item{Tool: "share", Args: map[string]any{"path": "desk/a.md"}, Scan: []string{"ふつうの中身"}})
	if out.Status != "pending" {
		t.Fatalf("no text: %+v", out)
	}
}

func TestCheckerHolds(t *testing.T) {
	g, _ := open(t, &fakeChecker{v: Verdict{Answered: true, Held: true, Why: []string{"相手を傷つけそう(harsh = 0.8)"}}})
	out, _ := g.Draft(context.Background(), post)
	if out.Status != "held" || !strings.Contains(out.Reason, "harsh") {
		t.Fatalf("held: %+v", out)
	}
}

func TestJevJudge(t *testing.T) {
	answers := map[string]any{
		"reveals_private": map[string]any{"type": "noul", "noul": 0.1},
		"reveals_secret":  map[string]any{"type": "noul", "noul": 0.0},
		"harsh":           map[string]any{"type": "noul", "noul": 0.7},
		"audience_fit":    map[string]any{"type": "choice", "choice": "public", "confidence": 0.9},
	}
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&gotBody)
		json.NewEncoder(w).Encode(map[string]any{"answers": answers, "model": "jev-test"})
	}))
	defer srv.Close()
	v := Jev{Key: "k", URL: srv.URL}.Check(context.Background(), "sukhi_post", "本文")
	if !v.Answered || !v.Held || v.Model != "jev-test" {
		t.Fatalf("verdict: %+v", v)
	}
	if gotAuth != "Bearer k" {
		t.Fatalf("auth = %q", gotAuth)
	}
	state, _ := gotBody["state"].(map[string]any)
	if state["text"] != "本文" {
		t.Fatalf("state = %v", gotBody["state"])
	}

	if v := (Jev{}).Check(context.Background(), "sukhi_post", "x"); v.Answered {
		t.Fatal("no key must not answer")
	}
	delete(answers, "harsh")
	if v := (Jev{Key: "k", URL: srv.URL}).Check(context.Background(), "sukhi_post", "x"); v.Answered {
		t.Fatal("missing answer must count as unanswered")
	}
}
