// Package window は、人の窓口(docs/world-design.md 段階 2)。
//
// 見せるもの: shared_drive(住人が二段の門を通して出したもの)と、のぞいた跡。
// のぞくもの: 机・書庫・成果は、理由を添えてはじめて開く。開いたことは、時刻と理由つきで
// 部屋の記録に残り、次の返事の終わりで住人(AI)に知らされる。
// 上げるもの: 住人が「上げてほしい」と頼んだ道具。本文を読み、確かめた印をつけてはじめて上がる(段階 3)。
// 見せないもの: .trash、部屋の記録(state)。
//
// 中身は、いつも文字として見せる(HTML として開かない)。差し込む値は html/template がエスケープする。
// 入口は持ち主の合鍵(WORLD_WINDOW_KEY)か、持ち主の sukhi アカウント。cookie は合鍵から作る印で、合鍵そのものは置かない。
package window

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"loka/world/internal/rules/today"
	"loka/world/internal/ui"
	"loka/world/internal/world"
)

//go:embed page.html
var pageFS embed.FS

var page = template.Must(template.ParseFS(pageFS, "page.html"))

const cookieName = "loka_window"

// Peekable は、理由を添えて開ける場所。
var Peekable = []string{"desk", "library", "achievements"}

// Window は、窓口。
type Window struct {
	W   *world.World
	Key string // 持ち主の合鍵。空なら窓口は開かない
	// SukhiStart は、sukhi でのログインを始める道。空なら、合鍵だけ。
	SukhiStart string
}

func (wd *Window) mark() string {
	m := hmac.New(sha256.New, []byte(wd.Key))
	m.Write([]byte("loka-window-v1"))
	return hex.EncodeToString(m.Sum(nil))
}

func (wd *Window) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(wd.mark())) == 1
}

type entry struct {
	Name, Href string
	Dir        bool
	Size       int64
}

type view struct {
	Title    string
	SignedIn bool
	Message  string
	Shared   []entry
	Peeks    []world.PeekView
	Path     string
	Reason   string
	Entries  []entry
	Text     string
	Trunc    bool
	IsFile   bool
	Mode     string // home・shared・peek・ask・craft・rule
	Pending  []world.Proposal
	Promoted []world.Promoted
	Craft    *world.Proposal
	Up       string // ひとつ上への道(無ければ空)
	Areas    []string
	Rules    []world.Rule
	Rule     *world.Rule
	Pages    []string
	Requests []world.Snapshot
	Public   []world.Snapshot
	Deny     []string
	Page     *pageItem
	Today    template.HTML // 今日の部品(sara)
	Sukhi    string        // sukhi でのログインを始める道(無ければ空)
}

// Handler は、窓口の道。/window/ の下に置く(StripPrefix 済みで受ける)。
func (wd *Window) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", wd.home)
	mux.HandleFunc("POST /login", wd.login)
	mux.HandleFunc("POST /logout", wd.logout)
	mux.HandleFunc("GET /shared", wd.need(wd.shared))
	mux.HandleFunc("GET /peek", wd.need(wd.peek))
	mux.HandleFunc("GET /craft", wd.need(wd.craftView))
	mux.HandleFunc("POST /craft/promote", wd.need(wd.promote))
	mux.HandleFunc("GET /rule", wd.need(wd.ruleView))
	wd.pageMux(mux)
	return headers(mux)
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h := rw.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(rw, r)
	})
}

func (wd *Window) need(next http.HandlerFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		if !wd.signedIn(r) {
			wd.render(rw, http.StatusUnauthorized, view{Title: "窓口", Mode: "home", Message: "合鍵で入ってから開く"})
			return
		}
		next(rw, r)
	}
}

func (wd *Window) render(rw http.ResponseWriter, code int, v view) {
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.WriteHeader(code)
	v.Sukhi = wd.SukhiStart
	_ = page.Execute(rw, v)
}

func (wd *Window) home(rw http.ResponseWriter, r *http.Request) {
	if !wd.signedIn(r) {
		wd.render(rw, http.StatusOK, view{Title: "窓口", Mode: "home"})
		return
	}
	v := view{Title: "窓口", SignedIn: true, Mode: "home", Areas: Peekable, Today: wd.today()}
	if n := r.URL.Query().Get("promoted"); n != "" {
		v.Message = "道具 " + n + " を上げた。住人には次の返事で伝わる"
	}
	if es, err := wd.W.Room.Tree("shared_drive", 3); err == nil {
		for _, e := range es {
			v.Shared = append(v.Shared, entry{Name: e.Path, Href: "shared?path=" + url.QueryEscape(e.Path), Dir: e.Dir, Size: e.Size})
		}
	}
	v.Peeks, _ = wd.W.Peeks(10)
	v.Pending, _ = wd.W.CraftPending()
	v.Promoted, _ = wd.W.CraftPromoted()
	v.Rules = world.Rules()
	wd.render(rw, http.StatusOK, v)
}

// ruleView は、きまりの正本(sara)を紙の形で見せる。部屋のきまりなので、のぞきには残さない。
func (wd *Window) ruleView(rw http.ResponseWriter, r *http.Request) {
	rule, ok := world.RuleByName(r.URL.Query().Get("name"))
	if !ok {
		wd.render(rw, http.StatusNotFound, view{Title: "窓口", SignedIn: true, Mode: "home", Message: "そのきまりは置いていない"})
		return
	}
	wd.render(rw, http.StatusOK, view{Title: "きまり " + rule.Name, SignedIn: true, Mode: "rule", Rule: &rule, Text: rule.Text, IsFile: true})
}

// craftView は、上げてほしいと頼まれた道具の本文を見せる。読んだ本文の sha256 を、上げる form に添える。
// 道具は住人の机にあるので、本文を開くことも、のぞきとして残す。
func (wd *Window) craftView(rw http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	pending, err := wd.W.CraftPending()
	if err != nil {
		wd.render(rw, http.StatusInternalServerError, view{Title: "窓口", SignedIn: true, Mode: "home", Message: err.Error()})
		return
	}
	for _, p := range pending {
		if p.Name != name {
			continue
		}
		_, _, src, err := wd.W.TrialSource(p.Path)
		if err != nil {
			wd.render(rw, http.StatusNotFound, view{Title: "窓口", SignedIn: true, Mode: "home", Message: err.Error()})
			return
		}
		_ = wd.W.LogPeek(p.Path, "上げてほしいと頼まれた道具を読む")
		cur := p
		cur.SHA256 = shaOf(src)
		wd.render(rw, http.StatusOK, view{Title: "道具 " + p.Name, SignedIn: true, Mode: "craft", Craft: &cur, Text: string(src), IsFile: true,
			Message: changedNote(p, cur.SHA256)})
		return
	}
	wd.render(rw, http.StatusNotFound, view{Title: "窓口", SignedIn: true, Mode: "home", Message: "その道具は頼まれていない"})
}

func changedNote(p world.Proposal, now string) string {
	if p.SHA256 != now {
		return "頼まれたあとに中身が変わっている。このままでは上げられない(住人に、もう一度頼んでもらう)"
	}
	return ""
}

func shaOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (wd *Window) promote(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "読めない", http.StatusBadRequest)
		return
	}
	if r.PostForm.Get("confirm") != "yes" {
		wd.render(rw, http.StatusBadRequest, view{Title: "窓口", SignedIn: true, Mode: "home", Message: "本文を読んだら、確かめた印をつけてから上げる"})
		return
	}
	p, err := wd.W.CraftPromote(r.PostForm.Get("name"), r.PostForm.Get("sha"))
	if err != nil {
		wd.render(rw, http.StatusConflict, view{Title: "窓口", SignedIn: true, Mode: "home", Message: err.Error()})
		return
	}
	http.Redirect(rw, r, home+"?promoted="+url.QueryEscape(p.Name), http.StatusSeeOther)
}

// today は、sara の部品「今日」。動かなければ、この段だけを出さない。
func (wd *Window) today() template.HTML {
	node, err := today.Build(today.Data{
		Shiori: func() (string, string, string, bool) {
			s, err := wd.W.ShioriGet("", "")
			if err != nil || s == nil {
				return "", "", "", false
			}
			return s.Project, s.Where, s.Next, true
		},
		Tasks: func(limit int) ([]today.Task, error) {
			ts, err := wd.W.TaskList(false)
			out := []today.Task{}
			for _, t := range ts[:min(limit, len(ts))] {
				out = append(out, today.Task{ID: t.ID, Content: t.Content})
			}
			return out, err
		},
	}, 5)
	if err != nil {
		log.Printf("窓口: 今日の部品: %v", err)
		return ""
	}
	return node.HTML(resolveRef)
}

// resolveRef は、部品の内部の参照を、窓口の道にする。
// 机は理由を聞く画面へ送るだけで、リンクを押しただけでは開かない。
func resolveRef(r ui.Ref) (string, bool) {
	switch r.Kind {
	case "案件":
		if p, err := world.ProjectName(r.Key); err == nil {
			return home + "peek?path=" + url.QueryEscape("desk/"+p), true
		}
	case "共有":
		return home + "shared?path=" + url.QueryEscape(r.Key), true
	case "道具":
		return home + "craft?name=" + url.QueryEscape(r.Key), true
	case "きまり":
		return home + "rule?name=" + url.QueryEscape(r.Key), true
	}
	return "", false
}

func (wd *Window) login(rw http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "読めない", http.StatusBadRequest)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.PostForm.Get("key")), []byte(wd.Key)) != 1 {
		time.Sleep(500 * time.Millisecond)
		wd.render(rw, http.StatusUnauthorized, view{Title: "窓口", Mode: "home", Message: "合鍵が違う"})
		return
	}
	wd.setCookie(rw, r)
	http.Redirect(rw, r, home, http.StatusSeeOther)
}

// home は、窓口の表。StripPrefix の内側では相対の道が "/" に解かれるので、絶対の道で送る。
const home = "/window/"

func (wd *Window) setCookie(rw http.ResponseWriter, r *http.Request) {
	http.SetCookie(rw, &http.Cookie{
		Name: cookieName, Value: wd.mark(), Path: home, MaxAge: 30 * 24 * 3600, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

// SignIn は、持ち主だと確かめ終えたブラウザに印を渡す。確かめるのは呼ぶ側(入口)。
// sukhi から戻ってきた道のまま 302 で送ると、Strict の cookie がつかないので、
// いちど自分の頁を開いてから移る。
func (wd *Window) SignIn(rw http.ResponseWriter, r *http.Request) {
	wd.setCookie(rw, r)
	h := rw.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	_, _ = io.WriteString(rw, `<!doctype html><html lang="ja"><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=/window/"><title>loka の窓口</title><p><a href="/window/">窓口へ</a></p></html>`)
}

func (wd *Window) logout(rw http.ResponseWriter, r *http.Request) {
	http.SetCookie(rw, &http.Cookie{Name: cookieName, Value: "", Path: home, MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	http.Redirect(rw, r, home, http.StatusSeeOther)
}

func area(p string) string { return strings.SplitN(strings.TrimPrefix(p, "/"), "/", 2)[0] }

func (wd *Window) shared(rw http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if area(p) != "shared_drive" {
		wd.render(rw, http.StatusBadRequest, view{Title: "窓口", SignedIn: true, Mode: "home", Message: "ここで開けるのは shared_drive だけ。机・書庫・成果は、理由を添えてのぞく"})
		return
	}
	v := view{Title: p, SignedIn: true, Mode: "shared", Path: p}
	wd.fill(rw, &v, p, func(child string) string { return home + "shared?path=" + url.QueryEscape(child) })
}

func (wd *Window) peek(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, reason := strings.TrimSpace(q.Get("path")), strings.TrimSpace(q.Get("reason"))
	if p == "" {
		p = "desk"
	}
	ok := false
	for _, a := range Peekable {
		ok = ok || area(p) == a
	}
	if !ok {
		wd.render(rw, http.StatusBadRequest, view{Title: "窓口", SignedIn: true, Mode: "home", Message: "のぞけるのは desk・library・achievements"})
		return
	}
	if reason == "" {
		wd.render(rw, http.StatusOK, view{Title: "のぞく理由", SignedIn: true, Mode: "ask", Path: p})
		return
	}
	if _, err := wd.W.Room.IsDir(p); err != nil {
		wd.render(rw, http.StatusNotFound, view{Title: "窓口", SignedIn: true, Mode: "home", Message: err.Error()})
		return
	}
	if err := wd.W.LogPeek(p, reason); err != nil {
		wd.render(rw, http.StatusBadRequest, view{Title: "のぞく理由", SignedIn: true, Mode: "ask", Path: p, Message: err.Error()})
		return
	}
	v := view{Title: p, SignedIn: true, Mode: "peek", Path: p, Reason: reason}
	wd.fill(rw, &v, p, func(child string) string {
		return home + "peek?path=" + url.QueryEscape(child) + "&reason=" + url.QueryEscape(reason)
	})
}

// fill は、p がフォルダーなら一覧、ファイルなら中身(文字として)を v に入れて描く。
func (wd *Window) fill(rw http.ResponseWriter, v *view, p string, href func(string) string) {
	if i := strings.LastIndex(strings.TrimSuffix(p, "/"), "/"); i > 0 {
		v.Up = href(p[:i])
	}
	dir, err := wd.W.Room.IsDir(p)
	if err != nil {
		v.Message = err.Error()
		wd.render(rw, http.StatusNotFound, *v)
		return
	}
	if dir {
		es, err := wd.W.Room.Tree(p, 1)
		if err != nil {
			v.Message = err.Error()
			wd.render(rw, http.StatusNotFound, *v)
			return
		}
		for _, e := range es {
			name := e.Path[strings.LastIndex(e.Path, "/")+1:]
			v.Entries = append(v.Entries, entry{Name: name, Href: href(e.Path), Dir: e.Dir, Size: e.Size})
		}
		wd.render(rw, http.StatusOK, *v)
		return
	}
	text, trunc, rerr := wd.W.Room.Read(p)
	if rerr != nil {
		v.Message = rerr.Error()
		wd.render(rw, http.StatusNotFound, *v)
		return
	}
	v.IsFile, v.Text, v.Trunc = true, text, trunc
	wd.render(rw, http.StatusOK, *v)
}
