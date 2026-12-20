package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fakeUpstream struct{ account string }

func (f fakeUpstream) AuthorizeURL(_ context.Context, state, redirect string) (string, error) {
	return "https://sukhi.example/oauth/authorize?" + url.Values{"state": {state}, "redirect_uri": {redirect}}.Encode(), nil
}
func (f fakeUpstream) Account(_ context.Context, code, _ string) (string, error) {
	return f.account, nil
}

type fakeMac struct{ got string }

func (m *fakeMac) MintCode(ch string, h float64, acct string) (string, error) {
	m.got = acct
	return "maccode", nil
}

type rig struct {
	s     *Server
	srv   *httptest.Server
	now   time.Time
	httpc *http.Client
}

func newRig(t *testing.T, up Upstream, mac MacMinter) *rig {
	t.Helper()
	// 鍵の期限は実際の時計と比べられる(SDK の中)ので、固定の日付にしない。
	r := &rig{now: time.Now().UTC()}
	mux := http.NewServeMux()
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	s, err := Open(t.TempDir(), Config{Issuer: r.srv.URL, Passphrase: "しろいねこ", StaticToken: "old-key",
		Owner: "kuro43_", Upstream: up, Mac: mac, Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatal(err)
	}
	r.s = s
	s.Mount(mux, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("部屋の中")) }))
	r.httpc = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return r
}

func pkce() (verifier, challenge string) {
	verifier = strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (r *rig) register(t *testing.T) string {
	t.Helper()
	res, err := http.Post(r.srv.URL+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"Claude","redirect_uris":["https://claude.ai/api/mcp/auth_callback"]}`))
	if err != nil || res.StatusCode != 201 {
		t.Fatalf("register: %v %v", res.StatusCode, err)
	}
	var c struct {
		ID string `json:"client_id"`
	}
	json.NewDecoder(res.Body).Decode(&c)
	return c.ID
}

func (r *rig) authorizeQuery(client, challenge string) url.Values {
	return url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {"https://claude.ai/api/mcp/auth_callback"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"xyz"}, "scope": {"world offline_access"},
		"resource": {r.srv.URL + "/mcp"}}
}

var reqRe = func(body string) string {
	i := strings.Index(body, `name="req" value="`)
	if i < 0 {
		return ""
	}
	rest := body[i+len(`name="req" value="`):]
	return rest[:strings.Index(rest, `"`)]
}

func (r *rig) token(t *testing.T, form url.Values) (int, map[string]any) {
	t.Helper()
	res, err := http.PostForm(r.srv.URL+"/oauth/token", form)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func (r *rig) mcp(token string) int {
	req, _ := http.NewRequest("POST", r.srv.URL+"/mcp", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0
	}
	return res.StatusCode
}

func TestPassphraseFlowWithPKCEAndRefreshRotation(t *testing.T) {
	r := newRig(t, nil, nil)
	if r.mcp("") != 401 {
		t.Fatal("鍵なしは 401")
	}
	if r.mcp("old-key") != 200 {
		t.Fatal("前からの合鍵は通る")
	}
	client := r.register(t)
	verifier, challenge := pkce()

	res, err := r.httpc.Get(r.srv.URL + "/oauth/authorize?" + r.authorizeQuery(client, challenge).Encode())
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("authorize: %v", err)
	}
	b, _ := io.ReadAll(res.Body)
	req := reqRe(string(b))
	if req == "" || !strings.Contains(string(b), "Claude") {
		t.Fatalf("同意の画面: %s", b)
	}

	// 合言葉ちがい
	res, _ = r.httpc.PostForm(r.srv.URL+"/oauth/authorize", url.Values{"req": {req}, "passphrase": {"ちがう"}})
	if res.StatusCode != 401 {
		t.Fatalf("wrong passphrase: %d", res.StatusCode)
	}
	res, _ = r.httpc.PostForm(r.srv.URL+"/oauth/authorize", url.Values{"req": {req}, "passphrase": {"しろいねこ"}})
	if res.StatusCode != 302 {
		t.Fatalf("consent: %d", res.StatusCode)
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "xyz" || loc.Host != "claude.ai" {
		t.Fatalf("redirect: %s", loc)
	}

	// verifier がちがえば断る(そして code はもう使えない)
	st, m := r.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {client},
		"redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}, "code_verifier": {strings.Repeat("x", 50)}})
	if st != 400 || m["error"] != "invalid_grant" {
		t.Fatalf("bad verifier: %d %v", st, m)
	}
	st, _ = r.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {client}, "code_verifier": {verifier}})
	if st != 400 {
		t.Fatal("code は一回きり")
	}

	// もう一度、正しく
	res, _ = r.httpc.PostForm(r.srv.URL+"/oauth/authorize", url.Values{"req": {req}, "passphrase": {"しろいねこ"}})
	loc, _ = url.Parse(res.Header.Get("Location"))
	st, m = r.token(t, url.Values{"grant_type": {"authorization_code"}, "code": {loc.Query().Get("code")}, "client_id": {client},
		"redirect_uri": {"https://claude.ai/api/mcp/auth_callback"}, "code_verifier": {verifier}})
	if st != 200 {
		t.Fatalf("token: %d %v", st, m)
	}
	access, refresh := m["access_token"].(string), m["refresh_token"].(string)
	if r.mcp(access) != 200 {
		t.Fatal("鍵で /mcp に入れる")
	}

	// refresh は回る: 古いものは二度と使えない
	st, m = r.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {client}})
	if st != 200 || m["refresh_token"] == refresh {
		t.Fatalf("refresh: %d %v", st, m)
	}
	if st, _ := r.token(t, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {client}}); st != 400 {
		t.Fatal("古い refresh は使えない")
	}

	// 期限が来れば、鍵は通らない
	r.now = r.now.Add(AccessTTL + time.Hour)
	if r.mcp(access) != 401 {
		t.Fatal("期限切れの鍵は 401")
	}
}

func TestAuthorizeRefusals(t *testing.T) {
	r := newRig(t, nil, nil)
	client := r.register(t)
	_, challenge := pkce()

	// PKCE が無ければ、クライアントへ誤りを戻す
	q := r.authorizeQuery(client, challenge)
	q.Del("code_challenge")
	res, _ := r.httpc.Get(r.srv.URL + "/oauth/authorize?" + q.Encode())
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 302 || loc.Query().Get("error") != "invalid_request" {
		t.Fatalf("no pkce: %d %s", res.StatusCode, loc)
	}
	q = r.authorizeQuery(client, challenge)
	q.Set("code_challenge_method", "plain")
	res, _ = r.httpc.Get(r.srv.URL + "/oauth/authorize?" + q.Encode())
	if loc, _ := url.Parse(res.Header.Get("Location")); loc.Query().Get("error") != "invalid_request" {
		t.Fatal("plain は断る")
	}

	// 知らない redirect_uri へは戻さない
	q = r.authorizeQuery(client, challenge)
	q.Set("redirect_uri", "https://evil.example/cb")
	res, _ = r.httpc.Get(r.srv.URL + "/oauth/authorize?" + q.Encode())
	if res.StatusCode != 400 || res.Header.Get("Location") != "" {
		t.Fatalf("unknown redirect: %d", res.StatusCode)
	}

	// 登録: http は手元だけ
	for _, bad := range []string{"http://example.com/cb", "javascript:alert(1)", "https:///x", "https://a.example/#x"} {
		if _, err := r.s.Register("x", []string{bad}); err == nil {
			t.Errorf("%s は断るはず", bad)
		}
	}
	if _, err := r.s.Register("x", []string{"http://127.0.0.1:33418/cb"}); err != nil {
		t.Errorf("手元の http は通る: %v", err)
	}

	// 合言葉を続けて間違えると、正しくても少し待つ
	for i := 0; i < maxWrongPerWindow; i++ {
		r.s.CheckPassphrase("ちがう")
	}
	if err := r.s.CheckPassphrase("しろいねこ"); err == nil {
		t.Fatal("続けて間違えたあとは断る")
	}
	r.now = r.now.Add(wrongWindow + time.Minute)
	if err := r.s.CheckPassphrase("しろいねこ"); err != nil {
		t.Fatalf("時間がたてば通る: %v", err)
	}
}

func TestSukhiSignIn(t *testing.T) {
	for _, tc := range []struct {
		account string
		want    int
	}{{"kuro43_", 302}, {"someone_else", 403}} {
		mac := &fakeMac{}
		r := newRig(t, fakeUpstream{account: tc.account}, mac)
		client := r.register(t)
		_, challenge := pkce()
		res, _ := r.httpc.Get(r.srv.URL + "/oauth/authorize?" + r.authorizeQuery(client, challenge).Encode())
		b, _ := io.ReadAll(res.Body)
		req := reqRe(string(b))
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/start?req=" + url.QueryEscape(req))
		up, _ := url.Parse(res.Header.Get("Location"))
		if up.Host != "sukhi.example" {
			t.Fatalf("sukhi へ送る: %s", up)
		}
		state := up.Query().Get("state")
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/callback?" + url.Values{"code": {"c"}, "state": {state}}.Encode())
		if res.StatusCode != tc.want {
			t.Fatalf("%s: %d", tc.account, res.StatusCode)
		}
		if tc.want == 302 {
			loc, _ := url.Parse(res.Header.Get("Location"))
			if loc.Host != "claude.ai" || loc.Query().Get("code") == "" {
				t.Fatalf("戻り: %s", loc)
			}
		}

		// Mac の扉: 持ち主だけ、hours は 12 まで
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/mac?" + url.Values{"port": {"40000"}, "challenge": {challenge}, "hours": {"13"}}.Encode())
		if res.StatusCode != 400 {
			t.Fatal("13 時間は断る")
		}
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/mac?" + url.Values{"port": {"40000"}, "challenge": {challenge}, "hours": {"2"}}.Encode())
		up, _ = url.Parse(res.Header.Get("Location"))
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/callback?" + url.Values{"code": {"c"}, "state": {up.Query().Get("state")}}.Encode())
		if tc.account == "kuro43_" {
			if res.StatusCode != 302 || res.Header.Get("Location") != "http://127.0.0.1:40000/callback?code=maccode" {
				t.Fatalf("mac: %d %s", res.StatusCode, res.Header.Get("Location"))
			}
		} else if res.StatusCode != 403 || mac.got != "" {
			t.Fatalf("持ち主でなければ扉は開かない: %d", res.StatusCode)
		}
	}
}

func TestForgedState(t *testing.T) {
	r := newRig(t, fakeUpstream{account: "kuro43_"}, &fakeMac{})
	forged := base64.RawURLEncoding.EncodeToString([]byte(`{"p":"mac","port":40000,"h":2,"e":"2030-01-01T00:00:00Z"}`)) + ".AAAA"
	res, _ := r.httpc.Get(r.srv.URL + "/oauth/sukhi/callback?" + url.Values{"code": {"c"}, "state": {forged}}.Encode())
	if res.StatusCode != 400 {
		t.Fatalf("署名のない state は断る: %d", res.StatusCode)
	}
}

func TestMetadata(t *testing.T) {
	r := newRig(t, nil, nil)
	for _, p := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		res, err := http.Get(r.srv.URL + p)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v", p, err)
		}
		var m map[string]any
		json.NewDecoder(res.Body).Decode(&m)
		if p == "/.well-known/oauth-authorization-server" && m["code_challenge_methods_supported"].([]any)[0] != "S256" {
			t.Fatalf("meta: %v", m)
		}
	}
	req, _ := http.NewRequest("POST", r.srv.URL+"/mcp", nil)
	res, _ := http.DefaultClient.Do(req)
	if !strings.Contains(res.Header.Get("WWW-Authenticate"), "resource_metadata") {
		t.Fatalf("401 に案内が要る: %v", res.Header)
	}
}

type fakeWindow struct{ signed int }

func (f *fakeWindow) SignIn(http.ResponseWriter, *http.Request) { f.signed++ }

func TestSukhiWindow(t *testing.T) {
	for _, tc := range []struct {
		account      string
		status, want int
	}{{"kuro43_", 200, 1}, {"someone_else", 403, 0}} {
		r := newRig(t, fakeUpstream{account: tc.account}, &fakeMac{})
		win := &fakeWindow{}
		r.s.cfg.Window = win
		res, _ := r.httpc.Get(r.srv.URL + WindowStartPath)
		up, _ := url.Parse(res.Header.Get("Location"))
		res, _ = r.httpc.Get(r.srv.URL + "/oauth/sukhi/callback?" + url.Values{"code": {"c"}, "state": {up.Query().Get("state")}}.Encode())
		if res.StatusCode != tc.status || win.signed != tc.want {
			t.Fatalf("%s: %d signed=%d", tc.account, res.StatusCode, win.signed)
		}
	}
}
