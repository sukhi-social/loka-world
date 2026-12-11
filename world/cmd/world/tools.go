package main

// 道具の取り次ぎ。見える道具は 8 つ(docs/world-design.md §6)。
// 家族ごとに一つ、動作は do で選ぶ。schema は固く(enum と required)、
// 断り文は次の一手を名指す。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"loka/world/internal/world"
)

// in は、どの道具の引数も受ける袋。使わない欄は無視する。
type in struct {
	Do       string `json:"do"`
	Project  string `json:"project"`
	Where    string `json:"where"`
	Next     string `json:"next"`
	Text     string `json:"text"`
	Source   string `json:"source"`
	Sure     string `json:"sure"`
	Q        string `json:"q"`
	Limit    int    `json:"limit"`
	Content  string `json:"content"`
	ID       string `json:"id"`
	WithDone bool   `json:"with_done"`
	Prompt   string `json:"prompt"`
	Answer   string `json:"answer"`
	KeepDays int    `json:"keep_days"`
	Recalled string `json:"recalled"`
	Grade    string `json:"grade"`
	Path     string `json:"path"`
	Depth    int    `json:"depth"`
	To       string `json:"to"`
	Who      string `json:"who"`
	Word     string `json:"word"`
	Note     string `json:"note"`
}

type prop = map[string]any

func str(desc string) prop { return prop{"type": "string", "description": desc} }
func num(desc string) prop { return prop{"type": "integer", "description": desc} }
func enum(desc string, vals ...string) prop {
	return prop{"type": "string", "description": desc, "enum": vals}
}

func schema(required []string, props prop) prop {
	s := prop{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

type tool struct {
	name, title, desc string
	schema            prop
	readOnly          bool
	run               func(w *world.World, a in) (any, error)
}

func tools() []tool {
	return []tool{
		{
			name: "welcome", title: "部屋の案内", readOnly: true,
			desc:   "はじめてこの部屋に繋いだとき、まず呼ぶ。部屋の約束と道具の短い案内。最後に、いまの案件のしおりが来る。呼んだあと、対話の中にいるなら、あなたのユーザーに「loka を使いますか?」とたずね、返事を待つ。",
			schema: schema(nil, prop{}),
			run:    func(w *world.World, a in) (any, error) { return welcomeText, nil },
		},
		{
			name: "shiori", title: "しおり",
			desc: "案件ごとに一行のしおり。「どこまでやったか」と「次に何をするか」。区切りのたびに set で挟む。いまの案件のしおりは、どの返事の最後にも添えられる。" +
				"get・list は読むだけ(L1)、set は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":      enum("get: 案件のしおり(project が無ければ、いまの案件) / list: すべて / set: 挟む", "get", "list", "set"),
				"project": str("desk/<project> のフォルダー名(例: kakeibo)"),
				"where":   str("set: どこまでやったか。一行、120字まで"),
				"next":    str("set: 次に何をするか。一行、120字まで"),
			}),
			run: func(w *world.World, a in) (any, error) {
				switch a.Do {
				case "get":
					s, err := w.ShioriGet(a.Project)
					if err == nil && s == nil {
						return "しおりはまだ無い。区切りで shiori の set を呼ぶ", nil
					}
					return s, err
				case "list":
					return w.ShioriList()
				case "set":
					return w.ShioriSet(a.Project, a.Where, a.Next)
				}
				return nil, badDo("shiori", a.Do, "get", "list", "set")
			},
		},
		{
			name: "note", title: "記録",
			desc: "いつ・どこから・どれくらい確かか、を添えて残す記録。add は source(出どころ)と sure(確かさ)が要る。確かめていないことは sure を「わからない」にして書けばいい。減点はしない。" +
				"find は読むだけ(L1)、add は書く(L2)。記録は消さない。考えが変わったら、新しい記録を足す。",
			schema: schema([]string{"do"}, prop{
				"do":      enum("add: 残す / find: さがす", "add", "find"),
				"text":    str("add: 残すこと"),
				"source":  str("add: 出どころ。URL・本・人・「自分で試した」・「自分の推測」など"),
				"sure":    enum("add: 確かさ", world.SureLevels...),
				"project": str("案件のフォルダー名(任意)"),
				"q":       str("find: さがす言葉(無ければ新しいものから)"),
				"limit":   num("find: 何件まで(既定 10、最大 50)"),
			}),
			run: func(w *world.World, a in) (any, error) {
				switch a.Do {
				case "add":
					return w.NoteAdd(a.Text, a.Source, a.Sure, a.Project)
				case "find":
					notes, total, err := w.NoteFind(a.Q, a.Project, a.Limit)
					return map[string]any{"notes": notes, "matched": total}, err
				}
				return nil, badDo("note", a.Do, "add", "find")
			},
		},
		{
			name: "task", title: "やること",
			desc: "やること。足した・はじめた・終えた時刻を残す。はじめるときに start、終えたら done。estimate は、似た作業に実際にかかった時間を並べる(見積もりは短くなりがちなので、決める前に呼ぶ)。" +
				"list・estimate は読むだけ(L1)、add・start・done は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":        enum("add / start / done / list / estimate", "add", "start", "done", "list", "estimate"),
				"content":   str("add・estimate: やることを一行で"),
				"project":   str("add: 案件のフォルダー名(任意)"),
				"id":        str("start・done: やることの id(例: t3)"),
				"with_done": prop{"type": "boolean", "description": "list: 終わったものも見せる"},
			}),
			run: func(w *world.World, a in) (any, error) {
				switch a.Do {
				case "add":
					return w.TaskAdd(a.Content, a.Project)
				case "start":
					return w.TaskStart(a.ID)
				case "done":
					return w.TaskDone(a.ID)
				case "list":
					return w.TaskList(a.WithDone)
				case "estimate":
					return w.TaskEstimate(a.Content)
				}
				return nil, badDo("task", a.Do, "add", "start", "done", "list", "estimate")
			},
		},
		{
			name: "review", title: "復習の札",
			desc: "間をあけて思い出すための札。due は期限の来た札の問いだけを見せる。recall で思い出せたことを書くと、はじめて答えが見える。答えとくらべて grade で自己採点すると、次の日が決まる。" +
				"間隔は keep_days(覚えておきたい日数)に合わせて決まる。due・list は読むだけ(L1)、add・recall・grade は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":        enum("add / due / recall / grade / list", "add", "due", "recall", "grade", "list"),
				"prompt":    str("add: 問い"),
				"answer":    str("add: 答え"),
				"source":    str("add: 出どころ(任意)"),
				"keep_days": num("add: 覚えておきたい日数(既定 30)"),
				"id":        str("recall・grade: 札の id(例: r2)"),
				"recalled":  str("recall: 答えを見る前に、思い出せたこと"),
				"grade":     enum("grade: 自己採点", world.Grades...),
			}),
			run: func(w *world.World, a in) (any, error) {
				switch a.Do {
				case "add":
					return w.ReviewAdd(a.Prompt, a.Answer, a.Source, a.KeepDays)
				case "due":
					return w.ReviewDue()
				case "recall":
					return w.ReviewRecall(a.ID, a.Recalled)
				case "grade":
					return w.ReviewGrade(a.ID, a.Grade)
				case "list":
					return w.ReviewList()
				}
				return nil, badDo("review", a.Do, "add", "due", "recall", "grade", "list")
			},
		},
		{
			name: "desk", title: "机と書庫",
			desc: "部屋のファイル。道は desk/・library/・achievements/・shared_drive/ のどれかから始める。案件は desk/<project>/、案件をまたぐ参考は library/、できあがったら achievements/。" +
				"write は前のものを .trash/ へ移してから置く(消さない)。shared_drive/ へ置くのは「出す」ことなので、まだここからは書けない。tree・read は読むだけ(L1)、write・move は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":    enum("tree / read / write / move", "tree", "read", "write", "move"),
				"path":  str("道(例: desk/kakeibo/plan.md)。tree では空なら部屋全体"),
				"depth": num("tree: 何段まで(既定 2)"),
				"text":  str("write: 置く中身"),
				"to":    str("move: 行き先の道"),
			}),
			run: func(w *world.World, a in) (any, error) {
				now := w.Clock.Now()
				switch a.Do {
				case "tree":
					es, err := w.Room.Tree(a.Path, a.Depth)
					if err == nil && len(es) == 0 {
						return "まだ何も無い。今日は、ここから始まる", nil
					}
					return es, err
				case "read":
					text, trunc, err := w.Room.Read(a.Path)
					if err != nil {
						return nil, err
					}
					out := map[string]any{"path": a.Path, "text": text}
					if trunc {
						out["truncated"] = true
						out["note"] = "長いので、はじめの 64KiB で打ち切った"
					}
					return out, nil
				case "write":
					prev, err := w.Room.Write(a.Path, a.Text, now)
					if err != nil {
						return nil, err
					}
					out := map[string]any{"wrote": a.Path}
					if prev != "" {
						out["previous_to_trash"] = prev
					}
					return out, nil
				case "move":
					if err := w.Room.Move(a.Path, a.To); err != nil {
						return nil, err
					}
					return map[string]any{"moved": a.Path, "to": a.To}, nil
				}
				return nil, badDo("desk", a.Do, "tree", "read", "write", "move")
			},
		},
		{
			name: "body", title: "体のひとこと",
			desc: "体のひとことを、時刻つきで置く。減っていくメーターではなく、本人(またはシロ)のひとこと。いちばん新しいものが、どの返事にも添えられる。get は読むだけ(L1)、say は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":   enum("say / get", "say", "get"),
				"who":  str("say: だれのひとことか(例: シロ・ひなた)。無ければ「住人」"),
				"word": enum("say: ひとこと", world.BodyWords...),
				"note": str("say: ことばにしにくいことがあれば(任意)"),
			}),
			run: func(w *world.World, a in) (any, error) {
				switch a.Do {
				case "say":
					return w.BodySay(a.Who, a.Word, a.Note)
				case "get":
					b, err := w.BodyLatest()
					if err == nil && b == nil {
						return "まだひとことは無い", nil
					}
					return b, err
				}
				return nil, badDo("body", a.Do, "say", "get")
			},
		},
		{
			name: "tidy", title: "夜の片づけ", readOnly: true,
			desc:   "一日の終わりに、古いしおり・確かめていない記録・長く開いたままのやること・遅れた復習を見渡す。提案するだけで、何も消さない・変えない(L1)。",
			schema: schema(nil, prop{}),
			run:    func(w *world.World, a in) (any, error) { return w.Tidy() },
		},
	}
}

func badDo(name, got string, want ...string) error {
	if got == "" {
		return fmt.Errorf("%s には do が要る。%s のどれか", name, strings.Join(want, "・"))
	}
	return fmt.Errorf("%s の do は %s のどれか。もらったのは %q", name, strings.Join(want, "・"), got)
}

// register は、道具を server に並べる。どの返事にも world_context を添える:
// 時刻と経過を「はじめ」に、しおりを「終わり」に。
func register(s *mcp.Server, w *world.World) {
	for _, t := range tools() {
		t := t
		destructive := false
		s.AddTool(&mcp.Tool{
			Name:        t.name,
			Title:       t.title,
			Description: t.desc,
			InputSchema: t.schema,
			Annotations: &mcp.ToolAnnotations{Title: t.title, ReadOnlyHint: t.readOnly, DestructiveHint: &destructive, OpenWorldHint: &destructive},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return call(w, t, req.Params.Arguments), nil
		})
	}
}

func call(w *world.World, t tool, raw json.RawMessage) *mcp.CallToolResult {
	var a in
	var result any
	var err error
	if len(raw) > 0 {
		if e := json.Unmarshal(raw, &a); e != nil {
			err = fmt.Errorf("引数を読めなかった: %v。%s の schema を見て、もう一度", e, t.name)
		}
	}
	if err == nil {
		result, err = t.run(w, a)
	}
	ctx, cerr := w.Observe()

	var body string
	if err != nil {
		body = "断り: " + err.Error()
	} else if s, ok := result.(string); ok {
		body = s
	} else {
		b, _ := json.MarshalIndent(result, "", " ")
		body = string(b)
	}

	structured := map[string]any{"world_context": ctx}
	if err != nil {
		structured["error"] = err.Error()
	} else {
		structured["result"] = result
	}

	text := body
	if cerr == nil {
		text = ctx.Head() + "\n\n" + body + "\n\n" + ctx.Tail()
	} else {
		structured["world_context_error"] = cerr.Error()
		text = body + "\n\n(いまの時刻と記録を読めなかった: " + cerr.Error() + ")"
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: text}},
		StructuredContent: structured,
		IsError:           err != nil,
	}
}
