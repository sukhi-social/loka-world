package world

import (
	"strings"
	"testing"
	"time"
)

func TestRoomLettersAreTakenOnceInOrder(t *testing.T) {
	w, c := newWorld(t)
	const room = "!r:sukhi.example"
	if s, err := w.RoomBookmark(room); err != nil || s != "" {
		t.Fatalf("はじめはしおりが無い: %q, %v", s, err)
	}
	at := c.T
	err := w.RoomReceive(room, RoomArrival{NextBatch: "s1", Others: 1, Letters: []Letter{
		{EventID: "$a", From: "@kuro43_:sukhi.example", Text: "おはよう", At: at},
		{EventID: "$b", From: "@kuro43_:sukhi.example", Text: "今日は何する?", At: at.Add(time.Minute)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// 同じ便りは二度積まない
	if err := w.RoomReceive(room, RoomArrival{NextBatch: "s2", Letters: []Letter{{EventID: "$b", Text: "今日は何する?"}}}); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.RoomBookmark(room); s != "s2" {
		t.Fatalf("しおり = %q", s)
	}
	ctx, _ := w.Observe()
	if ctx.Room == nil || ctx.Room.Unread != 2 || !strings.Contains(ctx.Tail(), "持ち主から 2 通") {
		t.Fatalf("world_context に出ていない: %+v\n%s", ctx.Room, ctx.Tail())
	}
	c.Advance(10 * time.Minute)
	got, err := w.RoomTake(room, 1)
	if err != nil || len(got.Letters) != 1 || got.Letters[0].Text != "おはよう" || got.Left != 1 || got.Others != 1 {
		t.Fatalf("一通目 = %+v, %v", got, err)
	}
	got, _ = w.RoomTake(room, 0)
	if len(got.Letters) != 1 || got.Letters[0].Text != "今日は何する?" || got.Others != 0 {
		t.Fatalf("二通目 = %+v", got)
	}
	if n, _ := w.RoomUnread(room); n != 0 {
		t.Fatalf("受け取ったら消える: %d", n)
	}
	ctx, _ = w.Observe()
	if ctx.Room != nil {
		t.Fatalf("何も無ければ出さない: %+v", ctx.Room)
	}
}

func TestRoomChangeStartsOver(t *testing.T) {
	w, c := newWorld(t)
	_ = w.RoomReceive("!old:x", RoomArrival{NextBatch: "s9", Letters: []Letter{{EventID: "$a", Text: "前のルーム", At: c.T}}})
	if s, _ := w.RoomBookmark("!new:x"); s != "" {
		t.Fatalf("ルームが替わったら、はじめから: %q", s)
	}
	if n, _ := w.RoomUnread("!new:x"); n != 0 {
		t.Fatalf("前のルームの便りが混ざった: %d", n)
	}
}

func TestRoomNoteAndCap(t *testing.T) {
	w, c := newWorld(t)
	const room = "!r:x"
	var many []Letter
	for i := range maxLetters + 5 {
		many = append(many, Letter{EventID: "$" + strings.Repeat("a", i+1), Text: "x", At: c.T})
	}
	if err := w.RoomReceive(room, RoomArrival{NextBatch: "s1", Letters: many, Note: "ルームに暗号化が入った"}); err != nil {
		t.Fatal(err)
	}
	got, _ := w.RoomTake(room, 50)
	if got.Dropped != 5 || got.Left != maxLetters-50 || got.Note != "ルームに暗号化が入った" {
		t.Fatalf("上限と様子: dropped %d left %d note %q", got.Dropped, got.Left, got.Note)
	}
}
