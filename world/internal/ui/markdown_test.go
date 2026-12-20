package ui

import (
	"strings"
	"testing"
)

func TestProseLeavesOnlyHTTPS(t *testing.T) {
	src := "# 題\n\n| a | b |\n|---|---|\n| `x<y` | [外](https://example.org) |\n\n" +
		"[中](desk/a.md) [悪](javascript:alert(1)) <http://example.org> ![絵](https://example.org/p.png) [![内の絵](x.png)](rel)\n\n" +
		"<script>alert(1)</script>\n\n<img src=x onerror=alert(1)> [r][1]\n\n[1]: data:text/html,x\n"
	got := string(Node{Kind: Prose, Text: src}.HTML(nil))
	for _, bad := range []string{"<script", "<img", "onerror", "javascript:", "desk/a.md", "data:", `href="http:`, `href="rel`} {
		if strings.Contains(got, bad) {
			t.Errorf("%q が残った: %s", bad, got)
		}
	}
	for _, want := range []string{"<h1>題</h1>", "<table>", "<code>x&lt;y</code>", `<a href="https://example.org" rel="noopener noreferrer">外</a>`, "中", "悪", "絵", "内の絵"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q が無い: %s", want, got)
		}
	}
	if !strings.Contains(PlainText("de*sk*/ &#x78;"), "desk/ x") {
		t.Error(PlainText("de*sk*/ &#x78;"))
	}
}
