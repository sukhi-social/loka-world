package world

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// 復習の札。答えを見る前に思い出す(想起練習)。間をあけて、もう一度(分散学習)。
//
// 間隔は「覚えておきたい期間(keep_days)」に合わせる。Cepeda ほか 2008 では、最適な間隔は
// 期間が 1 週間なら約 20〜40%、1 年なら約 5〜10% だった。ここでは 7 日で 30%、365 日で 7.5% を
// 両端にして、そのあいだを対数でなめらかにつなぐ。

var Grades = []string{"できた", "あやしい", "できなかった"}

type Card struct {
	ID        string    `json:"id"`
	Prompt    string    `json:"prompt"`
	Answer    string    `json:"answer"`
	Source    string    `json:"source,omitempty"`
	KeepDays  int       `json:"keep_days"`
	CreatedAt time.Time `json:"created_at"`
	DueAt     time.Time `json:"due_at"`
	Streak    int       `json:"streak"`
	Retired   bool      `json:"retired,omitempty"`
	// Recalled は、思い出した言葉。grade を受け取るまで預かる。
	Recalled string    `json:"recalled,omitempty"`
	Reviews  []Attempt `json:"reviews,omitempty"`
}

type Attempt struct {
	At       time.Time `json:"at"`
	Recalled string    `json:"recalled"`
	Grade    string    `json:"grade"`
}

// GapRatio は、覚えておきたい期間に対する、次の間隔の割合。
func GapRatio(keepDays int) float64 {
	const lo, hi = 7.0, 365.0
	const rlo, rhi = 0.30, 0.075
	k := float64(keepDays)
	if k <= lo {
		return rlo
	}
	if k >= hi {
		return rhi
	}
	t := (math.Log(k) - math.Log(lo)) / (math.Log(hi) - math.Log(lo))
	return rlo + (rhi-rlo)*t
}

// Gap は、次の間隔。できた回数(streak)ごとに少しずつのばす。最短 1 時間、最長は期間そのもの。
func Gap(keepDays, streak int) time.Duration {
	keep := time.Duration(keepDays) * 24 * time.Hour
	g := time.Duration(float64(keep) * GapRatio(keepDays) * (1 + 0.5*float64(streak)))
	if g < time.Hour {
		g = time.Hour
	}
	if g > keep {
		g = keep
	}
	return g
}

type CardView struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Due      string `json:"due"`
	KeepDays int    `json:"keep_days"`
	Streak   int    `json:"streak"`
	Waiting  bool   `json:"waiting_for_grade,omitempty"`
}

func (w *World) cardView(c *Card) CardView {
	return CardView{ID: c.ID, Prompt: c.Prompt, Due: w.local(c.DueAt), KeepDays: c.KeepDays, Streak: c.Streak, Waiting: c.Recalled != ""}
}

func (w *World) loadCards() ([]*Card, error) {
	var cs []*Card
	err := w.readJSON("reviews.json", &cs)
	return cs, err
}

func (w *World) ReviewAdd(prompt, answer, source string, keepDays int) (CardView, error) {
	prompt, answer = strings.TrimSpace(prompt), strings.TrimSpace(answer)
	if prompt == "" || answer == "" {
		return CardView{}, fmt.Errorf("prompt(問い)と answer(答え)の両方が要る")
	}
	if keepDays <= 0 {
		keepDays = 30
	}
	if keepDays > 3650 {
		return CardView{}, fmt.Errorf("keep_days は 3650 日まで")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cs, err := w.loadCards()
	if err != nil {
		return CardView{}, err
	}
	now := w.now()
	c := &Card{ID: fmt.Sprintf("r%d", len(cs)+1), Prompt: prompt, Answer: answer, Source: strings.TrimSpace(source), KeepDays: keepDays, CreatedAt: now, DueAt: now.Add(Gap(keepDays, 0))}
	cs = append(cs, c)
	if err := w.writeJSON("reviews.json", cs, true); err != nil {
		return CardView{}, err
	}
	return w.cardView(c), nil
}

// ReviewDue は、いま期限の来ている札の問いだけ。答えは見せない。
func (w *World) ReviewDue() ([]CardView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dueLocked()
}

func (w *World) dueLocked() ([]CardView, error) {
	cs, err := w.loadCards()
	if err != nil {
		return nil, err
	}
	now := w.now()
	var out []CardView
	for _, c := range cs {
		if !c.Retired && !c.DueAt.After(now) {
			out = append(out, w.cardView(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Due < out[j].Due })
	return out, nil
}

func findCard(cs []*Card, id string) (*Card, error) {
	for _, c := range cs {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, fmt.Errorf("%q という札は無い。review の due か list で id を見る", id)
}

type Revealed struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Recalled string `json:"recalled"`
	Answer   string `json:"answer"`
	Source   string `json:"source,omitempty"`
	Next     string `json:"next"`
}

// ReviewRecall は、思い出した言葉を受け取ってから、答えを見せる。
// 思い出す前に答えを見ると、想起練習にならないので、recalled が空なら断る。
func (w *World) ReviewRecall(id, recalled string) (Revealed, error) {
	recalled = strings.TrimSpace(recalled)
	if recalled == "" {
		return Revealed{}, fmt.Errorf("recalled が空。答えを見る前に、思い出せたことを書く(思い出せなければ「思い出せない」でいい)")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cs, err := w.loadCards()
	if err != nil {
		return Revealed{}, err
	}
	c, err := findCard(cs, id)
	if err != nil {
		return Revealed{}, err
	}
	if c.Retired {
		return Revealed{}, fmt.Errorf("%s は覚えておきたい期間を過ぎて、もう休んでいる", id)
	}
	c.Recalled = recalled
	if err := w.writeJSON("reviews.json", cs, true); err != nil {
		return Revealed{}, err
	}
	return Revealed{ID: c.ID, Prompt: c.Prompt, Recalled: recalled, Answer: c.Answer, Source: c.Source,
		Next: fmt.Sprintf("答えとくらべて、review の grade で %s のどれかをつける", strings.Join(Grades, "・"))}, nil
}

type Graded struct {
	ID      string `json:"id"`
	Grade   string `json:"grade"`
	Next    string `json:"next_due,omitempty"`
	Retired bool   `json:"retired,omitempty"`
	Note    string `json:"note"`
}

// ReviewGrade は、自分でつけた出来を受け取って、次の日を決める。
func (w *World) ReviewGrade(id, grade string) (Graded, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cs, err := w.loadCards()
	if err != nil {
		return Graded{}, err
	}
	c, err := findCard(cs, id)
	if err != nil {
		return Graded{}, err
	}
	if c.Recalled == "" {
		return Graded{}, fmt.Errorf("%s はまだ思い出していない。先に review の recall で、思い出せたことを書く", id)
	}
	now := w.now()
	out := Graded{ID: id, Grade: grade}
	switch grade {
	case "できた":
		c.Streak++
		c.DueAt = now.Add(Gap(c.KeepDays, c.Streak))
		out.Note = "思い出せた。間を少しのばす"
	case "あやしい":
		c.DueAt = now.Add(Gap(c.KeepDays, c.Streak) / 2)
		out.Note = "あやしいところは、すこし早めにもう一度"
	case "できなかった":
		c.Streak = 0
		c.DueAt = now.Add(time.Hour)
		out.Note = "思い出せなかったのは、ふつうのこと。1時間後にもう一度"
	default:
		return Graded{}, fmt.Errorf("grade は %s のどれか", strings.Join(Grades, "・"))
	}
	c.Reviews = append(c.Reviews, Attempt{At: now, Recalled: c.Recalled, Grade: grade})
	c.Recalled = ""
	keepUntil := c.CreatedAt.Add(time.Duration(c.KeepDays) * 24 * time.Hour)
	if grade == "できた" && c.DueAt.After(keepUntil) {
		c.Retired = true
		out.Retired = true
		out.Note = "覚えておきたい期間を、思い出しながら渡りきった。この札は休ませる"
	} else {
		out.Next = w.local(c.DueAt)
	}
	if err := w.writeJSON("reviews.json", cs, true); err != nil {
		return Graded{}, err
	}
	return out, nil
}

// ReviewList は、休んでいない札をすべて(問いだけ)。
func (w *World) ReviewList() ([]CardView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cs, err := w.loadCards()
	if err != nil {
		return nil, err
	}
	var out []CardView
	for _, c := range cs {
		if !c.Retired {
			out = append(out, w.cardView(c))
		}
	}
	return out, nil
}
