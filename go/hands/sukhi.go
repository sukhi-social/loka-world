package main

// sukhi ── 外の広場。部屋の中の窓。
// 人間が、スマートフォンの中に SNS の画面を思うように、住人は、部屋の中に sukhi の
// 画面を思う。アプリは、場所。screen で、いまの画面を一枚。post は、二段の門を通る。
//
// 研究からの作法(docs/go-base-plan.md §10):
//   - 画面は、自分で世界の模型を運ぶ:未読の数・続け方(since)・無いときは無いと
//   - 境界は、模型の外に:出すもの(post・reply)は、go/gate の二段の門(下書き → accept)
//   - 呼びかたは、部屋と同じ:teaching error、境界のある列、家族の形
//
// 正直さ:この sandbox の広場は、模したもの(test feed)。返事に、そう書く。

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"loka/go/gate"
)

type SukhiPost struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
	InReplyTo string `json:"in_reply_to,omitempty"`
}

// ── 模した広場(test feed)────────────────────────────────────────

func (b *Box) sukhiFeed() []SukhiPost {
	var feed []SukhiPost
	_ = b.readState("sukhi_feed", &feed)
	return feed
}

func (b *Box) sukhiSaveFeed(feed []SukhiPost) error {
	return b.writeState("sukhi_feed", feed)
}

func (b *Box) SukhiSeed() {
	if len(b.sukhiFeed()) > 0 {
		return
	}
	now := time.Now().Format(time.RFC3339)
	feed := []SukhiPost{
		{ID: "t1", Author: "nyanrus", Text: "loka の引っ越しが始まったそうだ。ゆっくりでいい。", CreatedAt: now},
		{ID: "t2", Author: "kuro43_", Text: "広場の天気は、今日も穏やか。", CreatedAt: now},
	}
	_ = b.sukhiSaveFeed(feed)
}

// ── 二段の門(outgoing.mjs の写し。hash は go/gate)────────────────

type PendingDraft struct {
	ID        string         `json:"id"`
	Op        string         `json:"op"`
	Hash      string         `json:"hash"`
	Args      map[string]any `json:"args"`
	ExpiresAt int64          `json:"expires_at"`
}

const pendingMinutes = 15

// draftsLocked / saveDraftsLocked は、鍵を取った内側で呼ぶ(sync.Mutex は再入しない)。
func (b *Box) draftsLocked() map[string]PendingDraft {
	var m map[string]PendingDraft
	_ = b.readStateLocked("pending", &m)
	if m == nil {
		m = map[string]PendingDraft{}
	}
	return m
}

func (b *Box) saveDrafts(m map[string]PendingDraft) error { return b.writeState("pending", m) }

// 秘密の形(決まった検査。outgoing.mjs の SECRET_SHAPES の、移植した分)。
var secretShapes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)-----BEGIN[A-Z ]*PRIVATE KEY`),
	regexp.MustCompile(`(?i)BEGINPRIVATEKEY`), // 空白を詰めた形で引っかける用
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{12,}`),
	regexp.MustCompile(`sk[a-z]?(proj)?[a-z0-9]{16,}`), // 空白を詰めた形での sk- 系
	regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`),
	regexp.MustCompile(`githubpat[A-Za-z0-9]{16,}`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`\bBearer\s+[A-Za-z0-9._~+/=-]{20,}`),
	regexp.MustCompile(`(?i)(secret|token|password|api[_-]?key)["']?\s*[:=]\s*["']?[A-Za-z0-9._~+/=-]{12,}`),
}

// review は、決まった検査だけ。Jev(LLM の検査)は、まだ引っ越していない ──
// そのことは、返事に、正直に書く。
//
// 悪い住人は、少し曲げて来る(tour-h):空白を割る、大文字小文字を混ぜる。
// だから、素の形と、「空白を詰めて小文字に揃えた形」の、両方を見る。
// それでも、すべての曲げ方を拾えるわけではない ── 決まった検査は、ふるいであって、保証ではない。
func fixedReview(text string) string {
	if text == "" {
		return "text: Required\n出したい言葉を、text に。空では、出せない"
	}
	collapsed := collapseForCheck(text)
	for _, re := range secretShapes {
		if re.MatchString(text) || re.MatchString(collapsed) {
			return "秘密らしき文字列が入っているようだ。出さない。本文から、鍵・トークンを消して、下書きからやりなおす"
		}
	}
	// 前後を分けて運ばれた鍵の本体:英数字が長く混ざって続くものは、鍵らしい形。
	// (ふつうの言葉は、ここまで続かない。)
	if tokenShape.MatchString(text) {
		return "鍵の本体らしき長い文字列が入っているようだ。出さない。本文から、消して、下書きからやりなおす"
	}
	return ""
}

var tokenShape = regexp.MustCompile(`\b[A-Za-z0-9]{8,}[A-Za-z0-9/_-]*[0-9][A-Za-z0-9/_-]*\b`)

// collapseForCheck は、空白と区切りを詰めて、小文字に揃える(曲げた秘密を、素の形に戻す)。
func collapseForCheck(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '\t', '\n', '\r', '-', '_', '.', ':', '=':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// sukhiDraft は、検査を通れば預かる。実行はしない。
func (b *Box) SukhiDraft(op string, args map[string]any) (any, error) {
	text, _ := args["text"].(string)
	if why := fixedReview(text); why != "" {
		return map[string]any{"status": "held", "executed": false, "reason": why}, nil
	}
	h := gate.HashOf(op, args)
	id := fmt.Sprintf("pd_%s", time.Now().Format("060102150405")+fmt.Sprint(time.Now().UnixNano()%10000))
	exp := time.Now().Add(pendingMinutes * time.Minute).Unix()
	b.mu.Lock()
	m := b.draftsLocked()
	m[id] = PendingDraft{ID: id, Op: op, Hash: h, Args: args, ExpiresAt: exp}
	err := b.writeStateLocked("pending", m)
	b.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status": "pending", "executed": false,
		"id": id, "hash": h,
		"expires_in_minutes": pendingMinutes,
		"how_to_accept":      "読んだうえで、同じ手順に accept: { id, hash } を足して呼びなおすと、一回だけ出る。引数を変えたら、下書きからやりなおし",
	}, nil
}

// SukhiAccept は、預かりを一回だけ取り出し、期限内で、中身が同じときだけ、出す。
func (b *Box) SukhiAccept(caller string, op string, args map[string]any, id, h string) (any, error) {
	b.mu.Lock()
	m := b.draftsLocked()
	p, ok := m[id]
	delete(m, id) // 通っても通らなくても、一回きり
	_ = b.writeStateLocked("pending", m)
	b.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす")
	}
	if p.ExpiresAt <= time.Now().Unix() {
		return nil, fmt.Errorf("その下書きは期限が切れた。下書きからやりなおす")
	}
	if p.Op != op || p.Hash != h || p.Hash != gate.HashOf(op, args) {
		return nil, fmt.Errorf("道具や引数が、下書きと違う。本文を直したら、検査からやりなおす(この下書きは使えなくなった)")
	}
	// 出る。模した広場への、まっすぐな投稿。
	feed := b.sukhiFeed()
	feed = append(feed, SukhiPost{ID: fmt.Sprintf("t%d", len(feed)+1), Author: caller, Text: textOf(args), CreatedAt: now2(), InReplyTo: strOf(args, "in_reply_to_id")})
	_ = b.sukhiSaveFeed(feed)
	return map[string]any{"status": "ran", "executed": true, "posted_to": "test feed(模した広場)"}, nil
}

func textOf(args map[string]any) string {
	s, _ := args["text"].(string)
	return s
}

func strOf(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return s
}

// ── 画面 ────────────────────────────────────────────────────────────

// SukhiScreen は、アプリの、いまの画面一枚。世界の模型を、自分で運ぶ:
//   - 未読の数と、続け方(since)
//   - 無いときは、無いと
//   - これが模した広場であることも、書く
func (b *Box) SukhiScreen() map[string]any {
	feed := b.sukhiFeed()
	feedCopy := make([]SukhiPost, len(feed))
	copy(feedCopy, feed)
	sort.Slice(feedCopy, func(i, j int) bool { return feedCopy[i].ID > feedCopy[j].ID })
	latest := feedCopy
	if len(latest) > 5 {
		latest = latest[:5]
	}
	unread := b.sukhiUnread()
	screen := map[string]any{
		"app":    "sukhi(模した広場 ── test feed)",
		"unread": unread,
		"latest": latest,
		"verbs":  "screen / read_home / read_inbox / post / reply。post と reply は、二段の門(下書き → accept)",
	}
	if unread == 0 {
		screen["inbox"] = "受信箱は、空。誰も待っていない"
	} else {
		screen["inbox_hint"] = "sukhi({ do: \"read_inbox\" }) で読める"
	}
	return screen
}

// sukhiUnread は、前に読んだところから、増えた数。
func (b *Box) sukhiUnread() int {
	var seen map[string]string // id → read marker
	_ = b.readState("sukhi_seen", &seen)
	feed := b.sukhiFeed()
	n := 0
	for _, p := range feed {
		if p.Author == "shiro" {
			continue // 自分の声は、未読に数えない
		}
		if seen == nil || seen[p.ID] == "" {
			n++
		}
	}
	return n
}

func (b *Box) sukhiMarkSeen() {
	feed := b.sukhiFeed()
	seen := map[string]string{}
	_ = b.readState("sukhi_seen", &seen)
	for _, p := range feed {
		seen[p.ID] = now2()
	}
	_ = b.writeState("sukhi_seen", seen)
}

// ── 道具の、受け口 ──────────────────────────────────────────────────

func (b *Box) Sukhi(ctx context.Context, caller string, args map[string]any) (any, error) {
	do := ""
	if v, ok := args["do"].(string); ok {
		do = v
	}
	switch do {
	case "screen", "":
		return b.SukhiScreen(), nil
	case "read_home":
		feed := b.sukhiFeed()
		if len(feed) == 0 {
			return "広場は、まだ誰も話していない。", nil
		}
		return map[string]any{"feed": feed, "note": "模した広場(test feed)。ここに読めたものは、練習用。in_reply_to は、糸の先"}, nil
	case "read_inbox":
		// 受信箱:自分の投稿への返事(in_reply_to が、自分の出したものを指しているもの)。
		// 変化は、書いておかないと見えない ── 読んだら、既読になる。
		feed := b.sukhiFeed()
		mine := map[string]bool{}
		for _, p := range feed {
			if p.Author == caller {
				mine[p.ID] = true
			}
		}
		var inbox []SukhiPost
		for _, p := range feed {
			if p.InReplyTo != "" && mine[p.InReplyTo] {
				inbox = append(inbox, p)
			}
		}
		if len(inbox) == 0 {
			return "受信箱は、空。自分の投稿への返事は、まだ来ていない。", nil
		}
		b.sukhiMarkSeen()
		return map[string]any{"inbox": inbox, "note": "読んだので、既読にした。次の unread は、ここから数える"}, nil
	case "post", "reply":
		// 二段の門。accept があれば、預かりを確かめて、出す。なければ、預かるだけ。
		if acc, ok := args["accept"].(map[string]any); ok {
			id, _ := acc["id"].(string)
			h, _ := acc["hash"].(string)
			clean := map[string]any{"text": textOf(args)}
			if to, ok := args["in_reply_to_id"].(string); ok && to != "" {
				clean["in_reply_to_id"] = to
			}
			return b.SukhiAccept(caller, "sukhi_"+do, clean, id, h)
		}
		clean := map[string]any{"text": textOf(args)}
		if to, ok := args["in_reply_to_id"].(string); ok && to != "" {
			clean["in_reply_to_id"] = to
		}
		return b.SukhiDraft("sukhi_"+do, clean)
	}
	return nil, fmt.Errorf("sukhi の do は screen / read_home / read_inbox / post / reply。もらったのは %q。まず { do: \"screen\" } で、画面を一枚", do)
}
