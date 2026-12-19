// Package matrix は、sukhi の Matrix(Client-Server API)への小さな手。
//
// 部屋が使うのは、決めたルーム一つだけ: /sync で便りを待ち、送り、だれがいるかを見る。
// はじめの一度だけ、ルームを作る(cmd/world-room)。暗号化(E2EE)は扱わない。
// 暗号化が入ったルームでは、読むことも話すこともしない。
package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client は、Matrix の手。Token が無ければ、手は外されている。
type Client struct {
	Base  string // ホームサーバーの URL(https://sukhi.social など)
	Token string // 手だけのアカウントの Matrix の鍵(端末つき)
	HTTP  *http.Client
}

// Ready は、手が繋がっているか。繋がっていなければ、次の一手を返す。
func (c *Client) Ready() error {
	if c == nil || c.Token == "" {
		return errors.New("Matrix の手がまだ繋がっていない(MATRIX_TOKEN が無い)。持ち主に、sukhi で手だけのアカウントの Matrix の鍵を出してもらう")
	}
	if strings.TrimSpace(c.Base) == "" {
		return errors.New("Matrix のホームサーバーがわからない(MATRIX_HOMESERVER か SUKHI_BASE_URL が要る)")
	}
	return nil
}

// Error は、ホームサーバーが 2xx 以外を返したとき。Matrix の errcode を持つ。
type Error struct {
	Status  int
	Errcode string
	Msg     string
}

func (e *Error) Error() string {
	s := fmt.Sprintf("Matrix が %d を返した", e.Status)
	if e.Errcode != "" {
		s += "(" + e.Errcode
		if e.Msg != "" {
			s += ": " + e.Msg
		}
		s += ")"
	}
	return s
}

// NotFound は、M_NOT_FOUND(または 404)か。
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusNotFound || e.Errcode == "M_NOT_FOUND")
}

func (c *Client) client(wait time.Duration) *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 20*time.Second + wait}
}

func (c *Client) do(ctx context.Context, wait time.Duration, method, path string, body, out any) error {
	if err := c.Ready(); err != nil {
		return err
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+"/_matrix/client/v3"+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client(wait).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Matrix に届かなかった。少し待って、もう一度")
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var e struct {
			Errcode string `json:"errcode"`
			Error   string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&e)
		return &Error{Status: res.StatusCode, Errcode: e.Errcode, Msg: e.Error}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8*1024*1024)).Decode(out)
}

// Discover は、sukhi の URL から、Matrix のホームサーバーの URL を見つける
// (/.well-known/matrix/client の m.homeserver.base_url)。見つからなければ、base をそのまま返す。
func Discover(ctx context.Context, hc *http.Client, base string) string {
	base = strings.TrimRight(base, "/")
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/matrix/client", nil)
	if err != nil {
		return base
	}
	res, err := hc.Do(req)
	if err != nil {
		return base
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return base
	}
	var wk struct {
		Homeserver struct {
			BaseURL string `json:"base_url"`
		} `json:"m.homeserver"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64*1024)).Decode(&wk) != nil {
		return base
	}
	u, err := url.Parse(wk.Homeserver.BaseURL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return base
	}
	return strings.TrimRight(wk.Homeserver.BaseURL, "/")
}

// Whoami は、この鍵の Matrix ID と端末。
type Whoami struct {
	UserID   string `json:"user_id"`
	DeviceID string `json:"device_id"`
}

// WhoAmI は、鍵がだれのものかを聞く。
func (c *Client) WhoAmI(ctx context.Context) (Whoami, error) {
	var w Whoami
	err := c.do(ctx, 0, http.MethodGet, "/account/whoami", nil, &w)
	return w, err
}

// CreateRoom は、招待制で暗号化のないルームを作り、invite を招く。
// Element で作ると暗号化が既定で入るので、部屋の側から作る。
func (c *Client) CreateRoom(ctx context.Context, name string, invite []string) (string, error) {
	body := map[string]any{"preset": "private_chat", "visibility": "private", "invite": invite}
	if name != "" {
		body["name"] = name
	}
	var out struct {
		RoomID string `json:"room_id"`
	}
	if err := c.do(ctx, 0, http.MethodPost, "/createRoom", body, &out); err != nil {
		return "", err
	}
	if out.RoomID == "" {
		return "", errors.New("Matrix がルームの id を返さなかった")
	}
	return out.RoomID, nil
}

// JoinedMembers は、ルームにいま入っている人の Matrix ID。
func (c *Client) JoinedMembers(ctx context.Context, room string) ([]string, error) {
	var out struct {
		Joined map[string]json.RawMessage `json:"joined"`
	}
	if err := c.do(ctx, 0, http.MethodGet, "/rooms/"+url.PathEscape(room)+"/joined_members", nil, &out); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(out.Joined))
	for id := range out.Joined {
		ids = append(ids, id)
	}
	return ids, nil
}

// Encrypted は、ルームに暗号化が入っているか(m.room.encryption の状態があるか)。
func (c *Client) Encrypted(ctx context.Context, room string) (bool, error) {
	err := c.do(ctx, 0, http.MethodGet, "/rooms/"+url.PathEscape(room)+"/state/m.room.encryption", nil, &map[string]any{})
	if err == nil {
		return true, nil
	}
	if NotFound(err) {
		return false, nil
	}
	return false, err
}

// Send は、ルームに一言送る。txn は送り直しても二重にならないための名前。
func (c *Client) Send(ctx context.Context, room, text, txn string) (string, error) {
	var out struct {
		EventID string `json:"event_id"`
	}
	path := "/rooms/" + url.PathEscape(room) + "/send/m.room.message/" + url.PathEscape(txn)
	if err := c.do(ctx, 0, http.MethodPut, path, map[string]any{"msgtype": "m.text", "body": text}, &out); err != nil {
		return "", err
	}
	return out.EventID, nil
}

// Event は、ルームの出来事のうち、部屋が見るもの。
type Event struct {
	Type     string         `json:"type"`
	EventID  string         `json:"event_id"`
	Sender   string         `json:"sender"`
	StateKey *string        `json:"state_key,omitempty"`
	TS       int64          `json:"origin_server_ts"`
	Content  map[string]any `json:"content"`
}

// Text は、m.room.message の本文(m.text・m.notice・m.emote)。ほかは空。
func (e Event) Text() string {
	if e.Type != "m.room.message" {
		return ""
	}
	switch e.Content["msgtype"] {
	case "m.text", "m.notice", "m.emote":
		s, _ := e.Content["body"].(string)
		return s
	}
	return ""
}

// At は、送られた時刻。
func (e Event) At() time.Time { return time.UnixMilli(e.TS) }

// RoomSync は、一つのルームの、前回からの分。
type RoomSync struct {
	Timeline []Event // 古い順
	State    []Event
	Limited  bool // 間が抜けている(数が多すぎて、全部は来なかった)
}

// Sync は、/sync の答えのうち、部屋が見るもの。
type Sync struct {
	NextBatch string
	Joined    map[string]RoomSync
	Invited   []string // 招かれているルーム
}

// Sync は、since から後の分を、wait まで待って受け取る。since が空なら、はじめの一回(いまの様子)。
func (c *Client) Sync(ctx context.Context, since string, wait time.Duration) (Sync, error) {
	q := url.Values{}
	if since != "" {
		q.Set("since", since)
		q.Set("timeout", fmt.Sprint(wait.Milliseconds()))
	} else {
		wait = 0
	}
	var raw struct {
		NextBatch string `json:"next_batch"`
		Rooms     struct {
			Join map[string]struct {
				Timeline struct {
					Events  []Event `json:"events"`
					Limited bool    `json:"limited"`
				} `json:"timeline"`
				State struct {
					Events []Event `json:"events"`
				} `json:"state"`
			} `json:"join"`
			Invite map[string]json.RawMessage `json:"invite"`
		} `json:"rooms"`
	}
	path := "/sync"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	if err := c.do(ctx, wait, http.MethodGet, path, nil, &raw); err != nil {
		return Sync{}, err
	}
	s := Sync{NextBatch: raw.NextBatch, Joined: map[string]RoomSync{}}
	for id, r := range raw.Rooms.Join {
		s.Joined[id] = RoomSync{Timeline: r.Timeline.Events, State: r.State.Events, Limited: r.Timeline.Limited}
	}
	for id := range raw.Rooms.Invite {
		s.Invited = append(s.Invited, id)
	}
	return s, nil
}
