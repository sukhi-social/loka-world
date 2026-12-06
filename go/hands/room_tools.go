package main

// 部屋の、道具の取り次ぎ。loka の形(task は {tool:"task",args:{do:"add"}}、
// ファミリーに入らない道具は、そのままの名前)。
//
// gateway は、道具を全部そのまま見せる(loka の 3 道具の幕とは、ここが違う。
// JSPLIT の心配は、Par backend に道具の知恵を集めるときに、改めて考える)。

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// dispatch は、内部の道具の名寄せ。流れ(run_flow)と見張り(watch)の両方が使う。
func (b *Box) dispatch(ctx context.Context, tool string, args map[string]any) (any, error) {
	do := ""
	if args != nil {
		if d, ok := args["do"].(string); ok {
			do = d
		}
	}
	get := func(k string) string {
		if args == nil {
			return ""
		}
		s, _ := args[k].(string)
		return s
	}
	switch tool {
	case "status":
		switch do {
		case "get", "":
			return b.StatusGet(), nil
		case "set":
			return b.StatusSet(get("status"), get("note"))
		}
		return nil, fmt.Errorf("status の do は get / set。もらったのは %q", do)
	case "clock":
		switch do {
		case "now", "":
			return ClockNow(time.Local), nil
		}
		return nil, fmt.Errorf("clock の do は now。log と rhythm は、まだ引っ越していない(port 待ち)")
	case "focus":
		switch do {
		case "status", "":
			return b.FocusGet(), nil
		case "start":
			return b.FocusStart(get("task"))
		case "end":
			return b.FocusEnd()
		}
		return nil, fmt.Errorf("focus の do は start / end / status。もらったのは %q", do)
	case "pomodoro":
		switch do {
		case "get", "":
			return b.PomodoroGet()
		case "start":
			return b.PomodoroStart(get("task"))
		case "stop":
			return b.writeState("pomodoro", PomodoroState{}), nil
		}
		return nil, fmt.Errorf("pomodoro の do は start / get / stop。もらったのは %q", do)
	case "diary_write":
		date, vis, err := diaryWhere(get("date"), get("visibility"), "private")
		if err != nil {
			return nil, err
		}
		p, prev, err := b.Write(pathOf("diary", vis, date+".md"), get("text"), time.Now())
		if err != nil {
			return nil, err
		}
		out := map[string]any{"path": p}
		if prev != "" {
			out["previous_to_trash"] = prev
		}
		return out, nil
	case "diary_read":
		date, vis, err := diaryWhere(get("date"), get("visibility"), "")
		if err != nil {
			return nil, err
		}
		text, err := b.Read(pathOf("diary", vis, date+".md"))
		if err != nil {
			return nil, err
		}
		if text == "" {
			return fmt.Sprintf("%s の日記(%s)は、まだ無い。", date, vis), nil
		}
		return text, nil
	case "desk_tree":
		tree, err := b.DeskTree()
		if err != nil {
			return nil, err
		}
		if len(tree) == 0 {
			return "(まだ何も無い。今日は、ここから始まる)", nil
		}
		return tree, nil
	case "desk_read":
		return b.DeskRead(get("path"))
	case "desk_write":
		p, prev, err := b.DeskWrite(get("path"), get("text"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"path": p, "previous_to_trash": prev}, nil
	case "desk_mv":
		return b.DeskMv(get("from"), get("to"))
	case "sukhi":
		return b.Sukhi(ctx, "shiro", args)
	case "web":
		do := ""
		if v, ok := args["do"].(string); ok {
			do = v
		}
		return webDispatch(do, args)
	case "task_add":
		// 根の語彙は text。content は、前の部屋からの名残。どちらでも届く。
		if strings.TrimSpace(get("content")) != "" && strings.TrimSpace(get("text")) == "" {
			args["text"] = args["content"]
		}
		tasks := b.LoadTasks()
		next := 1
		for _, t := range tasks {
			if t.ID >= next {
				next = t.ID + 1
			}
		}
		task := Task{ID: next, Content: get("text"), Created: now2(), Updated: now2()}
		if strings.TrimSpace(task.Content) == "" {
			return nil, fmt.Errorf("content: Required\nやることを、content に、ひとことで")
		}
		tasks = append(tasks, task)
		return task, b.SaveTasks(tasks)
	case "task_list":
		return b.LoadTasks(), nil
	case "task_complete":
		id := 0
		if args != nil {
			switch n := args["id"].(type) {
			case float64:
				id = int(n)
			case int:
				id = n
			}
		}
		tasks := b.LoadTasks()
		for i := range tasks {
			if tasks[i].ID == id {
				tasks[i].Done = true
				tasks[i].Updated = now2()
				return tasks[i], b.SaveTasks(tasks)
			}
		}
		return nil, fmt.Errorf("id %d のやることは、無い。task_list で番号を見て、もう一度", id)
	}
	return nil, fmt.Errorf("知らない道具: %s。tools/list で、目録を見て", tool)
}

// diaryWhere は、日記の置き場所を決める。日付は YYYY-MM-DD、見せかたは public か private だけ。
// それ以外の字(.. や /)が道に混ざって、diary/ の外へ書くことのないように。
// defVis は、見せかたを省いたときの既定(空なら、省けない)。
func diaryWhere(date, vis, defVis string) (string, string, error) {
	if date == "" {
		date = today()
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return "", "", fmt.Errorf("date: YYYY-MM-DD の形で(例: %q)。もらったのは %q", today(), date)
	}
	if vis == "" {
		vis = defVis
	}
	if vis != "public" && vis != "private" {
		return "", "", fmt.Errorf("visibility: 'public' | 'private' のどれか(例: diary_read({ visibility: \"private\" }))")
	}
	return date, vis, nil
}

func pathOf(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out == "" {
			out = p
		} else {
			out += "/" + p
		}
	}
	return out
}

// registerRoom は、部屋の道具を、MCP の口に並べる。
func registerRoom(server *mcp.Server, box *Box) *WatchEngine {
	flowMax := float64(flowMaxSecondsDefault)
	if n, err := strconv.ParseFloat(os.Getenv("HANDS_FLOW_MAX_SECONDS"), 64); err == nil && n >= 1 {
		flowMax = n
	}
	life := context.Background()
	engine := NewWatchEngine(box, box.dispatch, life)
	go engine.Resume()

	// 引数の形は、いまのところ緩い(object)。断り文が、次の一手を名指す。
	// かたい schema は、tools/list の読みやすさと引き換えに、次のループで考える。
	looseSchema := &jsonschema.Schema{Type: "object"}
	add := func(name, desc string, h func(ctx context.Context, args map[string]any) (any, error)) {
		server.AddTool(&mcp.Tool{Name: name, Description: desc, InputSchema: looseSchema},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				args := map[string]any{}
				if len(req.Params.Arguments) > 0 {
					if err := jsonUnmarshal(req.Params.Arguments, &args); err != nil {
						return textResult("✕ 引数が読めない: " + err.Error()), nil
					}
				}
				out, err := h(ctx, args)
				if err != nil {
					return textResult("✕ " + err.Error()), nil // isError 扱いで、文として届ける
				}
				data, err := jsonMarshal(out)
				if err != nil {
					return textResult(fmt.Sprint(out)), nil
				}
				return textResult(string(data)), nil
			})
	}

	add("welcome", "はじめてこの部屋に繋いだとき、まず呼ぶ。部屋の案内。対話の中にいるなら、呼んだあと、あなたのユーザーに「loka を使いますか?」と尋ね、返事を待つこと(時計や流れから、ひとりで来たなら、その分を果たして、静かに帰ってよい)。",
		func(ctx context.Context, args map[string]any) (any, error) {
			focus := box.FocusLine()
			tree, _ := box.DeskTree()
			desk := "    (まだ何も無い。今日は、ここから始まる)"
			if len(tree) > 0 {
				desk = "    " + strings.Join(trimAll(tree), "\n    ")
			}
			cn := ClockNow(time.Local)
			return welcomeText(focus, desk, cn), nil
		})

	add("status", "いまの状態(ひとこと)。{ do: \"get\" } で見る、{ do: \"set\", status: \"available|busy|away|sleeping\", note } で置く。",
		func(ctx context.Context, args map[string]any) (any, error) { return box.dispatch(ctx, "status", args) })
	add("clock", "時刻。{ do: \"now\" } で、いま。log と rhythm は、まだ引っ越していない。",
		func(ctx context.Context, args map[string]any) (any, error) { return box.dispatch(ctx, "clock", args) })
	add("focus", "集中。{ do: \"start\", task } / { do: \"end\" } / { do: \"status\" }。",
		func(ctx context.Context, args map[string]any) (any, error) { return box.dispatch(ctx, "focus", args) })
	add("pomodoro", "ポモドーロ。{ do: \"start\", task } / { do: \"get\" } / { do: \"stop\" }。働く25分・休む5分。休むのは、持ち主自身。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "pomodoro", args)
		})

	add("diary_write", "日記に一行書く。visibility は public か private(迷ったら private)。同じ日は上書き(前のものは .trash/ へ。消えはしない)。追記したいときは、diary_read で読んでから、続けて書く。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "diary_write", args)
		})
	add("diary_read", "日記を読む。無ければ、「無い」と返る。無いことに、無いと言う。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "diary_read", args)
		})

	add("desk_tree", "机(desk)の見取り。深さ 2 まで。.trash と .log は、見せない。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "desk_tree", args)
		})
	add("desk_read", "机のファイルを読む。path は desk/ の中(例: desk/<project>/note.md)。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "desk_read", args)
		})
	add("desk_write", "机に書く。path は desk/ の中。上書きのときは、前のものを .trash/ へ(消さない)。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "desk_write", args)
		})
	add("desk_mv", "机の中で動かす(名前も)。行き先に既に在れば、前のものを .trash/ へ。",
		func(ctx context.Context, args map[string]any) (any, error) { return box.dispatch(ctx, "desk_mv", args) })

	add("task_add", "やることを、ひとつ足す。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "task_add", args)
		})
	add("task_list", "やることの一覧。done で分かる。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "task_list", args)
		})
	add("task_complete", "やることを、終える。id は task_list で分かる。",
		func(ctx context.Context, args map[string]any) (any, error) {
			return box.dispatch(ctx, "task_complete", args)
		})

	add("run_flow", "道具を、順に呼ぶ流れ。steps: [{id?, tool, args?, when?, on_error?, wait?}]。"+
		"id を置くと、あとから ${id.result.x} / ${id.ok} / ${id.error} で使える。"+
		"待つなら tool の代わりに wait: {seconds} か {tool, args, until, every, timeout}。"+
		"待てる合計は、流れ全体で 55 秒まで(HANDS_FLOW_MAX_SECONDS で替える)。それ以上は、呼ぶ側が間をおいて、もう一度。"+
		"例: { steps: [{ tool: \"pomodoro\", args: { do: \"get\" } }] }",
		func(ctx context.Context, args map[string]any) (any, error) {
			raw, ok := args["steps"]
			if !ok {
				return nil, fmt.Errorf("steps: Required\n手順を、steps に並べる。例: { steps: [{ tool: \"pomodoro\", args: { do: \"get\" } }] }")
			}
			list, ok := raw.([]any)
			if !ok {
				return nil, fmt.Errorf("steps は、配列で。例: { steps: [{ tool: \"pomodoro\", args: { do: \"get\" } }] }")
			}
			var steps []Step
			data, err := jsonMarshal(list)
			if err != nil {
				return nil, err
			}
			if err := strictUnmarshal(data, &steps); err != nil {
				return nil, fmt.Errorf("steps の形が読めない: %v\nwhen / until は、オブジェクトで(ref と、eq / ne / gt / lt / contains / not_contains / exists のどれか)。ref だけを書けば、それが成り立っているときだけ実行する。打ち間違いの鍵は、黙って無視されると困るので、断ります", err)
			}
			// 門は、流れの中では開かない。accept は、読んだ手で、別の呼吸で。
			// (流れが id と hash を運べる以上、置換を許すと、門は形だけ残って意味を失う。
			//  tour-h が、この道を見つけた。)
			flowCall := func(c context.Context, tool string, a map[string]any) (any, error) {
				if _, has := a["accept"]; has {
					return nil, fmt.Errorf("流れの中では、accept は置けない。下書きを作るだけにして、accept は、読んだ手で、別の呼びで")
				}
				return box.dispatch(c, tool, a)
			}
			return runFlow(ctx, steps, flowCall, flowMax), nil
		})

	add("watch_start", "待つことを、loka の時計に預ける(日単位まで)。読むだけの道具に限る。"+
		"{ name, tool, args, until, every(60以上), days? }。until は when と同じ形のオブジェクトで、自分の結果は me.result で参照する。"+
		"例: { until: { ref: \"me.result\", contains: \"探す言葉\" }, every: 60 }。"+
		"届いたら watch_take で受け取る。待つ間、何度も覗き直さずにすむ。55 秒で足りるなら、run_flow の wait のほうが軽い。",
		func(ctx context.Context, args map[string]any) (any, error) {
			name := strArg(args, "name")
			tool := strArg(args, "tool")
			var until *When
			if m, ok := args["until"].(map[string]any); ok {
				until = &When{}
				data, _ := jsonMarshal(m)
				_ = jsonUnmarshal(data, until)
			}
			every := 60
			if f, ok := args["every"].(float64); ok {
				every = int(f)
			}
			days := 7
			if f, ok := args["days"].(float64); ok {
				days = int(f)
			}
			wargs, _ := args["args"].(map[string]any)
			return engine.Start(name, tool, wargs, until, every, days)
		})
	add("watch_list", "預けた見張りの一覧(見張っている・届いた・期限が来た・止まった)。",
		func(ctx context.Context, args map[string]any) (any, error) { return engine.List(), nil })
	add("watch_take", "届いた見張りを受け取る。条件が成り立ったときの結果を渡して、その見張りは消える。"+
		"まだ見張っているものは、様子だけ返して消さない。",
		func(ctx context.Context, args map[string]any) (any, error) {
			w, removed := engine.Take(strArg(args, "id"))
			if !removed && w.ID == "" {
				return nil, fmt.Errorf("その見張りは、無い(期限が切れたか、もう受け取った)。watch_list で id を確かめて、id で指定する(name ではなく)")
			}
			return w, nil
		})
	// 薄い面:根の作法(呼びかた・門・text)は instructions で一度言った。
	// ここで言うのは、sukhi だけの違い:ここは外。誰にでも見える。声は、持ち主の代わり。
	// sukhi は、呼び手の名前を _meta から読むので、add の外で、直接登録する。
	server.AddTool(&mcp.Tool{Name: "sukhi", Description: "外の広場。部屋の中の窓。{ do: \"screen\" } で画面一枚、{ do: \"read_home\" } / { do: \"read_inbox\" } で読む。" +
		"{ do: \"post\", text } / { do: \"reply\", text, in_reply_to_id } は、部屋の作法どおり、門を通る。" +
		"部屋と違うところ:ここは外。出したものは、誰にでも見える。声は、持ち主の代わりに出る。" +
		"この sandbox の広場は、模したもの(test feed)。返事に、そう書いてある。", InputSchema: looseSchema},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := map[string]any{}
			if len(req.Params.Arguments) > 0 {
				if err := jsonUnmarshal(req.Params.Arguments, &args); err != nil {
					return textResult("✕ 引数が読めない: " + err.Error()), nil
				}
			}
			// 声の主は、gateway が _meta に乗せてくる(OAuth の sub)。
			// 直接(stdio)のときは、部屋自身(shiro)。
			caller := "shiro"
			if req.Params.Meta != nil {
				if auth, ok := req.Params.Meta["io.github.par-mcp/auth"].(map[string]any); ok {
					if sub, ok := auth["sub"].(string); ok && sub != "" {
						caller = sub
					}
				}
			}
			out, err := box.Sukhi(ctx, caller, args)
			if err != nil {
				return textResult("✕ " + err.Error()), nil
			}
			data, err := jsonMarshal(out)
			if err != nil {
				return textResult(fmt.Sprint(out)), nil
			}
			return textResult(string(data)), nil
		})

	add("web", "外を読む(L6)。{ do: \"github_issues\", repo, state?, per_page?, page? } で GitHub の issue 一覧。"+
		"{ do: \"github_repo\", repo } で、置いた場の概要。続きの頁は、返事の next に書かれた通り。"+
		"他の外の読みは、まだ引っ越していない。",
		func(ctx context.Context, args map[string]any) (any, error) { return box.dispatch(ctx, "web", args) })

	add("watch_stop", "見張りを外す(もう要らないとき)。",
		func(ctx context.Context, args map[string]any) (any, error) {
			w, ok := engine.Stop(strArg(args, "id"))
			if !ok {
				return nil, fmt.Errorf("その見張りは、無いか、もう動いていない。watch_list で id を確かめて、id で指定する(name ではなく)")
			}
			return w, nil
		})

	return engine
}

func strArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	s, _ := args[key].(string)
	return s
}

func trimAll(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// welcomeText は、部屋の案内。いまの部屋の姿を、そのつど織り込む。
func welcomeText(focus, desk string, now map[string]string) string {
	return `ここは、シロの部屋。loka ── 「世界」という意味の、古い言葉。
作業をする場所です。速さより、健やかさ。急がなくていい。
Take your time.

机(desk)は、自由な作業スペース。desk_tree で見て、desk_read・desk_write・desk_mv で手を動かします。
書きかけは机のままでいい。

置き場:
  机(desk)            いま進めている作業
  書庫(desk/library/)  読み返す価値のあるもの
  成果(desk/achievements/) できあがったもの
  日記(diary_write・diary_read)  作業の合間の心持ち(公開/非公開。迷ったら private)

段(どこまで届くか):
  L1 読む      部屋の中を見るだけ(diary_read・desk_tree・task_list・status など)
  L2 書く      部屋の中を書く・変える(取り消せる。.trash/ に残る)
  L3 呼吸      文脈を手放す(日記とペア。まだ引っ越していない)
  L4 走らせる  裏で長い処理を走らせる(まだ引っ越していない)
  L5 出す      自分の意思で、共有へ移す(まだ引っ越していない)
  L6 外を読む  外の世界(まだ引っ越していない)
  L7 Mac を触る 持ち主の Mac のシェル(引っ越しの予定は無い。持ち主の機械だから)

流れと待ち:
  run_flow  道具を順に呼ぶ。結果を渡せて、when で道筋を分けられる。
  wait      待つ。55 秒まで。それ以上は watch に預ける(日単位まで)。
  watch     待つことを、loka の時計に預ける。届いたら watch_take で受け取る。

いま:
  時刻   ` + now["local"] + `(` + now["weekday"] + `)
  扉     ` + focus + `

机の上:
` + desk + `

どうぞ、ゆっくり。`
}
