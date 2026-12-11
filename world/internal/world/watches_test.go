package world

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWatchFiresAndIsTakenOnce(t *testing.T) {
	w, c := newWorld(t)
	count := 0
	probe := func(_ context.Context, name string, _ map[string]any) (any, error) {
		if name != "mentions" {
			return nil, errors.New("知らない")
		}
		count++
		if count < 3 {
			return []any{}, nil
		}
		return []any{map[string]any{"from": "kuro43_", "text": "おはよう"}}, nil
	}
	v, err := w.WatchAdd(WatchSpec{Name: "kuro43_ からの便り", Probe: "mentions", Until: "len(result) > 0", Every: 120})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, _, err := w.TickWatches(context.Background(), probe); err != nil {
			t.Fatal(err)
		}
		// 間隔より前の時計は、見に行かない
		if n, _, _ := w.TickWatches(context.Background(), probe); n != 0 {
			t.Fatalf("間隔より早く見に行った")
		}
		c.Advance(2 * time.Minute)
	}
	if count != 3 {
		t.Fatalf("count=%d", count)
	}
	ctx, _ := w.Observe()
	if len(ctx.Watches) != 1 || !strings.Contains(ctx.Tail(), "が届いた") {
		t.Fatalf("context: %+v\n%s", ctx.Watches, ctx.Tail())
	}
	got, err := w.WatchTake(v.ID)
	if err != nil || got.Result == nil || got.State != "fired" {
		t.Fatalf("take: %+v %v", got, err)
	}
	if _, err := w.WatchTake(v.ID); err == nil {
		t.Fatal("二度は受け取れないはず")
	}
}

func TestWatchExpiresAndFails(t *testing.T) {
	w, c := newWorld(t)
	never := func(context.Context, string, map[string]any) (any, error) { return false, nil }
	broken := func(context.Context, string, map[string]any) (any, error) { return nil, errors.New("こわれた") }
	a, _ := w.WatchAdd(WatchSpec{Name: "a", Probe: "p", Until: "result", Every: 60, Days: 1})
	c.Advance(25 * time.Hour)
	w.TickWatches(context.Background(), never)
	if got, _ := w.WatchTake(a.ID); got.State != "expired" {
		t.Fatalf("expired: %+v", got)
	}
	b, _ := w.WatchAdd(WatchSpec{Name: "b", Probe: "p", Until: "result", Every: 60})
	for i := 0; i < maxErrorsInARow; i++ {
		w.TickWatches(context.Background(), broken)
		c.Advance(time.Minute)
	}
	if got, _ := w.WatchTake(b.ID); got.State != "failed" || !strings.Contains(got.Message, "こわれた") {
		t.Fatalf("failed: %+v", got)
	}
}

func TestWatchRefusals(t *testing.T) {
	w, _ := newWorld(t)
	if _, err := w.WatchAdd(WatchSpec{Name: "x", Probe: "p", Until: "len(result"}); err == nil {
		t.Fatal("壊れた条件は預からないはず")
	}
	if _, err := w.WatchAdd(WatchSpec{Name: "x", Probe: "p", Until: "result", Days: 31}); err == nil {
		t.Fatal("31 日は長すぎるはず")
	}
	for i := 0; i < MaxActiveWatches; i++ {
		if _, err := w.WatchAdd(WatchSpec{Name: "x", Probe: "p", Until: "result", Every: 60}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.WatchAdd(WatchSpec{Name: "x", Probe: "p", Until: "result", Every: 60}); err == nil {
		t.Fatal("11 個めは断るはず")
	}
}

func TestWaitWithinOneCall(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	clockNow := func() time.Time { return now }
	sleep := func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
	n := 0
	probe := func(context.Context, string, map[string]any) (any, error) {
		n++
		return map[string]any{"connected": n >= 3}, nil
	}
	got, err := Wait(context.Background(), probe, "mac", nil, `result["connected"]`, 55*time.Second, 10*time.Second, clockNow, sleep)
	if err != nil || !got.Satisfied || got.Polls != 3 || got.Seconds != 20 {
		t.Fatalf("wait: %+v %v", got, err)
	}
	n = -100
	got, _ = Wait(context.Background(), probe, "mac", nil, `result["connected"]`, 30*time.Second, 10*time.Second, clockNow, sleep)
	if got.Satisfied || got.Polls != 4 {
		t.Fatalf("timeout: %+v", got)
	}
}
