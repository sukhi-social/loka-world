package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"loka/world/internal/gate"
	"loka/world/internal/matrix"
	"loka/world/internal/world"
)

// roomHand は、sukhi の Matrix の、持ち主とふたりのルームへの手(docs/world-design.md の段階6)。
//
// 読むのは、決めたルームの、持ち主の Matrix ID からの言葉だけ。ほかの人の言葉は読まずに数だけ残す。
// 話す前に、ルームにいるのがこの部屋と持ち主だけか、暗号化が入っていないかを確かめる。
// ルームの言葉は、広場ではなく決めた顔ぶれの場所なので、二段の門ではなく秘密の形の確かめだけを通す(仮。暮らして気になったら門をかける)。
type roomHand struct {
	M      *matrix.Client
	RoomID string
	Owner  string // 持ち主の Matrix ID。空なら、鍵の Matrix ID のサーバー名と WORLD_OWNER から作る
	owner  string // WORLD_OWNER(sukhi のユーザー名)
	lookup func(string) string

	mu   sync.Mutex
	self string
	who  string
}

// MaxSay は、ルームに一度に送る言葉の上限(字数)。
const MaxSay = 2000

func (h *roomHand) ready() error {
	if h == nil {
		return errors.New("この部屋には、Matrix のルームがまだ無い(MATRIX_TOKEN と MATRIX_ROOM が要る)。持ち主に、ルームを作る道具(world-room)を走らせてもらう")
	}
	return h.M.Ready()
}

// ident は、この部屋の Matrix ID と、持ち主の Matrix ID。はじめの一度だけ whoami を聞く。
func (h *roomHand) ident(ctx context.Context) (self, owner string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.self != "" {
		return h.self, h.who, nil
	}
	me, err := h.M.WhoAmI(ctx)
	if err != nil {
		return "", "", err
	}
	who := h.Owner
	if who == "" {
		who, err = ownerID(me.UserID, h.owner)
		if err != nil {
			return "", "", err
		}
	}
	h.self, h.who = me.UserID, who
	return h.self, h.who, nil
}

// ownerID は、@name:server の server を借りて、持ち主の Matrix ID を作る。
func ownerID(self, owner string) (string, error) {
	_, server, ok := strings.Cut(self, ":")
	if !ok || server == "" || owner == "" {
		return "", fmt.Errorf("持ち主の Matrix ID を作れない(鍵は %q)。MATRIX_OWNER に @…:… で書く", self)
	}
	return "@" + strings.ToLower(owner) + ":" + server, nil
}

// Room は、sukhi の room の答え。
func (h *roomHand) take(w *world.World, limit int) (any, error) {
	if err := h.ready(); err != nil {
		return nil, err
	}
	return w.RoomTake(h.RoomID, limit)
}

// say は、ルームに一言。
func (h *roomHand) say(ctx context.Context, text string) (any, error) {
	if err := h.ready(); err != nil {
		return nil, err
	}
	text = strings.TrimSpace(text)
	n := len([]rune(text))
	switch {
	case n == 0:
		return nil, errors.New("text が空。話したい言葉を text に書く")
	case n > MaxSay:
		return nil, fmt.Errorf("text が %d 字ある。%d 字までにまとめるか、分けて話す", n, MaxSay)
	}
	if found := gate.SecretFindings([]string{text}, h.lookup); len(found) > 0 {
		return nil, fmt.Errorf("言葉に鍵の形(%s)が入っている。外して、もう一度", strings.Join(found, "・"))
	}
	self, owner, err := h.ident(ctx)
	if err != nil {
		return nil, err
	}
	if enc, err := h.M.Encrypted(ctx, h.RoomID); err != nil {
		return nil, err
	} else if enc {
		return nil, errors.New("ルームに暗号化が入っている。この部屋は暗号を扱わないので、話さなかった。持ち主に、暗号化のないルームを作り直してもらう")
	}
	members, err := h.M.JoinedMembers(ctx, h.RoomID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(members, self) {
		return nil, errors.New("この部屋は、まだルームに入っていない。MATRIX_ROOM が合っているか、持ち主に確かめてもらう")
	}
	if strangers := others(members, self, owner); len(strangers) > 0 {
		return nil, fmt.Errorf("ルームに知らない人がいる(%d 人)。話さなかった。持ち主に確かめる", len(strangers))
	}
	id, err := h.M.Send(ctx, h.RoomID, text, txnID())
	if err != nil {
		return nil, err
	}
	return map[string]any{"said": true, "event_id": id, "owner_here": slices.Contains(members, owner)}, nil
}

func others(members []string, self, owner string) []string {
	var out []string
	for _, m := range members {
		if m != self && m != owner {
			out = append(out, m)
		}
	}
	return out
}

func txnID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b) // crypto/rand は失敗しない(Go 1.24 から)
	return "loka-" + hex.EncodeToString(b)
}

// sort は、一回分の /sync を、積むものに分ける。
func (h *roomHand) sort(s matrix.Sync, self, owner string) world.RoomArrival {
	a := world.RoomArrival{NextBatch: s.NextBatch}
	r, ok := s.Joined[h.RoomID]
	if !ok {
		return a
	}
	encrypted, stranger := false, false
	look := func(e matrix.Event) {
		switch e.Type {
		case "m.room.encryption":
			encrypted = true
		case "m.room.member":
			if e.StateKey != nil && *e.StateKey != self && *e.StateKey != owner && e.Content["membership"] == "join" {
				stranger = true
			}
		}
	}
	for _, e := range r.State {
		look(e)
	}
	for _, e := range r.Timeline {
		look(e)
		if e.Type == "m.room.encrypted" {
			a.Others++ // 暗号の言葉は読めない。数だけ
			continue
		}
		text := e.Text()
		switch {
		case text == "" || e.Sender == self:
		case e.Sender == owner:
			a.Letters = append(a.Letters, world.Letter{EventID: e.EventID, From: e.Sender, Text: text, At: e.At()})
		default:
			a.Others++
		}
	}
	switch {
	case encrypted:
		a.Note = "ルームに暗号化が入った。この部屋は、読むのも話すのもやめている"
	case stranger:
		a.Note = "ルームに知らない人が入った。持ち主に確かめるまで、話さない"
	}
	return a
}

// syncWait は、/sync で待つ長さ(sukhi は 30 秒までで切る)。
const syncWait = 30 * time.Second

// roomClock は、ルームの /sync を一本持ち、届いたものを部屋に積む。
// はじめの一回(しおりが無いとき)は、いまの様子だけ受け取り、前の言葉は積まない。
func roomClock(ctx context.Context, w *world.World, h *roomHand) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		err := roomOnce(ctx, w, h)
		if err == nil {
			backoff = 5 * time.Second
			continue
		}
		if ctx.Err() != nil {
			return
		}
		var me *matrix.Error
		if errors.As(err, &me) && (me.Errcode == "M_UNKNOWN_TOKEN" || me.Errcode == "M_FORBIDDEN") {
			backoff = 10 * time.Minute // 鍵が通らない。何度も叩かない
		}
		log.Printf("ルーム: %v(%s あけて、もう一度)", err, backoff)
		if sleepCtx(ctx, backoff) != nil {
			return
		}
		backoff = min(backoff*2, 10*time.Minute)
	}
}

func roomOnce(ctx context.Context, w *world.World, h *roomHand) error {
	self, owner, err := h.ident(ctx)
	if err != nil {
		return err
	}
	since, err := w.RoomBookmark(h.RoomID)
	if err != nil {
		return err
	}
	s, err := h.M.Sync(ctx, since, syncWait)
	if err != nil {
		return err
	}
	a := h.sort(s, self, owner)
	if since == "" {
		a.Letters, a.Others = nil, 0 // はじめの一回は、前の言葉を積まない
	}
	if a.Note == "" && since == "" {
		a.ClearNote = true
	}
	return w.RoomReceive(h.RoomID, a)
}
