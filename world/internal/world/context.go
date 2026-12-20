package world

import (
	"fmt"
	"strings"

	"loka/world/internal/clock"
)

// Context は、どの返事にも添える world_context。
// 長い文脈は、はじめと終わりがいちばん効く。だから、時刻と経過を「はじめ」に、
// しおりを「終わり」に置く。
type Context struct {
	Kodama      string       `json:"kodama,omitempty"`
	Others      []KodamaView `json:"other_kodama,omitempty"`
	Letters     []LetterView `json:"letters,omitempty"`
	LettersMore int          `json:"letters_more,omitempty"`
	Now         clock.Now    `json:"now"`
	Visit       Visit        `json:"visit"`
	Shiori      *ShioriView  `json:"shiori,omitempty"`
	ReviewsDue  int          `json:"reviews_due"`
	OpenTasks   int          `json:"open_tasks"`
	Body        *BodyView    `json:"body,omitempty"`
	Peeks       []PeekView   `json:"peeks,omitempty"`      // 人の窓口からのぞかれたこと(まだ知らせていないもの)
	PeeksMore   int          `json:"peeks_more,omitempty"` // 知らせきれなかった数
	Promoted    []string     `json:"promoted,omitempty"`   // 持ち主が上げた道具(まだ知らせていないもの)
	Watches     []WatchReady `json:"watches,omitempty"`    // 受け取りを待っている見張り
	Room        *RoomNote    `json:"room,omitempty"`       // Matrix のふたりのルームの便り
}

// Observe は、名乗らない呼びを記録して、world_context を組む。
func (w *World) Observe() (Context, error) { return w.ObserveAs("") }

// ObserveAs は、こだま name の呼びを記録して、world_context を組む。道具の呼びごとに一度だけ呼ぶ。
// 経過・いまの案件・知らせの読んだ位置は、こだまごと。ほかはみんなで同じもの。
func (w *World) ObserveAs(name string) (Context, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadKodama()
	if err != nil {
		return Context{}, err
	}
	var k *kodamaState
	var v Visit
	if name == "" {
		if v, err = w.touch(); err != nil {
			return Context{}, err
		}
	} else {
		if k, err = w.joinLocked(all, name); err != nil {
			return Context{}, err
		}
		v = w.step(&k.Visits)
	}
	c := Context{Kodama: name, Now: clock.Describe(w.now(), w.Loc), Visit: v, OpenTasks: w.openTaskCount()}
	c.Others = w.othersLocked(all, name, kodamaNearby)
	if sh, err := w.loadShiori(); err == nil {
		current := sh.Current
		if k != nil && k.Current != "" {
			current = k.Current
		}
		if s, ok := sh.Projects[current]; ok {
			view := w.view(s)
			c.Shiori = &view
		}
	}
	if due, err := w.dueLocked(); err == nil {
		c.ReviewsDue = len(due)
	}
	if b, err := w.bodyLatestLocked(); err == nil {
		c.Body = b
	}
	var peeks, crafts *int
	if k != nil {
		peeks, crafts = &k.PeeksSeen, &k.CraftsSeen
	}
	if ps, more, err := w.unseenPeeksLocked(peeks); err == nil {
		c.Peeks, c.PeeksMore = ps, more
	}
	if names, err := w.unseenPromotionsLocked(crafts); err == nil {
		c.Promoted = names
	}
	if ready, err := w.readyWatchesLocked(); err == nil {
		c.Watches = ready
	}
	if n, err := w.roomNoteLocked(); err == nil {
		c.Room = n
	}
	if k == nil {
		return c, nil
	}
	if c.Letters, c.LettersMore, err = w.lettersLocked(name, k); err != nil {
		return Context{}, err
	}
	return c, w.writeJSON(kodamaFile, all, false)
}

// Head は、返事のはじめに置く一行。
func (c Context) Head() string {
	line := fmt.Sprintf("いま: %s(%s)%s・%s", c.Now.Local, c.Now.Weekday, c.Now.TimeZone, c.Now.PartOfDay)
	switch {
	case c.Visit.First:
		line += " / はじめての作業"
	case c.Visit.SinceLastSession != nil:
		line += fmt.Sprintf(" / 前回の作業から%s(この作業をはじめて%s)", c.Visit.SinceLastSession.Text, c.Visit.SessionLength)
	default:
		line += fmt.Sprintf(" / この作業をはじめて%s", c.Visit.SessionLength)
	}
	if c.Kodama != "" {
		line += " / こだま: " + c.Kodama
	}
	return line
}

// Tail は、返事の終わりに置く数行。
func (c Context) Tail() string {
	var b strings.Builder
	if c.Body != nil {
		fmt.Fprintf(&b, "体: %sが「%s」(%s)", c.Body.Who, c.Body.Word, c.Body.Ago)
		if c.Body.Stale {
			b.WriteString("。いまは変わっているかも")
		}
		if c.Body.Hint != "" && !c.Body.Stale {
			b.WriteString("。" + c.Body.Hint)
		}
		b.WriteString("\n")
	}
	for _, p := range c.Peeks {
		fmt.Fprintf(&b, "窓口: 持ち主が %s を見た(理由: %s、%s)\n", p.Path, p.Reason, p.Ago)
	}
	if c.PeeksMore > 0 {
		fmt.Fprintf(&b, "窓口: ほかに %d 回のぞかれている\n", c.PeeksMore)
	}
	for _, n := range c.Promoted {
		fmt.Fprintf(&b, "窓口: 持ち主が道具 %s を上げた。craft の use で使える\n", n)
	}
	for i, x := range c.Watches {
		if i == 3 {
			fmt.Fprintf(&b, "見張り: ほかに %d 件が届いている。watch の list で見る\n", len(c.Watches)-3)
			break
		}
		word := map[string]string{"fired": "届いた", "expired": "期限が来た", "failed": "止まった"}[x.State]
		fmt.Fprintf(&b, "見張り: 「%s」が%s。watch の take(id %s)で受け取る\n", x.Name, word, x.ID)
	}
	if c.Room != nil {
		b.WriteString(c.Room.line() + "\n")
	}
	for _, l := range c.Letters {
		to := "あなた"
		if l.To == "" {
			to = "みんな"
		}
		fmt.Fprintf(&b, "言づて: %s から%sへ「%s」(%s)\n", l.From, to, l.Text, l.Ago)
	}
	if c.LettersMore > 0 {
		fmt.Fprintf(&b, "言づて: ほかに %d 通。次の返事で届く\n", c.LettersMore)
	}
	if len(c.Others) > 0 {
		var xs []string
		for _, o := range c.Others[:min(len(c.Others), kodamaShow)] {
			at := o.Ago
			if o.Project != "" {
				at = o.Project + "、" + at
			}
			xs = append(xs, o.Name+"("+at+")")
		}
		fmt.Fprintf(&b, "ほかのこだま: %s\n", strings.Join(xs, "・"))
	}
	fmt.Fprintf(&b, "やること: %d件ひらいている / 復習: %d枚の期限が来ている\n", c.OpenTasks, c.ReviewsDue)
	if c.Shiori != nil {
		fmt.Fprintf(&b, "しおり(%s、%s): どこまで… %s / 次に… %s", c.Shiori.Project, c.Shiori.Ago, c.Shiori.Where, c.Shiori.Next)
	} else {
		b.WriteString("しおり: まだ無い。区切りで shiori の set を呼ぶと、次の作業はここから始まる")
	}
	return b.String()
}
