package window

import (
	"html/template"
	"net/http"
	"slices"
	"sort"

	"loka/world/internal/pages"
	"loka/world/internal/world"
)

const pagesHome = home + "pages"

type pageItem struct {
	world.Snapshot
	Body template.HTML
}

func (wd *Window) pageMux(mux *http.ServeMux) {
	mux.HandleFunc("GET /pages", wd.need(wd.pageList))
	mux.HandleFunc("GET /pages/view", wd.need(wd.pageView))
	mux.HandleFunc("GET /pages/review", wd.need(wd.pageReview))
	mux.HandleFunc("POST /pages/approve", wd.need(wd.pageApprove))
	mux.HandleFunc("POST /pages/withdraw", wd.need(wd.pageWithdraw))
	mux.HandleFunc("POST /pages/deny", wd.need(wd.pageDeny))
}

func (wd *Window) pageFail(rw http.ResponseWriter, code int, msg string) {
	wd.render(rw, code, view{Title: "窓口", SignedIn: true, Mode: "home", Message: msg})
}

func (wd *Window) pageList(rw http.ResponseWriter, r *http.Request) {
	v := view{Title: "頁", SignedIn: true, Mode: "pages"}
	var err error
	if v.Pages, err = (pages.FromWorld{W: wd.W}).List(); err != nil {
		v.Message = err.Error()
	}
	for _, x := range []struct {
		get func() (map[string]world.Snapshot, error)
		out *[]world.Snapshot
	}{{wd.W.PageRequests, &v.Requests}, {wd.W.PagesPublic, &v.Public}} {
		m, err := x.get()
		if err != nil {
			v.Message = err.Error()
		}
		for _, s := range m {
			*x.out = append(*x.out, s)
		}
		sort.Slice(*x.out, func(i, j int) bool { return (*x.out)[i].Key < (*x.out)[j].Key })
	}
	if v.Deny, err = wd.W.PageDeny(); err != nil {
		v.Message = err.Error()
	}
	wd.render(rw, http.StatusOK, v)
}

// pageView は、内部の頁。いまの中身で組みなおす。
func (wd *Window) pageView(rw http.ResponseWriter, r *http.Request) {
	room := pages.FromWorld{W: wd.W}
	key := r.URL.Query().Get("name")
	ext, src, err := room.Source(key)
	if err != nil {
		wd.pageFail(rw, http.StatusNotFound, err.Error())
		return
	}
	p, err := pages.Build(r.Context(), room, key, ext, src)
	if err != nil {
		wd.pageFail(rw, http.StatusOK, err.Error())
		return
	}
	wd.render(rw, http.StatusOK, view{Title: p.Title, SignedIn: true, Mode: "page", Page: &pageItem{
		Snapshot: world.Snapshot{Key: key, Title: p.Title, Sources: p.Sources}, Body: p.Node.HTML(resolveRef)}})
}

// pageReview は、公開の申請を、外に出る形のまま見せる。
func (wd *Window) pageReview(rw http.ResponseWriter, r *http.Request) {
	req, err := wd.W.PageRequests()
	s, ok := req[r.URL.Query().Get("name")]
	if err != nil || !ok {
		wd.pageFail(rw, http.StatusNotFound, "その申請は無い")
		return
	}
	wd.render(rw, http.StatusOK, view{Title: s.Title, SignedIn: true, Mode: "review",
		Page: &pageItem{Snapshot: s, Body: template.HTML(s.HTML)}})
}

func (wd *Window) pageApprove(rw http.ResponseWriter, r *http.Request) {
	key, sha := r.PostFormValue("name"), r.PostFormValue("sha")
	if r.PostFormValue("confirm") != "yes" {
		wd.pageFail(rw, http.StatusBadRequest, "中身を読んだ印をつけてから公開する")
		return
	}
	req, err := wd.W.PageRequests()
	deny, derr := wd.W.PageDeny()
	if err != nil || derr != nil {
		wd.pageFail(rw, http.StatusInternalServerError, "部屋の記録を読めない")
		return
	}
	if hit := pages.DeniedSnapshot(deny, req[key]); len(hit) > 0 {
		wd.pageFail(rw, http.StatusConflict, "「載せない」に引っかかる: "+slices.Compact(hit)[0])
		return
	}
	if err := wd.W.PageApprove(key, sha); err != nil {
		wd.pageFail(rw, http.StatusConflict, err.Error())
		return
	}
	http.Redirect(rw, r, pagesHome, http.StatusSeeOther)
}

func (wd *Window) pageWithdraw(rw http.ResponseWriter, r *http.Request) {
	if _, err := wd.W.PageWithdraw(r.PostFormValue("name")); err != nil {
		wd.pageFail(rw, http.StatusInternalServerError, err.Error())
		return
	}
	http.Redirect(rw, r, pagesHome, http.StatusSeeOther)
}

func (wd *Window) pageDeny(rw http.ResponseWriter, r *http.Request) {
	if err := wd.W.PageDenySet(r.PostFormValue("term"), r.PostFormValue("op") != "remove"); err != nil {
		wd.pageFail(rw, http.StatusBadRequest, err.Error())
		return
	}
	http.Redirect(rw, r, pagesHome, http.StatusSeeOther)
}
