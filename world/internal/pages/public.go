package pages

import (
	"html/template"
	"net/http"

	"loka/world/internal/ui"
	"loka/world/internal/world"
)

var publicTmpl = template.Must(template.New("p").Parse(`<!doctype html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
  :root { color-scheme: light dark; --bg: #fbf6ee; --card: #fff; --ink: #4a3f37; --sub: #776a5b; --accent: #9a5b3f; --line: #eee3d5; }
  @media (prefers-color-scheme: dark) { :root { --bg: #1f1b18; --card: #2a2521; --ink: #e8ded2; --sub: #b5a797; --accent: #e0a080; --line: #3a332d; } }
  body { font: 16px/1.7 system-ui, sans-serif; max-width: 42rem; margin: 3rem auto; padding: 0 1rem 4rem; color: var(--ink); background: var(--bg); }
  h1 { font-weight: normal; font-size: 1.3rem; } h3 { font-size: 1rem; margin: 0; } a { color: var(--accent); }
  p { white-space: pre-wrap; word-break: break-word; }
  .col { display: flex; flex-direction: column; } .row { display: flex; flex-wrap: wrap; } .col p, .row p { margin: 0; }
  .gap-s { gap: .25rem; } .gap-m { gap: .75rem; } .gap-l { gap: 1.5rem; }
  .pad-s { padding: .25rem; } .pad-m { padding: .75rem; } .pad-l { padding: 1.5rem; }
  .card { background: var(--card); border: 1px solid var(--line); border-radius: 10px; padding: 1rem 1.2rem; }
  .muted { color: var(--sub); font-size: .88rem; }
  h2.title { font-weight: 600; font-size: 1.25rem; margin: 0; }
  hr { width: 100%; border: 0; border-top: 1px solid var(--line); margin: 0; }
  summary { cursor: pointer; color: var(--accent); } details[open] > summary { margin-bottom: .5rem; }
  div.prose { overflow-x: auto; } div.prose p, div.prose ul, div.prose ol, div.prose pre, div.prose table, div.prose blockquote { margin: .5rem 0; }
  div.prose h1, div.prose h2 { font-size: 1.1rem; margin: 1rem 0 .4rem; } div.prose h3, div.prose h4 { font-size: 1rem; margin: .8rem 0 .3rem; }
  div.prose table { border-collapse: collapse; } div.prose th, div.prose td { border: 1px solid var(--line); padding: .2rem .6rem; }
  div.prose pre { overflow-x: auto; padding: .6rem; border: 1px solid var(--line); border-radius: 6px; }
  div.prose blockquote { border-left: 3px solid var(--line); padding-left: .8rem; color: var(--sub); }
</style></head><body><h1>{{.Title}}</h1>{{.Body}}</body></html>`))

// PublicHandler は、GET /p/{project}/{name}。承認した写しだけを出す。
// 出す前に「載せない」をもう一度確かめるので、あとから足した語もすぐ効く。
func PublicHandler(w *world.World) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		key := r.PathValue("project") + "/" + r.PathValue("name")
		pub, err := w.PagesPublic()
		s, ok := pub[key]
		deny, derr := w.PageDeny()
		if err != nil || derr != nil || !ok || len(DeniedSnapshot(deny, s)) > 0 {
			http.NotFound(rw, r)
			return
		}
		h := rw.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		_ = publicTmpl.Execute(rw, struct {
			Title string
			Body  template.HTML // 申請のときに ui.Node から組んだもの
		}{s.Title, template.HTML(s.HTML)})
	})
}

// DeniedSnapshot は、写しが「載せない」に引っかかるか。
func DeniedSnapshot(deny []string, s world.Snapshot) []string {
	p := Page{Key: s.Key, Title: s.Title, Sources: s.Sources}
	for _, t := range s.Text {
		p.Node.Children = append(p.Node.Children, ui.Node{Text: t})
	}
	return Denied(deny, p)
}
