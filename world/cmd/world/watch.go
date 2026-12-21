package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"loka/world/internal/room"
	"loka/world/internal/world"
)

// のぞき口(probe)は、見張りと待ちが見に行ける、読むだけの口。何かを書く口は置かない。
type probe struct {
	desc     string
	minEvery int // 見張りの、いちばん短い間隔(秒)。外へ聞きに行く口ほど、ゆっくり
	run      func(ctx context.Context, w *rig, args map[string]any) (any, error)
}

func intArg(args map[string]any, k string) int {
	switch v := args[k].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

var probes = map[string]probe{
	"mentions": {"sukhi で呼ばれたもの(新しい順)。args.limit(既定 10)", 120,
		func(ctx context.Context, w *rig, args map[string]any) (any, error) {
			return w.Sukhi.Mentions(ctx, intArg(args, "limit"))
		}},
	"room": {"Matrix のルームに届いて、まだ受け取っていない便りの数。{unread}。受け取るのは sukhi の room", 5,
		func(_ context.Context, w *rig, _ map[string]any) (any, error) {
			if err := w.Matrix.ready(); err != nil {
				return nil, err
			}
			n, err := w.RoomUnread(w.Matrix.RoomID)
			if err != nil {
				return nil, err
			}
			return map[string]any{"unread": n}, nil
		}},
	"tasks": {"ひらいているやること", 60,
		func(_ context.Context, w *rig, _ map[string]any) (any, error) { return w.TaskList(false) }},
	"reviews": {"期限の来た復習のカード", 60,
		func(_ context.Context, w *rig, _ map[string]any) (any, error) { return w.ReviewDue() }},
	"file": {"部屋のファイルを読む。args.path(desk/… など)。{exists, text}", 60,
		func(_ context.Context, w *rig, args map[string]any) (any, error) {
			p, _ := args["path"].(string)
			if strings.TrimSpace(p) == "" {
				return nil, errors.New("file には args.path が要る")
			}
			text, truncated, err := w.Room.Read(p)
			if err != nil {
				return map[string]any{"exists": false}, nil
			}
			return map[string]any{"exists": true, "text": text, "truncated": truncated}, nil
		}},
	"changes": {"path の下で since より後に書き換わったファイル(新しい順)。args.path(既定 desk/ひろば)・args.since(RFC3339、要る)・args.limit。[{path, at, size}]", 10,
		func(_ context.Context, w *rig, args map[string]any) (any, error) {
			p, _ := args["path"].(string)
			if strings.TrimSpace(p) == "" {
				p = "desk/ひろば"
			}
			s, _ := args["since"].(string)
			since, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
			if err != nil {
				return nil, errors.New("changes には args.since(RFC3339、例 2026-12-21T09:00:00+09:00)が要る。「いま」を返事の頭から写す")
			}
			cs, err := w.Room.Changed(p, since, intArg(args, "limit"))
			if cs == nil {
				cs = []room.Change{}
			}
			return cs, err
		}},
	"mac": {"Mac の扉の様子。{connected, minutes_left, host}", 30,
		func(_ context.Context, w *rig, _ map[string]any) (any, error) {
			if w.Mac == nil {
				return nil, errors.New("この部屋に、Mac の扉は無い")
			}
			return w.Mac.Status(), nil
		}},
}

func probeNames() []string {
	var ns []string
	for n := range probes {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

func probeList() string {
	var b strings.Builder
	for _, n := range probeNames() {
		fmt.Fprintf(&b, "%s(%s。見張りは %d 秒より間をあける)、", n, probes[n].desc, probes[n].minEvery)
	}
	return strings.TrimSuffix(b.String(), "、")
}

func (w *rig) runProbe(ctx context.Context, name string, args map[string]any) (any, error) {
	p, ok := probes[name]
	if !ok {
		return nil, fmt.Errorf("のぞき口 %q は無い。%s のどれか", name, strings.Join(probeNames(), "・"))
	}
	return p.run(ctx, w, args)
}

const maxWaitSeconds = 55

func watchTool() tool {
	return tool{
		name: "watch", title: "見張りと待ち",
		desc: "待つことを、部屋に預ける。何度も覗きに来なくていい。" +
			"wait は、この呼びのあいだだけ(55 秒まで)待つ。それより長く(日単位で)待つなら start で見張りを預ける: 部屋の時計が every 秒ごとに probe を見に行き、until が成り立ったらそのときの結果をしまっておく。" +
			"届いたら、どの返事の終わりにも「見張り: …が届いた」と出るので、take で受け取る。list・stop もある。" +
			"until は Starlark の式で、result(いま見た結果)が使える。例: len(result) > 0 / result[\"connected\"] / result[\"unread\"] > 0 / any([m[\"from\"] == \"kuro43_\" for m in result])。" +
			"見に行けるのは、読むだけののぞき口: " + probeList() + "。",
		schema: schema([]string{"do"}, prop{
			"do":      enum("start: 預ける / list: 様子 / take: 受け取る / stop: 外す / wait: この呼びのあいだ待つ", "start", "list", "take", "stop", "wait"),
			"name":    str("start: 何を待っているか(あとで読んでわかる名前)"),
			"probe":   enum("start・wait: 見に行くのぞき口", probeNames()...),
			"args":    prop{"type": "object", "description": "start・wait: のぞき口に渡すもの(file なら path)"},
			"until":   str("start・wait: 成り立ったら知らせる条件(Starlark の式、result が使える)"),
			"every":   num("start: 何秒ごとに見るか(のぞき口ごとの下限より長く) / wait: 何秒ごとに見るか(既定 10)"),
			"days":    num("start: いつまで見張るか(1〜30 日、既定 7)"),
			"seconds": num("wait: 何秒まで待つか(55 まで、既定 55)"),
			"id":      str("take・stop: 見張りの id(w_…)"),
		}),
		run: func(ctx context.Context, w *rig, a in) (any, error) {
			switch a.Do {
			case "start":
				p, ok := probes[a.Probe]
				if !ok {
					return nil, fmt.Errorf("probe は %s のどれか", strings.Join(probeNames(), "・"))
				}
				if a.Every < p.minEvery {
					return nil, fmt.Errorf("every は %d 秒以上に(%s を、そんなに急いで見に行かない)", p.minEvery, a.Probe)
				}
				return w.WatchAdd(world.WatchSpec{Name: a.Name, Probe: a.Probe, Args: a.Args, Until: a.Until, Every: a.Every, Days: a.Days})
			case "list":
				return w.WatchList()
			case "take":
				return w.WatchTake(a.ID)
			case "stop":
				if err := w.WatchStop(a.ID); err != nil {
					return nil, err
				}
				return map[string]any{"stopped": a.ID}, nil
			case "wait":
				if _, ok := probes[a.Probe]; !ok {
					return nil, fmt.Errorf("probe は %s のどれか", strings.Join(probeNames(), "・"))
				}
				secs := a.Seconds
				if secs <= 0 || secs > maxWaitSeconds {
					secs = maxWaitSeconds
				}
				every := a.Every
				if every <= 0 {
					every = 10
				}
				every = max(every, 5)
				return world.Wait(ctx, w.runProbe, a.Probe, a.Args, a.Until, time.Duration(secs)*time.Second,
					time.Duration(every)*time.Second, time.Now, sleepCtx)
			}
			return nil, badDo("watch", a.Do, "start", "list", "take", "stop", "wait")
		},
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// watchClock は、部屋の時計。間をおいて、時が来ている見張りを回す。
func watchClock(ctx context.Context, w *rig, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tctx, cancel := context.WithTimeout(ctx, every*4)
			checked, fired, err := w.TickWatches(tctx, w.runProbe)
			cancel()
			if err != nil {
				log.Printf("見張り: %v", err)
			} else if fired > 0 {
				log.Printf("見張り: %d 件見て、%d 件が届いた", checked, fired)
			}
		}
	}
}

func macTool() tool {
	return tool{
		name: "mac", title: "Mac の扉", openWorld: true,
		desc: "持ち主の Mac のシェル。扉は、持ち主が Mac で agent を起動し、sukhi でログインしたときだけ、決めた時間(12 時間まで)開く。AI からは開けない。" +
			"status で開いているか見る(閉じていれば、開け方が返る)。exec は一つの命令を走らせ、結果を待つ(L7)。" +
			"命令は Mac の端末にそのまま表示され、reason と一緒に記録に残る。消す・送る・買うなど、取り返しのつかない命令は、走らせる前にあなたのユーザーに確かめる。" +
			"開くのを待つなら、watch の wait か start で probe mac を使う。",
		schema: schema([]string{"do"}, prop{
			"do":              enum("status: 開いているか / exec: 命令を走らせる", "status", "exec"),
			"cmd":             str("exec: zsh で走らせる一行"),
			"cwd":             str("exec: どこで走らせるか(既定はホーム)"),
			"reason":          str("exec: なぜ走らせるのか、一行(記録に残る)"),
			"timeout_seconds": num("exec: 何秒まで待つか(既定 60、最大 600)"),
		}),
		run: func(ctx context.Context, w *rig, a in) (any, error) {
			if w.Mac == nil {
				return nil, errors.New("この部屋には Mac の扉が無い(http で、入口と一緒に開いたときだけある)")
			}
			switch a.Do {
			case "status":
				return w.Mac.Status(), nil
			case "exec":
				return w.Mac.Exec(ctx, a.Cmd, a.Cwd, a.Reason, a.Timeout)
			}
			return nil, badDo("mac", a.Do, "status", "exec")
		},
	}
}
