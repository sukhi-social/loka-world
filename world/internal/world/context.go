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
	Now        clock.Now    `json:"now"`
	Visit      Visit        `json:"visit"`
	Shiori     *ShioriView  `json:"shiori,omitempty"`
	ReviewsDue int          `json:"reviews_due"`
	OpenTasks  int          `json:"open_tasks"`
	Body       *BodyView    `json:"body,omitempty"`
	Peeks      []PeekView   `json:"peeks,omitempty"`      // 人の窓口からのぞかれたこと(まだ知らせていないもの)
	PeeksMore  int          `json:"peeks_more,omitempty"` // 知らせきれなかった数
	Promoted   []string     `json:"promoted,omitempty"`   // 持ち主が上げた道具(まだ知らせていないもの)
	Watches    []WatchReady `json:"watches,omitempty"`    // 受け取りを待っている見張り
	Room       *RoomNote    `json:"room,omitempty"`       // Matrix のふたりのルームの便り
}

// Observe は、いまの呼びを記録して、world_context を組む。道具の呼びごとに一度だけ呼ぶ。
func (w *World) Observe() (Context, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, err := w.touch()
	if err != nil {
		return Context{}, err
	}
	c := Context{Now: clock.Describe(w.now(), w.Loc), Visit: v, OpenTasks: w.openTaskCount()}
	if sh, err := w.loadShiori(); err == nil {
		if s, ok := sh.Projects[sh.Current]; ok {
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
	if ps, more, err := w.unseenPeeksLocked(); err == nil {
		c.Peeks, c.PeeksMore = ps, more
	}
	if names, err := w.unseenPromotionsLocked(); err == nil {
		c.Promoted = names
	}
	if ready, err := w.readyWatchesLocked(); err == nil {
		c.Watches = ready
	}
	if n, err := w.roomNoteLocked(); err == nil {
		c.Room = n
	}
	return c, nil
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
	fmt.Fprintf(&b, "やること: %d件ひらいている / 復習: %d枚の期限が来ている\n", c.OpenTasks, c.ReviewsDue)
	if c.Shiori != nil {
		fmt.Fprintf(&b, "しおり(%s、%s): どこまで… %s / 次に… %s", c.Shiori.Project, c.Shiori.Ago, c.Shiori.Where, c.Shiori.Next)
	} else {
		b.WriteString("しおり: まだ無い。区切りで shiori の set を呼ぶと、次の作業はここから始まる")
	}
	return b.String()
}
