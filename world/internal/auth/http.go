package auth

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	_ "embed"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

//go:embed consent.html
var consentHTML string

var consentTmpl = template.Must(template.New("consent").Parse(consentHTML))

// Mount は、入口の道を mux に置き、mcp を鍵で守って /mcp に置く。
func (s *Server) Mount(mux *http.ServeMux, mcp http.Handler) {
	prm := mcpauth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.Resource(),
		AuthorizationServers:   []string{s.cfg.Issuer},
		ScopesSupported:        []string{"world", "offline_access"},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "loka ── シロの部屋",
	})
	mux.Handle("/.well-known/oauth-protected-resource", prm)
	mux.Handle("/.well-known/oauth-protected-resource/mcp", prm)
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.handleMeta)
	mux.HandleFunc("/oauth/register", s.handleRegister)
	mux.HandleFunc("/oauth/authorize", s.handleAuthorize)
	mux.HandleFunc("/oauth/token", s.handleToken)
	mux.HandleFunc("/oauth/sukhi/start", s.handleSukhiStart)
	mux.HandleFunc("/oauth/sukhi/mac", s.handleSukhiMac)
	mux.HandleFunc(WindowStartPath, s.handleSukhiWindow)
	mux.HandleFunc("/oauth/sukhi/callback", s.handleSukhiCallback)
	guard := mcpauth.RequireBearerToken(s.Verify, &mcpauth.RequireBearerTokenOptions{
		ResourceMetadataURL: s.cfg.Issuer + "/.well-known/oauth-protected-resource/mcp",
	})
	mux.Handle("/mcp", guard(mcp))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func oauthErr(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, map[string]any{
		"issuer":                                s.cfg.Issuer,
		"authorization_endpoint":                s.cfg.Issuer + "/oauth/authorize",
		"token_endpoint":                        s.cfg.Issuer + "/oauth/token",
		"registration_endpoint":                 s.cfg.Issuer + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      []string{"world", "offline_access"},
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		oauthErr(w, 405, "invalid_request", "POST だけ")
		return
	}
	var body struct {
		Name         string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
		oauthErr(w, 400, "invalid_client_metadata", "JSON を読めない")
		return
	}
	c, err := s.Register(body.Name, body.RedirectURIs)
	if err != nil {
		oauthErr(w, 400, "invalid_redirect_uri", err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        c.Created.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

func backTo(redirect string, params url.Values) string {
	sep := "?"
	if strings.Contains(redirect, "?") {
		sep = "&"
	}
	return redirect + sep + params.Encode()
}

func (s *Server) redirectErr(w http.ResponseWriter, r *http.Request, e *RedirectError) {
	p := url.Values{"error": {e.Code}, "error_description": {e.Desc}, "iss": {s.cfg.Issuer}}
	if e.State != "" {
		p.Set("state", e.State)
	}
	http.Redirect(w, r, backTo(e.Redirect, p), http.StatusFound)
}

func (s *Server) finish(w http.ResponseWriter, r *http.Request, req AuthRequest, account string) {
	p := url.Values{"code": {s.IssueCode(req, account)}, "iss": {s.cfg.Issuer}}
	if req.State != "" {
		p.Set("state", req.State)
	}
	log.Printf("入口: %s が %s に入った", account, req.Client)
	http.Redirect(w, r, backTo(req.Redirect, p), http.StatusFound)
}

type consentView struct {
	Client, Req, Error string
	Passphrase, Sukhi  bool
}

func (s *Server) page(w http.ResponseWriter, status int, v consentView) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	w.WriteHeader(status)
	_ = consentTmpl.Execute(w, v)
}

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		q := map[string]string{}
		for k := range r.URL.Query() {
			q[k] = r.URL.Query().Get(k)
		}
		req, err := s.CheckAuthorize(q)
		var re *RedirectError
		if errors.As(err, &re) {
			s.redirectErr(w, r, re)
			return
		}
		if err != nil {
			s.page(w, 400, consentView{Error: err.Error()})
			return
		}
		c, _ := s.client(req.Client)
		s.page(w, 200, consentView{Client: c.Name, Req: s.SealRequest(req),
			Passphrase: s.cfg.Passphrase != "", Sukhi: s.cfg.Upstream != nil})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			s.page(w, 400, consentView{Error: "フォームを読めない"})
			return
		}
		req, err := s.OpenRequest(r.PostForm.Get("req"))
		if err != nil {
			s.page(w, 400, consentView{Error: err.Error()})
			return
		}
		if err := s.CheckPassphrase(r.PostForm.Get("passphrase")); err != nil {
			c, _ := s.client(req.Client)
			s.page(w, 401, consentView{Client: c.Name, Req: r.PostForm.Get("req"), Error: err.Error(),
				Passphrase: s.cfg.Passphrase != "", Sukhi: s.cfg.Upstream != nil})
			return
		}
		s.finish(w, r, req, s.cfg.Owner)
	default:
		http.Error(w, "GET か POST", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		oauthErr(w, 405, "invalid_request", "POST だけ")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	get := func(string) string { return "" }
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		m := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			oauthErr(w, 400, "invalid_request", "JSON を読めない")
			return
		}
		get = func(k string) string { v, _ := m[k].(string); return v }
	} else {
		if err := r.ParseForm(); err != nil {
			oauthErr(w, 400, "invalid_request", "フォームを読めない")
			return
		}
		get = r.PostForm.Get
	}
	client := get("client_id")
	if id, _, ok := r.BasicAuth(); ok && client == "" {
		client = id
	}
	var out Tokens
	var err error
	switch get("grant_type") {
	case "authorization_code":
		out, err = s.ExchangeCode(get("code"), client, get("redirect_uri"), get("code_verifier"))
	case "refresh_token":
		out, err = s.Refresh(get("refresh_token"), client)
	default:
		err = &TokenError{Code: "unsupported_grant_type", Desc: "authorization_code か refresh_token", Status: 400}
	}
	var te *TokenError
	if errors.As(err, &te) {
		oauthErr(w, te.Status, te.Code, te.Desc)
		return
	}
	if err != nil {
		oauthErr(w, 500, "server_error", "鍵を出せなかった")
		log.Printf("入口: token: %v", err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) toUpstream(w http.ResponseWriter, r *http.Request, st upstreamState) {
	st.Nonce, st.Expires = randomHex(8), s.now().Add(StateTTL)
	u, err := s.cfg.Upstream.AuthorizeURL(r.Context(), s.sign(st), s.callbackURL())
	if err != nil {
		log.Printf("入口: sukhi へ送れない: %v", err)
		s.page(w, 502, consentView{Error: "sukhi に繋がらなかった。少しあとで"})
		return
	}
	http.Redirect(w, r, u, http.StatusFound)
}

func (s *Server) handleSukhiStart(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Upstream == nil {
		s.page(w, 404, consentView{Error: "sukhi でのログインは、開いていない"})
		return
	}
	tok := r.URL.Query().Get("req")
	if _, err := s.OpenRequest(tok); err != nil {
		s.page(w, 400, consentView{Error: err.Error()})
		return
	}
	s.toUpstream(w, r, upstreamState{Purpose: "client", Req: tok})
}

// WindowStartPath は、窓口へ sukhi で入るときの始まりの道。
const WindowStartPath = "/oauth/sukhi/window"

func (s *Server) handleSukhiWindow(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Upstream == nil || s.cfg.Window == nil {
		s.page(w, 404, consentView{Error: "窓口は、この部屋では開いていない"})
		return
	}
	s.toUpstream(w, r, upstreamState{Purpose: "window"})
}

// MaxMacHours は、Mac の扉を開けておける長さの上限(時間)。
const MaxMacHours = 12

func (s *Server) handleSukhiMac(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Upstream == nil || s.cfg.Mac == nil {
		s.page(w, 404, consentView{Error: "Mac の扉は、この部屋では開いていない"})
		return
	}
	q := r.URL.Query()
	port, err := strconv.Atoi(q.Get("port"))
	if err != nil || port < 1024 || port > 65535 {
		s.page(w, 400, consentView{Error: "port は 1024〜65535"})
		return
	}
	hours, err := strconv.ParseFloat(q.Get("hours"), 64)
	if err != nil || !(hours > 0 && hours <= MaxMacHours) {
		s.page(w, 400, consentView{Error: "hours は 0 より大きく 12 以下"})
		return
	}
	if !challengeRe.MatchString(q.Get("challenge")) {
		s.page(w, 400, consentView{Error: "challenge の形がちがう(S256 の 43 字)"})
		return
	}
	s.toUpstream(w, r, upstreamState{Purpose: "mac", Port: port, Challenge: q.Get("challenge"), Hours: hours})
}

func (s *Server) handleSukhiCallback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Upstream == nil {
		s.page(w, 404, consentView{Error: "sukhi でのログインは、開いていない"})
		return
	}
	q := r.URL.Query()
	var st upstreamState
	if err := s.unsign(q.Get("state"), &st); err != nil || !s.now().Before(st.Expires) {
		s.page(w, 400, consentView{Error: "戻りの state が合わないか、期限が切れた。もう一度はじめから"})
		return
	}
	if e := q.Get("error"); e != "" {
		s.page(w, 400, consentView{Error: "sukhi で断られた(" + e + ")"})
		return
	}
	account, err := s.cfg.Upstream.Account(r.Context(), q.Get("code"), s.callbackURL())
	if err != nil {
		log.Printf("入口: sukhi の確かめ: %v", err)
		s.page(w, 502, consentView{Error: "sukhi で、だれかを確かめられなかった"})
		return
	}
	switch st.Purpose {
	case "client":
		req, err := s.OpenRequest(st.Req)
		if err != nil {
			s.page(w, 400, consentView{Error: err.Error()})
			return
		}
		if !s.Allowed(account) {
			s.page(w, 403, consentView{Error: "@" + account + " は、この部屋に入れない"})
			return
		}
		s.finish(w, r, req, account)
	case "mac":
		if account != s.cfg.Owner {
			s.page(w, 403, consentView{Error: "Mac の扉は、持ち主のアカウントだけ"})
			return
		}
		code, err := s.cfg.Mac.MintCode(st.Challenge, st.Hours, account)
		if err != nil {
			s.page(w, 400, consentView{Error: err.Error()})
			return
		}
		http.Redirect(w, r, "http://127.0.0.1:"+strconv.Itoa(st.Port)+"/callback?code="+url.QueryEscape(code), http.StatusFound)
	case "window":
		if account != s.cfg.Owner || s.cfg.Window == nil {
			s.page(w, 403, consentView{Error: "窓口は、持ち主のアカウントだけ"})
			return
		}
		log.Printf("入口: %s が窓口に入った", account)
		s.cfg.Window.SignIn(w, r)
	default:
		s.page(w, 400, consentView{Error: "知らない往復"})
	}
}
