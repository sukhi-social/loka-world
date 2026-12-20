package ui

import (
	"strings"
	"testing"
)

func TestOnlyHTTPSLeavesTheRoom(t *testing.T) {
	for _, u := range []string{"javascript:alert(1)", "http://example.org", "//example.org", "data:text/html,x", "https:///x"} {
		n := Node{Kind: Link, URL: u, Children: []Node{{Kind: Text, Text: "x"}}}
		if got := string(n.HTML(nil)); strings.Contains(got, "href") {
			t.Errorf("%s: %s", u, got)
		}
	}
	n := Node{Kind: Link, URL: `https://example.org/?q="<`, Children: []Node{{Kind: Text, Text: "x"}}}
	if got := string(n.HTML(nil)); !strings.Contains(got, `rel="noopener noreferrer"`) || strings.Contains(got, `"<`) {
		t.Error(got)
	}
}
