package main

// 道具の取り次ぎ。見える道具は 13 個(docs/world-design.md §6)。
// 家族ごとに一つ、動作は do で選ぶ。schema は固く(enum と required)、
// 断り文は次の一手を名指す。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"loka/world/internal/craft"
	"loka/world/internal/gate"
	"loka/world/internal/macdoor"
	"loka/world/internal/sukhi"
	"loka/world/internal/world"
)

// in は、どの道具の引数も受ける袋。使わない欄は無視する。
type in struct {
	Kodama     string         `json:"kodama"`
	Do         string         `json:"do"`
	Project    string         `json:"project"`
	Where      string         `json:"where"`
	Next       string         `json:"next"`
	Text       string         `json:"text"`
	Source     string         `json:"source"`
	Sure       string         `json:"sure"`
	Q          string         `json:"q"`
	Limit      int            `json:"limit"`
	Content    string         `json:"content"`
	ID         string         `json:"id"`
	WithDone   bool           `json:"with_done"`
	Prompt     string         `json:"prompt"`
	Answer     string         `json:"answer"`
	KeepDays   int            `json:"keep_days"`
	Recalled   string         `json:"recalled"`
	Grade      string         `json:"grade"`
	Path       string         `json:"path"`
	Depth      int            `json:"depth"`
	To         string         `json:"to"`
	Who        string         `json:"who"`
	Word       string         `json:"word"`
	Note       string         `json:"note"`
	Hash       string         `json:"hash"`
	Visibility string         `json:"visibility"`
	StatusID   string         `json:"status_id"`
	Name       string         `json:"name"`
	Args       map[string]any `json:"args"`
	Probe      string         `json:"probe"`
	Until      string         `json:"until"`
	Every      int            `json:"every"`
	Days       int            `json:"days"`
	Seconds    int            `json:"seconds"`
	Cmd        string         `json:"cmd"`
	Cwd        string         `json:"cwd"`
	Reason     string         `json:"reason"`
	Timeout    int            `json:"timeout_seconds"`
}

// rig は、道具が触れるもの: 部屋の記録、二段の門、sukhi の声、Matrix のルーム、Mac の扉。
type rig struct {
	*world.World
	Gate   *gate.Gate
	Sukhi  *sukhi.Client
	Matrix *roomHand     // nil なら、この部屋に Matrix のルームは無い
	Mac    *macdoor.Door // nil なら、この部屋に Mac の扉は無い(stdio のとき)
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
	openWorld         bool // 部屋の外(sukhi)に触れる
	run               func(ctx context.Context, w *rig, a in) (any, error)
}

func tools() []tool {
	return []tool{
		{
			name: "welcome", title: "部屋の案内", readOnly: true,
			desc: "はじめてこの部屋に繋いだとき、まず呼ぶ。部屋の約束と道具の短い案内。最後に、いまの案件のしおりが来る。呼んだあと、対話の中にいるなら、あなたのユーザーに「loka を使いますか?」とたずね、返事を待つ。" +
				"時計や流れ(定期実行)から来たなら、do に morning・noon・night を入れて呼ぶと、その分のやることが並ぶ。",
			schema: schema(nil, prop{
				"do": enum("guide: 部屋の案内(既定) / morning: 朝の分(復習・やること・しおり) / noon: 昼の分(復習) / night: 夜の分(片づけ・体・しおり)",
					append([]string{"guide"}, world.Parts...)...),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
				if a.Do == "" || a.Do == "guide" {
					if a.Kodama == "" {
						return welcomeText + fmt.Sprintf(welcomeKodama, newKodamaName()), nil
					}
					return welcomeText, nil
				}
				return w.Rhythm(a.Do)
			},
		},
		{
			name: "shiori", title: "しおり",
			desc: "案件ごとに一行のしおり。「どこまでやったか」と「次に何をするか」。区切りのたびに set で挟む。いまの案件のしおりは、どの返事の最後にも添えられる。" +
				"get・list は読むだけ(L1)、set は書く(L2)。" +
				"say は、ほかのこだまへの言づて(to が無ければみんなへ)。次にそのこだまが呼んだ返事の終わりに届く。who は、部屋に来たこだまの一覧。",
			schema: schema([]string{"do"}, prop{
				"do":      enum("get: 案件のしおり(project が無ければ、いまの案件) / list: すべて / set: 挟む / say: こだまに言づて / who: こだまの一覧", "get", "list", "set", "say", "who"),
				"to":      str("say: 相手のこだまの名前(任意。無ければみんなへ)"),
				"text":    str("say: 言づて。200字まで"),
				"project": str("desk/<project> のフォルダー名(例: kakeibo)"),
				"where":   str("set: どこまでやったか。一行、120字まで"),
				"next":    str("set: 次に何をするか。一行、120字まで"),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
				switch a.Do {
				case "get":
					s, err := w.ShioriGet(a.Kodama, a.Project)
					if err == nil && s == nil {
						return "しおりはまだ無い。区切りで shiori の set を呼ぶ", nil
					}
					return s, err
				case "list":
					return w.ShioriList()
				case "set":
					return w.ShioriSet(a.Kodama, a.Project, a.Where, a.Next)
				case "say":
					if err := w.KodamaSay(a.Kodama, a.To, a.Text); err != nil {
						return nil, err
					}
					return "言づてを残した。相手が次に呼んだときに届く", nil
				case "who":
					return w.KodamaList()
				}
				return nil, badDo("shiori", a.Do, "get", "list", "set", "say", "who")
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
			run: func(ctx context.Context, w *rig, a in) (any, error) {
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
			run: func(ctx context.Context, w *rig, a in) (any, error) {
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
			run: func(ctx context.Context, w *rig, a in) (any, error) {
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
				"write は前のものを .trash/ へ移してから置く(消さない)。append は終わりに足すだけ(何人もが書く「ひろば」用。48KiB まで)。shared_drive/ へ置くのは「出す」ことなので、ここからは書けない(share の二段の門を通す)。tree・read は読むだけ(L1)、write・move は書く(L2)。",
			schema: schema([]string{"do"}, prop{
				"do":    enum("tree / read / write / append / move", "tree", "read", "write", "append", "move"),
				"path":  str("道(例: desk/kakeibo/plan.md)。tree では空なら部屋全体"),
				"depth": num("tree: 何段まで(既定 2)"),
				"text":  str("write: 置く中身 / append: 足す中身"),
				"to":    str("move: 行き先の道"),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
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
				case "append":
					if err := w.Room.Append(a.Path, a.Text); err != nil {
						return nil, err
					}
					return map[string]any{"appended": a.Path}, nil
				case "move":
					if err := w.Room.Move(a.Path, a.To); err != nil {
						return nil, err
					}
					return map[string]any{"moved": a.Path, "to": a.To}, nil
				}
				return nil, badDo("desk", a.Do, "tree", "read", "write", "append", "move")
			},
		},
		{
			name: "share", title: "共有へ出す",
			desc: "desk・library・achievements のファイルを、shared_drive(持ち主や人が見る場所)へ出す。出すのは L5 なので、二段の門を通る。" +
				"まず draft で下書きにする(何も動かさず、中身に鍵の形が無いかを確かめて、id と hash を返す)。返事を読んでから、同じ path と id・hash で accept を呼ぶと、一回だけ移る。" +
				"行き先は、場所の名前を shared_drive に替えた道(desk/kakeibo/a.md → shared_drive/kakeibo/a.md)。下書きは 15 分で切れる。",
			schema: schema([]string{"do", "path"}, prop{
				"do":   enum("draft: 下書き(検査だけ) / accept: 下書きのとおりに出す", "draft", "accept"),
				"path": str("出すファイルの道(例: achievements/kakeibo/report.md)"),
				"id":   str("accept: 下書きの返事にある id(pd_…)"),
				"hash": str("accept: 下書きの返事にある hash"),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
				switch a.Do {
				case "draft":
					_, dst, content, err := w.Room.ShareSource(a.Path)
					if err != nil {
						return nil, err
					}
					out, err := w.Gate.Draft(ctx, gate.Item{Tool: "share", Args: shareArgs(a.Path, content), Scan: []string{a.Path, string(content)}})
					if err != nil {
						return nil, err
					}
					return map[string]any{"from": a.Path, "to": dst, "gate": out}, nil
				case "accept":
					if a.ID == "" || a.Hash == "" {
						return nil, fmt.Errorf("accept には、下書きの返事にある id と hash が要る。まだなら do を draft にして呼ぶ")
					}
					_, _, content, err := w.Room.ShareSource(a.Path)
					if err != nil {
						return nil, err
					}
					if err := w.Gate.Accept("share", shareArgs(a.Path, content), a.ID, a.Hash); err != nil {
						return nil, err
					}
					dst, err := w.Room.Share(a.Path)
					if err != nil {
						return nil, err
					}
					return map[string]any{"shared": dst, "from": a.Path, "executed": true}, nil
				}
				return nil, badDo("share", a.Do, "draft", "accept")
			},
		},
		{
			name: "sukhi", title: "sukhi の声", openWorld: true,
			desc: "外の広場 sukhi。mentions は呼ばれたものを読む(L6)。post・reply は出す(L5)ので、二段の門を通る: " +
				"id と hash なしで呼ぶと下書き(本文を検査して、id と hash を返す。まだ出ない)。返事を読んでから、同じ text(と status_id・visibility)に id・hash を足して呼ぶと、一回だけ出る。" +
				"post の公開範囲は既定で unlisted。reply は元の投稿より広げない。下書きは 15 分で切れる。" +
				"room と say は、sukhi の Matrix の、持ち主とふたりのルーム。room は届いた便りを古い順に受け取る(受け取ったものは消える)。say はルームに話す(2000字まで)。" +
				"ルームは決めた顔ぶれだけの場所なので、門ではなく鍵の形の確かめだけを通る。知らない人がいるときと、暗号化が入ったときは話さない。" +
				"便りを待つなら、watch の wait か start で probe room を使う。" + sukhi.Manners,
			schema: schema([]string{"do"}, prop{
				"do":         enum("mentions: 呼ばれたもの / post: 置く / reply: 返す / room: ルームの便りを受け取る / say: ルームに話す", "mentions", "post", "reply", "room", "say"),
				"text":       str("post・reply: 出す言葉(500字まで) / say: 話す言葉(2000字まで)"),
				"status_id":  str("reply: 返す相手の投稿の id(mentions の status_id)"),
				"visibility": enum("post・reply: 公開範囲(任意)", sukhi.Visibilities...),
				"id":         str("二段め: 下書きの返事にある id(pd_…)"),
				"hash":       str("二段め: 下書きの返事にある hash"),
				"limit":      num("mentions: 何件まで(既定 10、最大 40) / room: 何通まで(既定 20、最大 50)"),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
				switch a.Do {
				case "mentions":
					return w.Sukhi.Mentions(ctx, a.Limit)
				case "room":
					return w.Matrix.take(w.World, a.Limit)
				case "say":
					return w.Matrix.say(ctx, a.Text)
				case "post", "reply":
					if err := w.Sukhi.Ready(); err != nil {
						return nil, err
					}
					if err := sukhi.CheckText(a.Text); err != nil {
						return nil, err
					}
					if err := sukhi.CheckVisibility(a.Visibility); err != nil {
						return nil, err
					}
					if a.Do == "reply" && strings.TrimSpace(a.StatusID) == "" {
						return nil, fmt.Errorf("reply には status_id が要る。mentions で、返す相手の status_id を見る")
					}
					op, args := sukhiArgs(a)
					if a.ID == "" && a.Hash == "" {
						out, err := w.Gate.Draft(ctx, gate.Item{Tool: op, Args: args, Text: a.Text})
						if err != nil {
							return nil, err
						}
						return map[string]any{"draft": args, "gate": out}, nil
					}
					if err := w.Gate.Accept(op, args, a.ID, a.Hash); err != nil {
						return nil, err
					}
					if a.Do == "post" {
						return w.Sukhi.Post(ctx, a.Text, a.Visibility)
					}
					return w.Sukhi.Reply(ctx, a.StatusID, a.Text, a.Visibility)
				}
				return nil, badDo("sukhi", a.Do, "mentions", "post", "reply", "room", "say")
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
			run: func(ctx context.Context, w *rig, a in) (any, error) {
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
			run:    func(ctx context.Context, w *rig, a in) (any, error) { return w.Tidy() },
		},
		{
			name: "craft", title: "道具を育てる",
			desc: "道具を育てる。試しの道具は desk/<project>/tools/<name>.star に Starlark で書く(desk の write で置く)。def run(args): を書き、返しは文字・数・真偽・list・dict。" +
				"道具の中で使えるのは read(path)・ls(path)・write(path, text)・now()・json だけで、道は desk/<project>/ からの相対。箱の外・tools/ には書けない。5 秒と歩数に上限がある。" +
				"try で試す(L2)。上げてほしくなったら propose で頼む(持ち主が窓口で本文を読んで上げる)。上がった道具は use で使う(L2)。list で一覧(L1)。",
			schema: schema([]string{"do"}, prop{
				"do":      enum("list: 試し・頼み中・上がった道具 / try: 試しの道具を動かす / propose: 上げてほしいと頼む / use: 上がった道具を動かす", "list", "try", "propose", "use"),
				"path":    str("try・propose: desk/<project>/tools/<name>.star"),
				"name":    str("use: 上がった道具の名前"),
				"project": str("use: どの案件の机で動かすか(desk/<project>)"),
				"args":    prop{"type": "object", "description": "try・use: run(args) に渡す引数"},
				"note":    str("propose: 何をする道具か・なぜ上げたいか。持ち主が読む(200字まで)"),
			}),
			run: func(ctx context.Context, w *rig, a in) (any, error) {
				switch a.Do {
				case "list":
					trials, err := w.CraftTrials()
					if err != nil {
						return nil, err
					}
					pending, err := w.CraftPending()
					if err != nil {
						return nil, err
					}
					promoted, err := w.CraftPromoted()
					return map[string]any{"trials": trials, "proposed": pending, "promoted": promoted}, err
				case "try":
					project, name, src, err := w.TrialSource(a.Path)
					if err != nil {
						return nil, err
					}
					return craft.Run(ctx, w.Room, w.Clock.Now, project, name, src, a.Args)
				case "propose":
					p, err := w.CraftPropose(a.Path, a.Note)
					if err != nil {
						return nil, err
					}
					return map[string]any{"proposed": p, "next": "持ち主が窓口で本文を読んで上げる。上がると、返事の終わりで知らされる。それまで本文を変えると、頼みは古くなる"}, nil
				case "use":
					if err := craft.ValidProject(a.Project); err != nil {
						return nil, err
					}
					src, p, err := w.PromotedSource(a.Name)
					if err != nil {
						return nil, err
					}
					r, err := craft.Run(ctx, w.Room, w.Clock.Now, a.Project, p.Name, src, a.Args)
					return r, err
				}
				return nil, badDo("craft", a.Do, "list", "try", "propose", "use")
			},
		},
		watchTool(),
		macTool(),
		pageTool(),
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
func register(s *mcp.Server, w *rig) {
	for _, t := range tools() {
		t := t
		t.schema["properties"].(prop)["kodama"] = str("このセッション(こだま)の名前。welcome で決めて、毎回添える。経過・しおり・言づてがこだまごとになる")
		destructive := false
		openWorld := t.openWorld
		s.AddTool(&mcp.Tool{
			Name:        t.name,
			Title:       t.title,
			Description: t.desc,
			InputSchema: t.schema,
			Annotations: &mcp.ToolAnnotations{Title: t.title, ReadOnlyHint: t.readOnly, DestructiveHint: &destructive, OpenWorldHint: &openWorld},
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return call(ctx, w, t, req.Params.Arguments), nil
		})
	}
}

func call(ctx context.Context, w *rig, t tool, raw json.RawMessage) *mcp.CallToolResult {
	var a in
	var result any
	var err error
	if len(raw) > 0 {
		if e := json.Unmarshal(raw, &a); e != nil {
			err = fmt.Errorf("引数を読めなかった: %v。%s の schema を見て、もう一度", e, t.name)
		}
	}
	if err == nil {
		var name string
		if name, err = world.KodamaName(a.Kodama); err == nil {
			a.Kodama = name
		}
	}
	if err == nil {
		result, err = t.run(ctx, w, a)
	}
	name, _ := world.KodamaName(a.Kodama) // 悪い名前は上で断っていて、記録には残さない
	wc, cerr := w.ObserveAs(name)

	var body string
	if err != nil {
		body = "断り: " + err.Error()
	} else if s, ok := result.(string); ok {
		body = s
	} else {
		// 読むのは住人なので、& や < を \u0026 にしない。
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		enc.Encode(result)
		body = strings.TrimRight(buf.String(), "\n")
	}

	structured := map[string]any{"world_context": wc}
	if err != nil {
		structured["error"] = err.Error()
	} else {
		structured["result"] = result
	}

	text := body
	if cerr == nil {
		text = wc.Head() + "\n\n" + body + "\n\n" + wc.Tail()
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

// shareArgs は、共有の下書きの引数。中身の sha256 を入れて、下書きのあとで中身が変わったら通さない。
func shareArgs(path string, content []byte) map[string]any {
	sum := sha256.Sum256(content)
	return map[string]any{"path": path, "content_sha256": hex.EncodeToString(sum[:])}
}

// sukhiArgs は、門に渡す内部の名前と引数(いまの部屋の sukhi_post・sukhi_reply と同じ形)。
func sukhiArgs(a in) (string, map[string]any) {
	args := map[string]any{"text": a.Text}
	if a.Visibility != "" {
		args["visibility"] = a.Visibility
	}
	if a.Do == "reply" {
		args["in_reply_to_id"] = a.StatusID
		return "sukhi_reply", args
	}
	return "sukhi_post", args
}
