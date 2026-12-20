// Package auth は、部屋の入口(OAuth 2.1 の認可サーバーと、/mcp の合鍵の確かめ)。
//
// 前の部屋(node/oauth.mjs)と同じ道を引き継ぐ:
//
//	/.well-known/oauth-protected-resource(/mcp)  どこで鍵をもらうか
//	/.well-known/oauth-authorization-server       認可サーバーの案内
//	POST /oauth/register                          動的な登録(公開クライアント)
//	GET|POST /oauth/authorize                     同意(合言葉、または sukhi でログイン)
//	POST /oauth/token                             code と refresh を、鍵に替える
//	/oauth/sukhi/start・/oauth/sukhi/callback      sukhi でログイン
//	/oauth/sukhi/mac                              Mac の扉の入口(持ち主だけ)
//
// 前の部屋から変えたところ:
//   - PKCE(S256)は、いつも要る。challenge が無い呼びは断る
//   - 鍵は、そのものではなく sha256 だけを残す(ファイルが読まれても、鍵にはならない)
//   - 合言葉を続けて間違えると、しばらく受け付けない
//   - redirect_uri は https か、手元(127.0.0.1・localhost・[::1])の http だけ
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	CodeTTL    = 5 * time.Minute
	AccessTTL  = 90 * 24 * time.Hour
	RefreshTTL = 365 * 24 * time.Hour
	StateTTL   = 10 * time.Minute
	MaxClients = 200
	Scope      = "world offline_access"

	maxWrongPerWindow = 5
	wrongWindow       = 10 * time.Minute
)

// Upstream は、上流の身元確かめ(sukhi)。
type Upstream interface {
	// AuthorizeURL は、ブラウザを送る先。戻りは redirectURI に、code と state がつく。
	AuthorizeURL(ctx context.Context, state, redirectURI string) (string, error)
	// Account は、戻ってきた code を確かめて、アカウント名(acct、先頭の @ なし)を返す。
	Account(ctx context.Context, code, redirectURI string) (string, error)
}

// MacMinter は、Mac の扉の、一回きりの code を作る。
type MacMinter interface {
	MintCode(challenge string, hours float64, account string) (string, error)
}

// WindowSigner は、持ち主だと確かめたブラウザを、窓口に入れる。
type WindowSigner interface {
	SignIn(w http.ResponseWriter, r *http.Request)
}

// Config は、入口の設定。
type Config struct {
	Issuer      string   // 外から見えるこの部屋の URL(末尾の / なし)。例: https://loka.f3liz.casa
	Passphrase  string   // 合言葉。空なら、合言葉での同意は出さない
	StaticToken string   // WORLD_TOKEN(前からの合鍵)。空なら使わない
	Owner       string   // 持ち主の sukhi アカウント
	Allowed     []string // 入ってよい sukhi アカウント(空なら持ち主だけ)
	Upstream    Upstream // nil なら、sukhi でのログインは出さない
	Mac         MacMinter
	Window      WindowSigner // nil なら、窓口への sukhi ログインは出さない
	Now         func() time.Time
}

// Server は、入口。
type Server struct {
	cfg  Config
	dir  string
	key  []byte
	mu   sync.Mutex
	code map[string]codeRec
	// 合言葉を間違えた時刻(しばらく受け付けないため)
	wrong []time.Time
}

type codeRec struct {
	Client, Redirect, Challenge, Account, Scope, Resource string
	Expires                                               time.Time
}

// Client は、登録されたクライアント。
type Client struct {
	ID           string    `json:"client_id"`
	Name         string    `json:"client_name,omitempty"`
	RedirectURIs []string  `json:"redirect_uris"`
	Created      time.Time `json:"created"`
}

type tokenRec struct {
	Kind    string    `json:"kind"` // access | refresh
	Client  string    `json:"client"`
	Account string    `json:"account"`
	Scope   string    `json:"scope"`
	Expires time.Time `json:"expires"`
}

// Open は、dir(state/oauth)に登録と鍵を置く。署名の鍵が無ければ作る。
func Open(dir string, cfg Config) (*Server, error) {
	if cfg.Issuer == "" {
		return nil, errors.New("Issuer(外から見える URL)が要る")
	}
	cfg.Issuer = strings.TrimRight(cfg.Issuer, "/")
	if cfg.Owner == "" {
		return nil, errors.New("Owner(持ち主の sukhi アカウント)が要る")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, dir: dir, code: map[string]codeRec{}}
	kp := filepath.Join(dir, "key")
	key, err := os.ReadFile(kp)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(key) != 32) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(kp, key, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	s.key = key
	return s, nil
}

// Resource は、守る資源(/mcp)の URL。
func (s *Server) Resource() string { return s.cfg.Issuer + "/mcp" }

func (s *Server) now() time.Time { return s.cfg.Now() }

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// ── 小さな保存 ──────────────────────────────────────────────────────────

func (s *Server) read(name string, v any) error {
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (s *Server) write(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, name+".tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, name))
}

func (s *Server) clients() (map[string]Client, error) {
	m := map[string]Client{}
	return m, s.read("clients.json", &m)
}

func (s *Server) tokens() (map[string]tokenRec, error) {
	m := map[string]tokenRec{}
	return m, s.read("tokens.json", &m)
}

func (s *Server) saveTokens(m map[string]tokenRec) error {
	now := s.now()
	for k, t := range m {
		if !t.Expires.After(now) {
			delete(m, k)
		}
	}
	return s.write("tokens.json", m)
}

// ── 登録 ────────────────────────────────────────────────────────────────

var loopbackHosts = map[string]bool{"127.0.0.1": true, "localhost": true, "[::1]": true}

// validRedirect は、redirect_uri の形を確かめる。https か、手元の http だけ。
func validRedirect(u string) error {
	if len(u) > 500 || strings.Contains(u, "#") {
		return fmt.Errorf("redirect_uri が長すぎるか、# を含む: %q", u)
	}
	switch {
	case strings.HasPrefix(u, "https://"):
		if len(u) <= len("https://") || strings.HasPrefix(u[len("https://"):], "/") {
			return fmt.Errorf("redirect_uri にホストが無い: %q", u)
		}
		return nil
	case strings.HasPrefix(u, "http://"):
		host := strings.SplitN(strings.TrimPrefix(u, "http://"), "/", 2)[0]
		if i := strings.LastIndex(host, ":"); i > 0 && !strings.HasSuffix(host, "]") {
			host = host[:i]
		}
		if loopbackHosts[host] {
			return nil
		}
	}
	return fmt.Errorf("redirect_uri は https か、手元(127.0.0.1・localhost)の http だけ: %q", u)
}

// Register は、公開クライアントを登録する(RFC 7591)。
func (s *Server) Register(name string, redirects []string) (Client, error) {
	if len(redirects) == 0 || len(redirects) > 5 {
		return Client{}, errors.New("redirect_uris は 1〜5 個")
	}
	for _, r := range redirects {
		if err := validRedirect(r); err != nil {
			return Client{}, err
		}
	}
	if len([]rune(name)) > 100 {
		name = string([]rune(name)[:100])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cs, err := s.clients()
	if err != nil {
		return Client{}, err
	}
	// 登録が溢れたら、いちばん古いものから外す(鍵は残る。refresh のときに登録が無ければ断る)
	for len(cs) >= MaxClients {
		var oldest string
		for id, c := range cs {
			if oldest == "" || c.Created.Before(cs[oldest].Created) {
				oldest = id
			}
		}
		delete(cs, oldest)
	}
	c := Client{ID: "c_" + randomHex(16), Name: name, RedirectURIs: redirects, Created: s.now()}
	cs[c.ID] = c
	return c, s.write("clients.json", cs)
}

func (s *Server) client(id string) (Client, bool) {
	cs, err := s.clients()
	if err != nil {
		return Client{}, false
	}
	c, ok := cs[id]
	return c, ok
}

// ── 署名つきの小さな荷 ──────────────────────────────────────────────────

func (s *Server) sign(v any) string {
	b, _ := json.Marshal(v)
	p := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (s *Server) unsign(tok string, v any) error {
	p, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return errors.New("署名の形がちがう")
	}
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(p))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(want)) != 1 {
		return errors.New("署名が合わない")
	}
	b, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ── 認可の頼み ──────────────────────────────────────────────────────────

// AuthRequest は、/oauth/authorize に来た頼み(確かめたもの)。
type AuthRequest struct {
	Client    string    `json:"c"`
	Redirect  string    `json:"r"`
	Challenge string    `json:"ch"`
	State     string    `json:"s,omitempty"`
	Scope     string    `json:"sc"`
	Resource  string    `json:"rs,omitempty"`
	Expires   time.Time `json:"e"`
}

var challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// RedirectError は、クライアントへ戻して伝えてよい誤り。
type RedirectError struct {
	Redirect, State, Code, Desc string
}

func (e *RedirectError) Error() string { return e.Code + ": " + e.Desc }

// CheckAuthorize は、頼みを確かめる。client と redirect_uri が合わなければ、戻さずに断る
// (知らない先へ送らない)。それ以外の誤りは、*RedirectError で戻す先を添える。
func (s *Server) CheckAuthorize(q map[string]string) (AuthRequest, error) {
	c, ok := s.client(q["client_id"])
	if !ok {
		return AuthRequest{}, errors.New("知らない client_id。先に /oauth/register で登録する")
	}
	redirect := q["redirect_uri"]
	if redirect == "" && len(c.RedirectURIs) == 1 {
		redirect = c.RedirectURIs[0]
	}
	known := false
	for _, r := range c.RedirectURIs {
		if r == redirect {
			known = true
		}
	}
	if !known {
		return AuthRequest{}, errors.New("redirect_uri が登録とちがう")
	}
	bad := func(code, desc string) (AuthRequest, error) {
		return AuthRequest{}, &RedirectError{Redirect: redirect, State: q["state"], Code: code, Desc: desc}
	}
	if q["response_type"] != "code" {
		return bad("unsupported_response_type", "response_type は code だけ")
	}
	if q["code_challenge_method"] != "S256" || !challengeRe.MatchString(q["code_challenge"]) {
		return bad("invalid_request", "PKCE が要る(code_challenge と code_challenge_method=S256)")
	}
	if r := q["resource"]; r != "" && r != s.Resource() && r != s.cfg.Issuer && r != s.cfg.Issuer+"/" {
		return bad("invalid_target", "resource はこの部屋の /mcp だけ")
	}
	scope := Scope
	if sc := strings.TrimSpace(q["scope"]); sc != "" {
		for _, p := range strings.Fields(sc) {
			if p != "world" && p != "offline_access" {
				return bad("invalid_scope", "scope は world と offline_access だけ")
			}
		}
		scope = sc
	}
	return AuthRequest{Client: c.ID, Redirect: redirect, Challenge: q["code_challenge"], State: q["state"],
		Scope: scope, Resource: q["resource"], Expires: s.now().Add(StateTTL)}, nil
}

// SealRequest と OpenRequest は、頼みを同意の画面や sukhi の往復のあいだ、署名して持ち運ぶ。
func (s *Server) SealRequest(r AuthRequest) string { return s.sign(r) }

func (s *Server) OpenRequest(tok string) (AuthRequest, error) {
	var r AuthRequest
	if err := s.unsign(tok, &r); err != nil {
		return AuthRequest{}, err
	}
	if !s.now().Before(r.Expires) {
		return AuthRequest{}, errors.New("頼みの期限が切れた。もう一度はじめから")
	}
	return r, nil
}

// CheckPassphrase は、合言葉を確かめる。続けて間違えると、しばらく受け付けない。
func (s *Server) CheckPassphrase(given string) error {
	if s.cfg.Passphrase == "" {
		return errors.New("合言葉での同意は、開いていない")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	recent := s.wrong[:0]
	for _, t := range s.wrong {
		if now.Sub(t) < wrongWindow {
			recent = append(recent, t)
		}
	}
	s.wrong = recent
	if len(s.wrong) >= maxWrongPerWindow {
		return errors.New("合言葉を続けて間違えたので、しばらく受け付けない")
	}
	if subtle.ConstantTimeCompare([]byte(given), []byte(s.cfg.Passphrase)) != 1 {
		s.wrong = append(s.wrong, now)
		return errors.New("合言葉がちがう")
	}
	return nil
}

// Allowed は、入ってよいアカウントか。
func (s *Server) Allowed(account string) bool {
	if account == s.cfg.Owner {
		return true
	}
	for _, a := range s.cfg.Allowed {
		if a == account {
			return true
		}
	}
	return false
}

// IssueCode は、同意が済んだ頼みに、一回きりの code を出す。
func (s *Server) IssueCode(r AuthRequest, account string) string {
	code := randomHex(24)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, c := range s.code {
		if !c.Expires.After(now) {
			delete(s.code, k)
		}
	}
	s.code[code] = codeRec{Client: r.Client, Redirect: r.Redirect, Challenge: r.Challenge, Account: account,
		Scope: r.Scope, Resource: r.Resource, Expires: now.Add(CodeTTL)}
	return code
}

// ── 鍵 ──────────────────────────────────────────────────────────────────

// TokenError は、/oauth/token の誤り(RFC 6749 §5.2)。
type TokenError struct {
	Code, Desc string
	Status     int
}

func (e *TokenError) Error() string { return e.Code + ": " + e.Desc }

func tokErr(code, desc string) error { return &TokenError{Code: code, Desc: desc, Status: 400} }

// Tokens は、/oauth/token の返事。
type Tokens struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token,omitempty"`
	Scope        string `json:"scope"`
}

func (s *Server) mint(m map[string]tokenRec, client, account, scope string) Tokens {
	now := s.now()
	at := "a_" + randomHex(32)
	m[hashToken(at)] = tokenRec{Kind: "access", Client: client, Account: account, Scope: scope, Expires: now.Add(AccessTTL)}
	out := Tokens{AccessToken: at, TokenType: "Bearer", ExpiresIn: int(AccessTTL / time.Second), Scope: scope}
	if strings.Contains(" "+scope+" ", " offline_access ") {
		rt := "r_" + randomHex(32)
		m[hashToken(rt)] = tokenRec{Kind: "refresh", Client: client, Account: account, Scope: scope, Expires: now.Add(RefreshTTL)}
		out.RefreshToken = rt
	}
	return out
}

// ExchangeCode は、code と verifier を鍵に替える(PKCE はいつも要る)。
func (s *Server) ExchangeCode(code, client, redirect, verifier string) (Tokens, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.code[code]
	delete(s.code, code) // 一回きり(誤りでも、もう使えない)
	if !ok || !rec.Expires.After(s.now()) {
		return Tokens{}, tokErr("invalid_grant", "code が無いか、期限が切れた")
	}
	if rec.Client != client {
		return Tokens{}, tokErr("invalid_grant", "client_id が code とちがう")
	}
	if redirect != "" && redirect != rec.Redirect {
		return Tokens{}, tokErr("invalid_grant", "redirect_uri が code とちがう")
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		return Tokens{}, tokErr("invalid_grant", "code_verifier が要る(43〜128 字)")
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(got), []byte(rec.Challenge)) != 1 {
		return Tokens{}, tokErr("invalid_grant", "code_verifier が challenge と合わない")
	}
	m, err := s.tokens()
	if err != nil {
		return Tokens{}, err
	}
	out := s.mint(m, rec.Client, rec.Account, rec.Scope)
	return out, s.saveTokens(m)
}

// Refresh は、refresh を新しい鍵の組に替える。古い refresh は、その場で消える(回す)。
func (s *Server) Refresh(refresh, client string) (Tokens, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.tokens()
	if err != nil {
		return Tokens{}, err
	}
	h := hashToken(refresh)
	rec, ok := m[h]
	if !ok || rec.Kind != "refresh" || !rec.Expires.After(s.now()) {
		return Tokens{}, tokErr("invalid_grant", "refresh_token が無いか、期限が切れた")
	}
	if client != "" && client != rec.Client {
		return Tokens{}, tokErr("invalid_grant", "client_id が refresh_token とちがう")
	}
	if _, ok := s.client(rec.Client); !ok {
		delete(m, h)
		_ = s.saveTokens(m)
		return Tokens{}, tokErr("invalid_grant", "この client の登録が、もう無い。はじめから")
	}
	delete(m, h)
	if !s.Allowed(rec.Account) {
		_ = s.saveTokens(m)
		return Tokens{}, tokErr("invalid_grant", "このアカウントは、もう入れない")
	}
	out := s.mint(m, rec.Client, rec.Account, rec.Scope)
	return out, s.saveTokens(m)
}

// Verify は、/mcp に来た鍵を確かめる(go-sdk の RequireBearerToken に渡す)。
func (s *Server) Verify(_ context.Context, token string, _ *http.Request) (*mcpauth.TokenInfo, error) {
	if s.cfg.StaticToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.StaticToken)) == 1 {
		return &mcpauth.TokenInfo{Scopes: []string{"world"}, UserID: s.cfg.Owner, Expiration: s.now().Add(24 * time.Hour)}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.tokens()
	if err != nil {
		return nil, err
	}
	rec, ok := m[hashToken(token)]
	if !ok || rec.Kind != "access" || !rec.Expires.After(s.now()) {
		return nil, mcpauth.ErrInvalidToken
	}
	if !s.Allowed(rec.Account) {
		return nil, mcpauth.ErrInvalidToken
	}
	return &mcpauth.TokenInfo{Scopes: strings.Fields(rec.Scope), UserID: rec.Account, Expiration: rec.Expires}, nil
}

// ── sukhi の往復 ────────────────────────────────────────────────────────

// upstreamState は、sukhi への往復のあいだ持ち運ぶもの。
type upstreamState struct {
	Purpose   string    `json:"p"` // client | mac
	Req       string    `json:"q,omitempty"`
	Port      int       `json:"port,omitempty"`
	Challenge string    `json:"ch,omitempty"`
	Hours     float64   `json:"h,omitempty"`
	Nonce     string    `json:"n"`
	Expires   time.Time `json:"e"`
}

func (s *Server) callbackURL() string { return s.cfg.Issuer + "/oauth/sukhi/callback" }
