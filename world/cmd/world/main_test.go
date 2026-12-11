package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"loka/world/internal/clock"
	"loka/world/internal/gate"
	"loka/world/internal/sukhi"
	"loka/world/internal/world"
)

// okChecker は、何でも通す検査(テスト用)。
type okChecker struct{ texts []string }

func (c *okChecker) Check(_ context.Context, _ string, text string) gate.Verdict {
	c.texts = append(c.texts, text)
	return gate.Verdict{Answered: true}
}

func session(t *testing.T) *mcp.ClientSession {
	cs, _ := sessionWith(t, &okChecker{}, &sukhi.Client{})
	return cs
}

func sessionWith(t *testing.T, checker gate.Checker, sc *sukhi.Client) (*mcp.ClientSession, *rig) {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Seoul")
	dir := t.TempDir()
	fc := &clock.Fixed{T: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)}
	w, err := world.Open(dir, fc, loc)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gate.Open(dir+"/state/pending", fc, checker, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{World: w, Gate: g, Sukhi: sc}
	s := mcp.NewServer(&mcp.Implementation{Name: "loka-world", Version: "test"}, &mcp.ServerOptions{Instructions: instructions})
	register(s, r)
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, r
}

func text(r *mcp.CallToolResult) string { return r.Content[0].(*mcp.TextContent).Text }

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return r
}

func TestThirteenToolsWithStrictSchemas(t *testing.T) {
	cs := session(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 13 {
		t.Fatalf("want 13 tools, got %d", len(res.Tools))
	}
	for _, tl := range res.Tools {
		if tl.Description == "" {
			t.Errorf("%s has no description", tl.Name)
		}
	}
}

func TestEveryReplyCarriesTimeFirstAndShioriLast(t *testing.T) {
	cs := session(t)
	r := callTool(t, cs, "shiori", map[string]any{"do": "set", "project": "kakeibo", "where": "11月の表を作った", "next": "12月の分を入れる"})
	if r.IsError {
		t.Fatal(text(r))
	}
	r = callTool(t, cs, "welcome", nil)
	got := text(r)
	if !strings.HasPrefix(got, "いま: 2026-12-11 17:00(金)Asia/Seoul・夕方") {
		t.Fatalf("head: %q", strings.SplitN(got, "\n", 2)[0])
	}
	lines := strings.Split(got, "\n")
	if !strings.Contains(lines[len(lines)-1], "次に… 12月の分を入れる") {
		t.Fatalf("last line: %q", lines[len(lines)-1])
	}
	sc, ok := r.StructuredContent.(map[string]any)
	if !ok || sc["world_context"] == nil {
		t.Fatalf("structured: %#v", r.StructuredContent)
	}
}

func TestRefusalNamesNextMove(t *testing.T) {
	cs := session(t)
	r := callTool(t, cs, "task", map[string]any{"do": "done", "id": "t9"})
	if !r.IsError || !strings.Contains(text(r), "task の list で id を見る") {
		t.Fatalf("%v %q", r.IsError, text(r))
	}
	r = callTool(t, cs, "note", map[string]any{"do": "add", "text": "x", "sure": "確か"})
	if !r.IsError || !strings.Contains(text(r), "source") {
		t.Fatalf("%q", text(r))
	}
}

func TestBearer(t *testing.T) {
	h := bearer("secret", http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(204) }))
	for _, c := range []struct {
		auth string
		want int
	}{{"", 401}, {"Bearer nope", 401}, {"Bearer secret", 204}} {
		req := httptest.NewRequest("POST", "/mcp", nil)
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%q: got %d want %d", c.auth, rec.Code, c.want)
		}
	}
}
