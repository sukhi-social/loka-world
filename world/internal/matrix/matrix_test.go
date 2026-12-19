package matrix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHS は、小さな偽のホームサーバー。部屋が使う道だけを持つ。
type fakeHS struct {
	mu        sync.Mutex
	token     string
	encrypted bool
	members   []string
	sent      []map[string]any
	txns      []string
	syncSince []string
	invite    []any
}

func (f *fakeHS) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+f.token {
				w.WriteHeader(401)
				json.NewEncoder(w).Encode(map[string]any{"errcode": "M_UNKNOWN_TOKEN", "error": "Unknown access token"})
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			h(w, r)
		}
	}
	mux.HandleFunc("GET /.well-known/matrix/client", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"m.homeserver": map[string]any{"base_url": "https://matrix.example/"}})
	})
	mux.HandleFunc("GET /_matrix/client/v3/account/whoami", auth(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"user_id": "@shiro:sukhi.example", "device_id": "LOKAWORLD01"})
	}))
	mux.HandleFunc("POST /_matrix/client/v3/createRoom", auth(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if b["preset"] != "private_chat" {
			t.Errorf("preset = %v", b["preset"])
		}
		f.invite, _ = b["invite"].([]any)
		json.NewEncoder(w).Encode(map[string]any{"room_id": "!r:sukhi.example"})
	}))
	mux.HandleFunc("GET /_matrix/client/v3/rooms/{room}/joined_members", auth(func(w http.ResponseWriter, r *http.Request) {
		joined := map[string]any{}
		for _, m := range f.members {
			joined[m] = map[string]any{}
		}
		json.NewEncoder(w).Encode(map[string]any{"joined": joined})
	}))
	mux.HandleFunc("GET /_matrix/client/v3/rooms/{room}/state/m.room.encryption", auth(func(w http.ResponseWriter, r *http.Request) {
		if !f.encrypted {
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]any{"errcode": "M_NOT_FOUND", "error": "No such state"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"algorithm": "m.megolm.v1.aes-sha2"})
	}))
	mux.HandleFunc("PUT /_matrix/client/v3/rooms/{room}/send/m.room.message/{txn}", auth(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		f.sent = append(f.sent, b)
		f.txns = append(f.txns, r.PathValue("txn"))
		json.NewEncoder(w).Encode(map[string]any{"event_id": "$e1"})
	}))
	mux.HandleFunc("GET /_matrix/client/v3/sync", auth(func(w http.ResponseWriter, r *http.Request) {
		since := r.URL.Query().Get("since")
		f.syncSince = append(f.syncSince, since)
		if since != "" && r.URL.Query().Get("timeout") == "" {
			t.Errorf("since があるのに timeout が無い")
		}
		json.NewEncoder(w).Encode(map[string]any{
			"next_batch": "s2",
			"rooms": map[string]any{
				"join": map[string]any{
					"!r:sukhi.example": map[string]any{
						"timeline": map[string]any{"events": []any{
							map[string]any{"type": "m.room.message", "event_id": "$a", "sender": "@kuro43_:sukhi.example",
								"origin_server_ts": 1766000000000, "content": map[string]any{"msgtype": "m.text", "body": "おはよう"}},
							map[string]any{"type": "m.room.message", "event_id": "$b", "sender": "@kuro43_:sukhi.example",
								"origin_server_ts": 1766000001000, "content": map[string]any{"msgtype": "m.image", "body": "pic.png"}},
						}, "limited": false},
						"state": map[string]any{"events": []any{}},
					},
				},
				"invite": map[string]any{"!other:sukhi.example": map[string]any{}},
			},
		})
	}))
	return mux
}

func newFake(t *testing.T) (*fakeHS, *Client) {
	f := &fakeHS{token: "mx", members: []string{"@shiro:sukhi.example", "@kuro43_:sukhi.example"}}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	return f, &Client{Base: srv.URL, Token: "mx", HTTP: srv.Client()}
}

func TestReady(t *testing.T) {
	var c *Client
	if err := c.Ready(); err == nil || !strings.Contains(err.Error(), "MATRIX_TOKEN") {
		t.Fatalf("鍵が無いのに通った: %v", err)
	}
	if err := (&Client{Token: "x"}).Ready(); err == nil {
		t.Fatal("ホームサーバーが無いのに通った")
	}
}

func TestWhoAmIAndBadToken(t *testing.T) {
	_, c := newFake(t)
	me, err := c.WhoAmI(context.Background())
	if err != nil || me.UserID != "@shiro:sukhi.example" || me.DeviceID != "LOKAWORLD01" {
		t.Fatalf("whoami = %+v, %v", me, err)
	}
	c.Token = "wrong"
	_, err = c.WhoAmI(context.Background())
	if err == nil || !strings.Contains(err.Error(), "M_UNKNOWN_TOKEN") {
		t.Fatalf("違う鍵: %v", err)
	}
}

func TestCreateRoomInvitesOwner(t *testing.T) {
	f, c := newFake(t)
	id, err := c.CreateRoom(context.Background(), "loka の部屋", []string{"@kuro43_:sukhi.example"})
	if err != nil || id != "!r:sukhi.example" {
		t.Fatalf("createRoom = %q, %v", id, err)
	}
	if len(f.invite) != 1 || f.invite[0] != "@kuro43_:sukhi.example" {
		t.Fatalf("招いた人 = %v", f.invite)
	}
}

func TestMembersEncryptionAndSend(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	ms, err := c.JoinedMembers(ctx, "!r:sukhi.example")
	if err != nil || len(ms) != 2 {
		t.Fatalf("members = %v, %v", ms, err)
	}
	enc, err := c.Encrypted(ctx, "!r:sukhi.example")
	if err != nil || enc {
		t.Fatalf("暗号化なしのはず: %v, %v", enc, err)
	}
	f.encrypted = true
	if enc, err := c.Encrypted(ctx, "!r:sukhi.example"); err != nil || !enc {
		t.Fatalf("暗号化ありのはず: %v, %v", enc, err)
	}
	id, err := c.Send(ctx, "!r:sukhi.example", "こんにちは", "loka-1")
	if err != nil || id != "$e1" {
		t.Fatalf("send = %q, %v", id, err)
	}
	if f.sent[0]["msgtype"] != "m.text" || f.sent[0]["body"] != "こんにちは" || f.txns[0] != "loka-1" {
		t.Fatalf("送ったもの = %v %v", f.sent, f.txns)
	}
}

func TestSync(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	s, err := c.Sync(ctx, "", 30*time.Second)
	if err != nil || s.NextBatch != "s2" {
		t.Fatalf("sync = %+v, %v", s, err)
	}
	r := s.Joined["!r:sukhi.example"]
	if len(r.Timeline) != 2 || r.Timeline[0].Text() != "おはよう" || r.Timeline[1].Text() != "" {
		t.Fatalf("timeline = %+v", r.Timeline)
	}
	if got := r.Timeline[0].At().UnixMilli(); got != 1766000000000 {
		t.Fatalf("時刻 = %d", got)
	}
	if len(s.Invited) != 1 {
		t.Fatalf("招かれている = %v", s.Invited)
	}
	if _, err := c.Sync(ctx, "s2", time.Second); err != nil {
		t.Fatal(err)
	}
	if f.syncSince[0] != "" || f.syncSince[1] != "s2" {
		t.Fatalf("since = %v", f.syncSince)
	}
}

func TestDiscover(t *testing.T) {
	_, c := newFake(t)
	if got := Discover(context.Background(), c.HTTP, c.Base); got != "https://matrix.example" {
		t.Fatalf("discover = %q", got)
	}
	if got := Discover(context.Background(), nil, "http://127.0.0.1:1/"); got != "http://127.0.0.1:1" {
		t.Fatalf("届かないときは base のまま: %q", got)
	}
}
