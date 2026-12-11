package sukhi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Login は、部屋の入口が sukhi に「だれか」を確かめてもらうための、sukhi の OAuth クライアント。
// 読むだけ(scope read)で、確かめたら sukhi の鍵はすぐ返す(手元に残さない)。
//
// 部屋は、はじめて使うときに sukhi へ自分を登録し(POST /api/v1/apps)、その登録を AppFile に残す。
// ClientID と ClientSecret が与えられていれば、登録はしない。
type Login struct {
	Base         string // sukhi の URL
	AppFile      string // 登録を残す場所(state/oauth/sukhi_app.json)
	ClientID     string
	ClientSecret string
	Website      string
	HTTP         *http.Client

	mu  sync.Mutex
	app *loginApp
}

type loginApp struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri"`
}

func (l *Login) http() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (l *Login) base() string { return strings.TrimRight(l.Base, "/") }

// ensureApp は、redirectURI のための登録を用意する。
func (l *Login) ensureApp(ctx context.Context, redirectURI string) (*loginApp, error) {
	if l.ClientID != "" {
		return &loginApp{ClientID: l.ClientID, ClientSecret: l.ClientSecret, RedirectURI: redirectURI}, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.app == nil && l.AppFile != "" {
		if b, err := os.ReadFile(l.AppFile); err == nil {
			var a loginApp
			if json.Unmarshal(b, &a) == nil && a.ClientID != "" {
				l.app = &a
			}
		}
	}
	if l.app != nil && l.app.RedirectURI == redirectURI {
		return l.app, nil
	}
	form := url.Values{"client_name": {"loka"}, "redirect_uris": {redirectURI}, "scopes": {"read"}}
	if l.Website != "" {
		form.Set("website", l.Website)
	}
	var a loginApp
	if err := l.post(ctx, "/api/v1/apps", form, &a); err != nil {
		return nil, fmt.Errorf("sukhi に部屋を登録できなかった: %w", err)
	}
	if a.ClientID == "" {
		return nil, errors.New("sukhi の登録に client_id が無い")
	}
	a.RedirectURI = redirectURI
	if l.AppFile != "" {
		b, _ := json.MarshalIndent(a, "", "  ")
		_ = os.MkdirAll(filepath.Dir(l.AppFile), 0o700)
		if err := os.WriteFile(l.AppFile, append(b, '\n'), 0o600); err != nil {
			return nil, err
		}
	}
	l.app = &a
	return l.app, nil
}

func (l *Login) post(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return l.send(req, out)
}

func (l *Login) send(req *http.Request, out any) error {
	res, err := l.http().Do(req)
	if err != nil {
		return errors.New("sukhi に届かなかった")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return &HTTPError{Status: res.StatusCode, Msg: fmt.Sprintf("sukhi が %d を返した", res.StatusCode)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

// AuthorizeURL は、ブラウザを sukhi の同意の画面へ送る URL。
func (l *Login) AuthorizeURL(ctx context.Context, state, redirectURI string) (string, error) {
	a, err := l.ensureApp(ctx, redirectURI)
	if err != nil {
		return "", err
	}
	q := url.Values{"client_id": {a.ClientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"read"}, "state": {state}}
	return l.base() + "/oauth/authorize?" + q.Encode(), nil
}

// Account は、戻ってきた code を sukhi の鍵に替え、verify_credentials でだれかを確かめて、鍵を返す。
func (l *Login) Account(ctx context.Context, code, redirectURI string) (string, error) {
	if code == "" {
		return "", errors.New("code が無い")
	}
	a, err := l.ensureApp(ctx, redirectURI)
	if err != nil {
		return "", err
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {a.ClientID},
		"client_secret": {a.ClientSecret}, "redirect_uri": {redirectURI}, "scope": {"read"}}
	if err := l.post(ctx, "/oauth/token", form, &tok); err != nil {
		return "", fmt.Errorf("sukhi の code を替えられなかった: %w", err)
	}
	if tok.AccessToken == "" {
		return "", errors.New("sukhi が鍵を返さなかった")
	}
	defer func() {
		// 確かめたら、sukhi の鍵はすぐ返す(手元に残さない)。うまくいかなくても、先へ進む
		rev := url.Values{"client_id": {a.ClientID}, "client_secret": {a.ClientSecret}, "token": {tok.AccessToken}}
		_ = l.post(context.WithoutCancel(ctx), "/oauth/revoke", rev, nil)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.base()+"/api/v1/accounts/verify_credentials", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	var me struct {
		Acct string `json:"acct"`
	}
	if err := l.send(req, &me); err != nil {
		return "", fmt.Errorf("sukhi でだれかを確かめられなかった: %w", err)
	}
	acct := strings.TrimPrefix(strings.TrimSpace(me.Acct), "@")
	if acct == "" {
		return "", errors.New("sukhi がアカウント名を返さなかった")
	}
	return acct, nil
}
