package main

import (
	_ "embed"
	"html/template"
	"net/http"
)

//go:embed guide.html
var guideHTML string

var guideTmpl = template.Must(template.New("guide").Parse(guideHTML))

// guide は、"/" の案内の頁。部屋の中身は何も出さない。
func guide(public string, window bool) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		h := rw.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		_ = guideTmpl.Execute(rw, struct {
			MCP    string
			Window bool
		}{public + "/mcp", window})
	})
}
