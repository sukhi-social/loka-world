package window

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLoginRedirectsToWindow(t *testing.T) {
	wd := &Window{Key: "k"}
	h := http.StripPrefix("/window", wd.Handler())
	for _, path := range []string{"/window/login", "/window/logout"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(url.Values{"key": {"k"}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rw := httptest.NewRecorder()
		h.ServeHTTP(rw, r)
		if got := rw.Header().Get("Location"); got != "/window/" {
			t.Errorf("%s: Location = %q", path, got)
		}
	}
}

func TestSignInSetsCookie(t *testing.T) {
	wd := &Window{Key: "k"}
	rw := httptest.NewRecorder()
	wd.SignIn(rw, httptest.NewRequest("GET", "/oauth/sukhi/callback", nil))
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range rw.Result().Cookies() {
		r.AddCookie(c)
	}
	if !wd.signedIn(r) {
		t.Fatal("印がつかない")
	}
}
