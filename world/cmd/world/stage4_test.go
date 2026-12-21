package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"loka/world/internal/clock"
	"loka/world/internal/macdoor"
)

func TestWatchThroughTheTools(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, nil)
	start := map[string]any{"do": "start", "name": "返事のファイル", "probe": "file",
		"args": map[string]any{"path": "desk/mail/reply.txt"}, "until": `result["exists"]`, "every": 10}
	if res := callTool(t, cs, "watch", start); !res.IsError {
		t.Fatal("下限より短い every は断る")
	}
	start["every"] = 60
	res := callTool(t, cs, "watch", start)
	if res.IsError {
		t.Fatal(text(res))
	}
	id := fmt.Sprint(resultOf(t, res.StructuredContent)["id"])

	if _, fired, _ := r.TickWatches(context.Background(), r.runProbe); fired != 0 {
		t.Fatal("まだ届かない")
	}
	callTool(t, cs, "desk", map[string]any{"do": "write", "path": "desk/mail/reply.txt", "text": "ありがとう"})
	r.Clock.(*clock.Fixed).Advance(2 * time.Minute)
	if _, fired, err := r.TickWatches(context.Background(), r.runProbe); fired != 1 {
		t.Fatalf("届くはず: %v", err)
	}
	got := text(callTool(t, cs, "watch", map[string]any{"do": "list"}))
	if !strings.Contains(got, "見張り: 「返事のファイル」が届いた") {
		t.Fatalf("返事の終わりに出るはず: %s", got)
	}
	taken := resultOf(t, callTool(t, cs, "watch", map[string]any{"do": "take", "id": id}).StructuredContent)
	if !strings.Contains(fmt.Sprint(taken["result"]), "ありがとう") {
		t.Fatalf("take: %#v", taken)
	}

	// wait: いま成り立っていれば、すぐ返る
	w := resultOf(t, callTool(t, cs, "watch", map[string]any{"do": "wait", "probe": "file",
		"args": map[string]any{"path": "desk/mail/reply.txt"}, "until": `"ありがとう" in result["text"]`}).StructuredContent)
	if w["satisfied"] != true {
		t.Fatalf("wait: %#v", w)
	}
	if res := callTool(t, cs, "watch", map[string]any{"do": "wait", "probe": "nope", "until": "True"}); !res.IsError {
		t.Fatal("知らないのぞき口は断る")
	}
}

func TestMacToolNeedsTheDoor(t *testing.T) {
	cs, r := sessionWith(t, &okChecker{}, nil)
	if res := callTool(t, cs, "mac", map[string]any{"do": "status"}); !res.IsError {
		t.Fatal("扉の無い部屋では断る")
	}
	r.Mac = &macdoor.Door{Owner: "kuro43_"}
	st := resultOf(t, callTool(t, cs, "mac", map[string]any{"do": "status"}).StructuredContent)
	if st["connected"] != false || !strings.Contains(fmt.Sprint(st["how_to_open"]), "loka-mac-agent") {
		t.Fatalf("status: %#v", st)
	}
	if res := callTool(t, cs, "mac", map[string]any{"do": "exec", "cmd": "ls", "reason": "見る"}); !res.IsError ||
		!strings.Contains(text(res), "閉じている") {
		t.Fatalf("閉じていれば断る: %s", text(res))
	}
	// 待つなら、watch の wait で mac を見る(閉じたまま、時間切れは失敗ではない)
	res := callTool(t, cs, "watch", map[string]any{"do": "wait", "probe": "mac", "until": `result["connected"]`, "seconds": 1, "every": 5})
	if res.IsError || resultOf(t, res.StructuredContent)["satisfied"] != false {
		t.Fatalf("wait mac: %s", text(res))
	}
}

func TestHirobaChanges(t *testing.T) {
	cs, _ := sessionWith(t, &okChecker{}, nil)
	since := time.Now().Add(-time.Minute).Format(time.RFC3339)
	wait := func() map[string]any {
		return resultOf(t, callTool(t, cs, "watch", map[string]any{"do": "wait", "probe": "changes",
			"args": map[string]any{"since": since}, "until": `len(result) > 0`, "seconds": 1, "every": 5}).StructuredContent)
	}
	if w := wait(); w["satisfied"] == true {
		t.Fatalf("まだ何も無い: %#v", w)
	}
	if res := callTool(t, cs, "desk", map[string]any{"do": "append", "path": "desk/ひろば/board.md", "text": "### 木霊より\nこんにちは\n"}); res.IsError {
		t.Fatal(text(res))
	}
	if w := wait(); w["satisfied"] != true {
		t.Fatalf("書かれたら届く: %#v", w)
	}
	if res := callTool(t, cs, "watch", map[string]any{"do": "wait", "probe": "changes", "until": "True"}); !res.IsError {
		t.Fatal("since が無ければ断る")
	}
}
