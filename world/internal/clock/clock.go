// Package clock は、AI に渡す時間をつくる。
//
// AI は時刻を知らず、トークンは長さではなく順番しか表さない。だから、
// 時刻と経過は、ここで計算を済ませた形(「3日と5時間」)にして渡す。
// AI に日付の引き算をさせない。
package clock

import (
	"fmt"
	"time"
	_ "time/tzdata" // コンテナにタイムゾーンの表が無くても、Asia/Seoul を読めるように
)

// Clock は、いまを返す。テストでは止めた時計を差し込む。
type Clock interface{ Now() time.Time }

// System は、ほんとうの時計。
type System struct{}

func (System) Now() time.Time { return time.Now() }

// Fixed は、止まった時計(テスト用)。
type Fixed struct{ T time.Time }

func (f *Fixed) Now() time.Time          { return f.T }
func (f *Fixed) Advance(d time.Duration) { f.T = f.T.Add(d) }

// Now は、AI に渡す「いま」。
type Now struct {
	ISO       string `json:"iso"`
	Local     string `json:"local"`
	Weekday   string `json:"weekday"`
	TimeZone  string `json:"time_zone"`
	PartOfDay string `json:"part_of_day"`
}

var weekdays = [...]string{"日", "月", "火", "水", "木", "金", "土"}

// Describe は、t を loc で読んだ「いま」にする。
func Describe(t time.Time, loc *time.Location) Now {
	l := t.In(loc)
	return Now{
		ISO:       l.Format(time.RFC3339),
		Local:     l.Format("2006-01-02 15:04"),
		Weekday:   weekdays[l.Weekday()],
		TimeZone:  loc.String(),
		PartOfDay: PartOfDay(l.Hour()),
	}
}

// PartOfDay は、時刻の呼び名。調子の良し悪しは人によってまちまちなので、
// ここでは名前だけを渡し、決めつけない。
func PartOfDay(hour int) string {
	switch {
	case hour < 4:
		return "深夜"
	case hour < 10:
		return "朝"
	case hour < 16:
		return "昼"
	case hour < 19:
		return "夕方"
	default:
		return "夜"
	}
}

// Humanize は、経過を日本語の短い言い方にする。いちばん大きい二つの単位だけ。
//
//	45s → 「1分未満」 / 90m → 「1時間と30分」 / 77h → 「3日と5時間」
func Humanize(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d < time.Minute {
		return "1分未満"
	}
	days := int(d / (24 * time.Hour))
	hours := int(d % (24 * time.Hour) / time.Hour)
	mins := int(d % time.Hour / time.Minute)
	switch {
	case days > 0 && hours > 0:
		return fmt.Sprintf("%d日と%d時間", days, hours)
	case days > 0:
		return fmt.Sprintf("%d日", days)
	case hours > 0 && mins > 0:
		return fmt.Sprintf("%d時間と%d分", hours, mins)
	case hours > 0:
		return fmt.Sprintf("%d時間", hours)
	default:
		return fmt.Sprintf("%d分", mins)
	}
}

// Elapsed は、ある時刻からの経過を、言い方と秒の両方で。
type Elapsed struct {
	Since   string `json:"since"`
	Text    string `json:"text"`
	Seconds int64  `json:"seconds"`
}

func ElapsedSince(from, now time.Time, loc *time.Location) Elapsed {
	d := now.Sub(from)
	return Elapsed{
		Since:   from.In(loc).Format("2006-01-02 15:04"),
		Text:    Humanize(d),
		Seconds: int64(d / time.Second),
	}
}
