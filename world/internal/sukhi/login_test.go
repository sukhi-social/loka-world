package sukhi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestLoginRegistersOnceAndVerifies(t *testing.T) {
	var apps, revoked atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		apps.Add(1)
		r.ParseForm()
		if r.PostForm.Get("scopes") != "read" {
			t.Errorf("読むだけで登録する: %v", r.PostForm)
		}
		json.NewEncoder(w).Encode(map[string]string{"client_id": "cid", "client_secret": "sec"})
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.PostForm.Get("code") != "good" || r.PostForm.Get("client_secret") != "sec" {
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "sukhi-tok"})
	})
	mux.HandleFunc("/oauth/revoke", func(w http.ResponseWriter, r *http.Request) { revoked.Add(1) })
	mux.HandleFunc("/api/v1/accounts/verify_credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sukhi-tok" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"acct": "@kuro43_"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "sukhi_app.json")
	l := &Login{Base: srv.URL, AppFile: file}
	cb := "https://loka.example/oauth/sukhi/callback"
	u, err := l.AuthorizeURL(context.Background(), "st", cb)
	if err != nil {
		t.Fatal(err)
	}
	pu, _ := url.Parse(u)
	if pu.Query().Get("client_id") != "cid" || pu.Query().Get("state") != "st" || pu.Query().Get("scope") != "read" {
		t.Fatalf("authorize url: %s", u)
	}
	acct, err := l.Account(context.Background(), "good", cb)
	if err != nil || acct != "kuro43_" {
		t.Fatalf("account: %q %v", acct, err)
	}
	if revoked.Load() != 1 {
		t.Fatal("確かめたら、sukhi の鍵は返す")
	}
	if _, err := l.Account(context.Background(), "bad", cb); err == nil {
		t.Fatal("ちがう code は断る")
	}
	// 登録は残り、次に開いたときも使う
	l2 := &Login{Base: srv.URL, AppFile: file}
	if _, err := l2.AuthorizeURL(context.Background(), "st", cb); err != nil {
		t.Fatal(err)
	}
	if apps.Load() != 1 {
		t.Fatalf("登録は一度だけ: %d", apps.Load())
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
		t.Fatalf("登録のファイルは 0600: %v", fi.Mode())
	}
}
