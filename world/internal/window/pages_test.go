package window

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"loka/world/internal/clock"
	"loka/world/internal/world"
)

func TestPageScreens(t *testing.T) {
	w, err := world.Open(t.TempDir(), clock.System{}, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	wd := &Window{W: w, Key: "k"}
	h := http.StripPrefix("/window", wd.Handler())
	do := func(method, path string, form url.Values, signed bool) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if signed {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: wd.mark()})
		}
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		return rw.Code, rw.Body.String()
	}
	if _, err := w.Room.Write("desk/p/pages/a.star", "載せる = []\ndef page(data):\n    return 本文('内部の字')\n", time.Now()); err != nil {
		t.Fatal(err)
	}
	s, err := w.PageRequest(world.Snapshot{Key: "p/a", Title: "題", HTML: "<p>写し</p>", Text: []string{"写し"}})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/window/pages": "公開の承認待ち", "/window/pages/view?name=p/a": "内部の字", "/window/pages/review?name=p/a": "写し",
	} {
		if code, body := do("GET", path, nil, true); code != 200 || !strings.Contains(body, want) || !strings.Contains(body, "</html>") {
			t.Errorf("%s: %d %s", path, code, body)
		}
		if code, body := do("GET", path, nil, false); code != 401 || strings.Contains(body, want) {
			t.Errorf("%s は合鍵なしで開けない: %d", path, code)
		}
	}
	form := url.Values{"name": {"p/a"}, "sha": {s.SHA256}, "confirm": {"yes"}}
	if code, _ := do("POST", "/window/pages/approve", form, false); code != 401 {
		t.Fatalf("合鍵なしで承認できない: %d", code)
	}
	if code, body := do("POST", "/window/pages/approve", form, true); code != 303 {
		t.Fatalf("%d %s", code, body)
	}
	if _, body := do("GET", "/window/pages", nil, true); !strings.Contains(body, `href="/p/p/a"`) || !strings.Contains(body, "</html>") {
		t.Fatal(body)
	}
}
