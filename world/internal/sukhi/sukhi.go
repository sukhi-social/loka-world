// Package sukhi は、外の広場 sukhi(Mastodon 互換の API)への声。
//
// 出すもの(post・reply)は、呼ぶ側が二段の門を通してから、ここを呼ぶ。
// ここは、門を通ったあとの手と、返す相手を探すための読む手(mentions)だけを持つ。
package sukhi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Manners は、sukhi で守ること。外に出る言葉を書く道具の説明に、毎回添える(node/sukhi_manners.mjs と同じ言い回し)。
const Manners = "【sukhi で守ること】" +
	"誰かの実名を知っていても言わず、ニックネームで言う。" +
	"それは、相手がそのニックネームを使いたいということだから、尊重する。" +
	"sukhi はネットで見られるところ。個人情報を出してしまうと、悲しむ人がいるかもしれないから、出さない。"

// Visibilities は、公開範囲。広い順。
var Visibilities = []string{"public", "unlisted", "private", "direct"}

var width = map[string]int{"direct": 0, "private": 1, "unlisted": 2, "public": 3}

// MaxText は、一度に出す本文の上限(字数)。
const MaxText = 500

// Client は、sukhi への手。Token が無ければ、声は外されている。
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

// Ready は、声が繋がっているか。繋がっていなければ、次の一手を返す。
func (c *Client) Ready() error {
	if c == nil || c.Token == "" {
		return errors.New("sukhi の声がまだ繋がっていない(SUKHI_TOKEN が無い)。持ち主に、声の鍵を渡してもらう")
	}
	return nil
}

// CheckText は、出す前の形の確かめ(門の前)。
func CheckText(text string) error {
	n := len([]rune(strings.TrimSpace(text)))
	if n == 0 {
		return errors.New("text が空。出したい言葉を text に書く")
	}
	if n > MaxText {
		return fmt.Errorf("text が %d 字ある。%d 字までにまとめるか、分けて出す", n, MaxText)
	}
	return nil
}

// CheckVisibility は、公開範囲の名前を確かめる。空なら既定(post は unlisted、reply は元に合わせる)。
func CheckVisibility(v string) error {
	if v == "" {
		return nil
	}
	if _, ok := width[v]; !ok {
		return fmt.Errorf("visibility は %s のどれか", strings.Join(Visibilities, "・"))
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	if err := c.Ready(); err != nil {
		return err
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("sukhi に届かなかった。少し待って、もう一度")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&e)
		msg := fmt.Sprintf("sukhi が %d を返した", res.StatusCode)
		if e.Error != "" {
			msg += "(" + e.Error + ")"
		}
		return &HTTPError{Status: res.StatusCode, Msg: msg}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4*1024*1024)).Decode(out)
}

// HTTPError は、sukhi が 2xx 以外を返したとき。
type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return e.Msg }

type status struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Visibility  string `json:"visibility"`
	InReplyToID string `json:"in_reply_to_id"`
	CreatedAt   string `json:"created_at"`
	Content     string `json:"content"`
	Account     struct {
		Acct        string `json:"acct"`
		DisplayName string `json:"display_name"`
	} `json:"account"`
}

// Posted は、出したものの控え。
type Posted struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	Visibility string `json:"visibility"`
	Linked     bool   `json:"linked,omitempty"`
	Note       string `json:"note,omitempty"`
}

// Post は、ひとつ置く。visibility が空なら unlisted。
func (c *Client) Post(ctx context.Context, text, visibility string) (Posted, error) {
	if visibility == "" {
		visibility = "unlisted"
	}
	var s status
	if err := c.do(ctx, http.MethodPost, "/api/v1/statuses", map[string]any{"status": text, "visibility": visibility}, &s); err != nil {
		return Posted{}, err
	}
	return Posted{ID: s.ID, URL: s.URL, Visibility: s.Visibility}, nil
}

// Reply は、元の投稿に返す。公開範囲は元より広げない。返す先が見えなければ、投稿しない。
func (c *Client) Reply(ctx context.Context, statusID, text, visibility string) (Posted, error) {
	var orig status
	if err := c.do(ctx, http.MethodGet, "/api/v1/statuses/"+url.PathEscape(statusID), nil, &orig); err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return Posted{}, errors.New("返信先の投稿が見つからない(消されたか、この声には見えない)。返信としては投稿しなかった。単独で置きたいなら do を post にする")
		}
		return Posted{}, err
	}
	base := orig.Visibility
	if base == "" {
		base = "public"
	}
	chosen := base
	if visibility != "" && width[visibility] < width[base] {
		chosen = visibility
	}
	body := text
	if a := orig.Account.Acct; a != "" && !strings.HasPrefix(strings.TrimSpace(text), "@"+a) {
		body = "@" + a + " " + text
	}
	var s status
	if err := c.do(ctx, http.MethodPost, "/api/v1/statuses", map[string]any{"status": body, "visibility": chosen, "in_reply_to_id": orig.ID}, &s); err != nil {
		return Posted{}, err
	}
	p := Posted{ID: s.ID, URL: s.URL, Visibility: s.Visibility, Linked: s.InReplyToID != ""}
	var notes []string
	if visibility != "" && chosen != visibility {
		notes = append(notes, fmt.Sprintf("元の投稿(%s)より広くはしないので、%s で返した。", base, chosen))
	}
	if !p.Linked {
		notes = append(notes, "投稿はできたが、sukhi が返信先を付けなかった。ひとつの投稿として見える。")
	}
	p.Note = strings.Join(notes, " ")
	return p, nil
}

// Mention は、呼ばれたもの。
type Mention struct {
	StatusID string `json:"status_id"`
	From     string `json:"from"`
	Text     string `json:"text"`
	At       string `json:"at"`
}

// Mentions は、新しい順に、呼ばれたものを limit 件まで。
func (c *Client) Mentions(ctx context.Context, limit int) ([]Mention, error) {
	if limit <= 0 || limit > 40 {
		limit = 10
	}
	var ns []struct {
		Status *status `json:"status"`
	}
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/api/v1/notifications?types[]=mention&limit=%d", limit), nil, &ns); err != nil {
		return nil, err
	}
	out := []Mention{}
	for _, n := range ns {
		if n.Status == nil {
			continue
		}
		out = append(out, Mention{StatusID: n.Status.ID, From: n.Status.Account.Acct, Text: plain(n.Status.Content), At: n.Status.CreatedAt})
	}
	return out, nil
}

var (
	brRe   = regexp.MustCompile(`(?i)<br\s*/?>|</p>\s*<p>`)
	tagRe  = regexp.MustCompile(`<[^>]*>`)
	entity = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&apos;", "'")
)

// plain は、投稿の HTML を、読むための素の文字にする。
func plain(h string) string {
	return strings.TrimSpace(entity.Replace(tagRe.ReplaceAllString(brRe.ReplaceAllString(h, "\n"), "")))
}
