package world

import (
	"strings"
	"testing"
	"time"

	"loka/world/internal/clock"
)

func newWorld(t *testing.T) (*World, *clock.Fixed) {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Seoul")
	c := &clock.Fixed{T: time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)}
	w, err := Open(t.TempDir(), c, loc)
	if err != nil {
		t.Fatal(err)
	}
	return w, c
}

func TestVisitElapsed(t *testing.T) {
	w, c := newWorld(t)
	ctx, _ := w.Observe()
	if !ctx.Visit.First || !strings.Contains(ctx.Head(), "はじめて") {
		t.Fatalf("first visit: %+v", ctx.Visit)
	}
	c.Advance(10 * time.Minute) // 同じ作業の中
	ctx, _ = w.Observe()
	if ctx.Visit.SinceLastSession != nil || ctx.Visit.SessionLength != "10分" {
		t.Fatalf("same session: %+v", ctx.Visit)
	}
	c.Advance(77 * time.Hour) // 3日と5時間あいた
	ctx, _ = w.Observe()
	if ctx.Visit.SinceLastSession == nil || ctx.Visit.SinceLastSession.Text != "3日と5時間" {
		t.Fatalf("new session: %+v", ctx.Visit)
	}
	if !strings.Contains(ctx.Head(), "前回の作業から3日と5時間") {
		t.Fatalf("head: %s", ctx.Head())
	}
}

func TestShioriIsAtTheEnd(t *testing.T) {
	w, c := newWorld(t)
	if _, err := w.ShioriSet("", "kakeibo", "11月の表を作った", "12月の分を入れる"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ShioriSet("", "kakeibo", "一行目\n二行目", "x"); err == nil {
		t.Fatal("multi-line shiori should be refused")
	}
	if _, err := w.ShioriSet("", "../etc", "a", "b"); err == nil {
		t.Fatal("bad project should be refused")
	}
	c.Advance(2 * time.Hour)
	ctx, _ := w.Observe()
	tail := ctx.Tail()
	lines := strings.Split(tail, "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "12月の分を入れる") || !strings.Contains(last, "2時間前") {
		t.Fatalf("shiori should be the last line: %q", tail)
	}
}

func TestNotesNeedSource(t *testing.T) {
	w, _ := newWorld(t)
	if _, err := w.NoteAdd("間隔は期間の2割", "", "確か", ""); err == nil {
		t.Fatal("note without source should be refused")
	}
	if _, err := w.NoteAdd("x", "y", "ぜったい", ""); err == nil {
		t.Fatal("unknown sure level should be refused")
	}
	n, err := w.NoteAdd("最適な間隔は期間の約2割", "Cepeda 2008", "確か", "study")
	if err != nil || n.ID != "n1" || n.Ago != "いま" {
		t.Fatalf("%+v %v", n, err)
	}
	w.NoteAdd("ねむいと見落としが増える", "Lim & Dinges 2010", "たぶん", "")
	got, total, _ := w.NoteFind("cepeda", "", 10)
	if total != 1 || got[0].ID != "n1" {
		t.Fatalf("find: %v %d", got, total)
	}
}

func TestTaskEstimateUsesActuals(t *testing.T) {
	w, c := newWorld(t)
	a, _ := w.TaskAdd("家計簿の11月分をまとめる", "kakeibo")
	w.TaskStart(a.ID)
	c.Advance(90 * time.Minute)
	done, err := w.TaskDone(a.ID)
	if err != nil || done.Took != "1時間と30分" {
		t.Fatalf("%+v %v", done, err)
	}
	if _, err := w.TaskDone(a.ID); err == nil {
		t.Fatal("done twice should be refused")
	}
	w.TaskAdd("まったく別の作業", "")
	e, err := w.TaskEstimate("家計簿の12月分をまとめる")
	if err != nil || len(e.Similar) != 1 || e.Median != "1時間と30分" {
		t.Fatalf("%+v %v", e, err)
	}
	e, _ = w.TaskEstimate("ギターの練習")
	if len(e.Similar) != 0 || e.Median != "" {
		t.Fatalf("unrelated should have no actuals: %+v", e)
	}
}

func TestReviewRecallBeforeAnswer(t *testing.T) {
	w, c := newWorld(t)
	card, err := w.ReviewAdd("テスト効果の効果量は?", "g = 0.50", "Rowland 2014", 7)
	if err != nil {
		t.Fatal(err)
	}
	if due, _ := w.ReviewDue(); len(due) != 0 {
		t.Fatal("new card should not be due yet")
	}
	// 7日なら 30% ≒ 2.1 日後
	c.Advance(51 * time.Hour)
	due, _ := w.ReviewDue()
	if len(due) != 1 {
		t.Fatalf("due: %v", due)
	}
	if _, err := w.ReviewGrade(card.ID, "できた"); err == nil {
		t.Fatal("grading before recall should be refused")
	}
	if _, err := w.ReviewRecall(card.ID, ""); err == nil {
		t.Fatal("empty recall should be refused")
	}
	rv, err := w.ReviewRecall(card.ID, "0.5くらい")
	if err != nil || rv.Answer != "g = 0.50" {
		t.Fatalf("%+v %v", rv, err)
	}
	g, err := w.ReviewGrade(card.ID, "できた")
	if err != nil || g.Next == "" {
		t.Fatalf("%+v %v", g, err)
	}
	c.Advance(10 * 24 * time.Hour)
	w.ReviewRecall(card.ID, "0.50")
	g, _ = w.ReviewGrade(card.ID, "できた")
	if !g.Retired {
		t.Fatalf("past keep_days should retire: %+v", g)
	}
}

func TestGapRatio(t *testing.T) {
	if r := GapRatio(7); r != 0.30 {
		t.Fatal(r)
	}
	if r := GapRatio(365); r != 0.075 {
		t.Fatal(r)
	}
	if r := GapRatio(60); r >= 0.30 || r <= 0.075 {
		t.Fatal(r)
	}
	if g := Gap(1, 0); g != 7*time.Hour+12*time.Minute {
		t.Fatal(g)
	}
}

func TestBodyHintAndStale(t *testing.T) {
	w, c := newWorld(t)
	if _, err := w.BodySay("シロ", "げんき", ""); err == nil {
		t.Fatal("unknown word should be refused")
	}
	w.BodySay("シロ", "ねむい", "")
	ctx, _ := w.Observe()
	if !strings.Contains(ctx.Tail(), "うっかり") {
		t.Fatalf("hint missing: %s", ctx.Tail())
	}
	c.Advance(7 * time.Hour)
	ctx, _ = w.Observe()
	if !strings.Contains(ctx.Tail(), "変わっているかも") || strings.Contains(ctx.Tail(), "うっかり") {
		t.Fatalf("stale: %s", ctx.Tail())
	}
}

func TestTidyOnlySuggests(t *testing.T) {
	w, c := newWorld(t)
	w.ShioriSet("", "old", "途中", "続き")
	w.NoteAdd("よくわからない話", "うわさ", "わからない", "")
	w.TaskAdd("いつかやる", "")
	r, _ := w.Tidy()
	if len(r.Items) != 0 {
		t.Fatalf("fresh things should not be listed: %+v", r)
	}
	c.Advance(15 * 24 * time.Hour)
	r, _ = w.Tidy()
	kinds := map[string]bool{}
	for _, it := range r.Items {
		kinds[it.Kind] = true
	}
	if !kinds["shiori"] || !kinds["note"] || !kinds["task"] {
		t.Fatalf("%+v", r)
	}
	if list, _ := w.TaskList(false); len(list) != 1 {
		t.Fatal("tidy must not change anything")
	}
}
