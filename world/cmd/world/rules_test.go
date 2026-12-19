package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"loka/world/internal/sukhi"
	"loka/world/internal/window"
)

func TestWindowShowsTheRuleOnPaper(t *testing.T) {
	_, r := sessionWith(t, &okChecker{}, &sukhi.Client{})
	srv := httptest.NewServer(http.StripPrefix("/window", (&window.Window{W: r.World, Key: "owner-key"}).Handler()))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	get := func(path string, cookie *http.Cookie) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	if code, _ := get("/window/rule?name=portion", nil); code != http.StatusUnauthorized {
		t.Fatalf("合鍵なしで開いた: %d", code)
	}
	res, _ := client.PostForm(srv.URL+"/window/login", url.Values{"key": {"owner-key"}})
	cookie := res.Cookies()[0]

	if _, home := get("/window/", cookie); !strings.Contains(home, `rule?name=portion`) {
		t.Fatal("窓口の表に、きまりが並んでいない")
	}
	code, body := get("/window/rule?name=portion", cookie)
	if code != 200 || !strings.Contains(body, "portion : [様子 =&gt; 手順*];") {
		t.Fatalf("正本が読めない: %d", code)
	}
	if code, _ := get("/window/rule?name=nope", cookie); code != http.StatusNotFound {
		t.Fatalf("無いきまり: %d", code)
	}
}
