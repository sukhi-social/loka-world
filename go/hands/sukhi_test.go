package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
)

// 下書きを作って、そのまま accept する(テストの手)。
func sukhiPost(t *testing.T, b *Box, caller string, args map[string]any) map[string]any {
	t.Helper()
	draft, err := b.Sukhi(context.Background(), caller, args)
	if err != nil {
		t.Fatal(err)
	}
	d := draft.(map[string]any)
	acc := map[string]any{}
	for k, v := range args {
		acc[k] = v
	}
	acc["accept"] = map[string]any{"id": d["id"], "hash": d["hash"]}
	out, err := b.Sukhi(context.Background(), caller, acc)
	if err != nil {
		t.Fatal(err)
	}
	return out.(map[string]any)
}

// 十を越えても、新しいものが先に来る(t10 は t9 より新しい)。
func TestSukhiScreenLatestIsNewestFirst(t *testing.T) {
	b := newTestBox(t)
	b.SukhiSeed() // t1, t2
	for i := 3; i <= 11; i++ {
		sukhiPost(t, b, "shiro", map[string]any{"do": "post", "text": fmt.Sprintf("こんにちは %d", i)})
	}
	latest := b.SukhiScreen("shiro")["latest"].([]SukhiPost)
	var ids []string
	for _, p := range latest {
		ids = append(ids, p.ID)
	}
	if got := strings.Join(ids, ","); got != "t11,t10,t9,t8,t7" {
		t.Fatalf("latest: %s", got)
	}
}

// 未読は、受信箱(自分への返事)だけを数え、read_inbox で読んだら零になる。
func TestSukhiUnreadMatchesInbox(t *testing.T) {
	b := newTestBox(t)
	b.SukhiSeed() // ほかの人の投稿。返事ではないので、未読に数えない
	if n := b.SukhiScreen("shiro")["unread"]; n != 0 {
		t.Fatalf("返事が無いのに unread=%v", n)
	}
	mine := sukhiPost(t, b, "shiro", map[string]any{"do": "post", "text": "はじめまして"})
	sukhiPost(t, b, "kuro43_", map[string]any{"do": "reply", "text": "ようこそ", "in_reply_to_id": mine["id"]})
	sukhiPost(t, b, "shiro", map[string]any{"do": "reply", "text": "ありがとう", "in_reply_to_id": mine["id"]}) // 自分への自分の返事は数えない
	if n := b.SukhiScreen("shiro")["unread"]; n != 1 {
		t.Fatalf("返事ひとつで unread=%v", n)
	}
	if _, err := b.Sukhi(context.Background(), "shiro", map[string]any{"do": "read_inbox"}); err != nil {
		t.Fatal(err)
	}
	if n := b.SukhiScreen("shiro")["unread"]; n != 0 {
		t.Fatalf("読んだのに unread=%v", n)
	}
}

// 同時の accept でも、どの投稿も消えず、番号も重ならない。
func TestSukhiConcurrentAcceptKeepsEveryPost(t *testing.T) {
	b := newTestBox(t)
	const n = 20
	var drafts []map[string]any
	for i := 0; i < n; i++ {
		args := map[string]any{"do": "post", "text": fmt.Sprintf("同時 %d", i)}
		d, err := b.Sukhi(context.Background(), "shiro", args)
		if err != nil {
			t.Fatal(err)
		}
		args["accept"] = map[string]any{"id": d.(map[string]any)["id"], "hash": d.(map[string]any)["hash"]}
		drafts = append(drafts, args)
	}
	var wg sync.WaitGroup
	for _, a := range drafts {
		wg.Add(1)
		go func(a map[string]any) {
			defer wg.Done()
			if _, err := b.Sukhi(context.Background(), "shiro", a); err != nil {
				t.Error(err)
			}
		}(a)
	}
	wg.Wait()
	feed := b.sukhiFeed()
	seen := map[string]bool{}
	for _, p := range feed {
		if seen[p.ID] {
			t.Fatalf("番号が重なった: %s", p.ID)
		}
		seen[p.ID] = true
	}
	if len(feed) != n {
		t.Fatalf("投稿が消えた: %d / %d", len(feed), n)
	}
}
