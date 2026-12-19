package main

import (
	"testing"

	"loka/world/internal/matrix"
)

func TestRoomSortKeepsOnlyTheOwnersWords(t *testing.T) {
	h := &roomHand{RoomID: "!r:x"}
	self, owner := "@shiro:x", "@kuro43_:x"
	stranger := "@someone:x"
	msg := func(id, sender, body string) matrix.Event {
		return matrix.Event{Type: "m.room.message", EventID: id, Sender: sender, Content: map[string]any{"msgtype": "m.text", "body": body}}
	}
	s := matrix.Sync{NextBatch: "s2", Joined: map[string]matrix.RoomSync{
		"!r:x": {Timeline: []matrix.Event{
			msg("$1", owner, "おはよう"),
			msg("$2", self, "おはよう、ひなた"),
			msg("$3", stranger, "だれ?"),
			{Type: "m.room.encrypted", EventID: "$4", Sender: owner},
		}},
		"!other:x": {Timeline: []matrix.Event{msg("$9", owner, "ほかのルーム")}},
	}}
	a := h.sort(s, self, owner)
	if a.NextBatch != "s2" || len(a.Letters) != 1 || a.Letters[0].Text != "おはよう" || a.Others != 2 {
		t.Fatalf("分け方 = %+v", a)
	}
	if a.Note != "" {
		t.Fatalf("様子は変わっていない: %q", a.Note)
	}

	join := "join"
	sk := stranger
	s.Joined["!r:x"] = matrix.RoomSync{State: []matrix.Event{{Type: "m.room.member", StateKey: &sk, Content: map[string]any{"membership": join}}}}
	if a := h.sort(s, self, owner); a.Note == "" {
		t.Fatal("知らない人が入ったら、様子に書く")
	}
	s.Joined["!r:x"] = matrix.RoomSync{Timeline: []matrix.Event{{Type: "m.room.encryption", Content: map[string]any{}}}}
	if a := h.sort(s, self, owner); a.Note == "" {
		t.Fatal("暗号化が入ったら、様子に書く")
	}
}

func TestOwnerID(t *testing.T) {
	if got, err := ownerID("@shiro:sukhi.social", "Kuro43_"); err != nil || got != "@kuro43_:sukhi.social" {
		t.Fatalf("ownerID = %q, %v", got, err)
	}
	if _, err := ownerID("nocolon", "kuro43_"); err == nil {
		t.Fatal("サーバー名が無いのに通った")
	}
}

func TestNoRoomHandRefusesGently(t *testing.T) {
	var h *roomHand
	if err := h.ready(); err == nil {
		t.Fatal("ルームが無いのに通った")
	}
}
