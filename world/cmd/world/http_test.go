package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// claude.ai は、セッションを引き継がずに道具を呼ぶことがある。
func TestToolsCallWithoutSession(t *testing.T) {
	s := mcp.NewServer(&mcp.Implementation{Name: "loka-world", Version: "test"}, nil)
	s.AddTool(&mcp.Tool{Name: "ping", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil
		})
	srv := httptest.NewServer(newMCPHandler(s))
	defer srv.Close()
	for _, session := range []string{"", "stale"} {
		req, _ := http.NewRequest("POST", srv.URL, strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ping","arguments":{}}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.Contains(string(b), "pong") {
			t.Fatalf("session %q: %d %s", session, res.StatusCode, b)
		}
	}
}
