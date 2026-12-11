package world

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// やること。足した・はじめた・終えた、の時刻を残す。
// 人もAIも、作業の時間を短く見積もる(計画の錯誤)。過去の似た作業を思い出して
// いまの作業と結びつけると、楽観は消えた。だから、見積もりの横に実績を置く。

type taskEvent struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Op      string    `json:"op"` // add / start / done
	Content string    `json:"content,omitempty"`
	Project string    `json:"project,omitempty"`
}

type Task struct {
	ID        string    `json:"id"`
	Content   string    `json:"content"`
	Project   string    `json:"project,omitempty"`
	AddedAt   time.Time `json:"added_at"`
	StartedAt time.Time `json:"started_at,omitzero"`
	DoneAt    time.Time `json:"done_at,omitzero"`
}

type TaskView struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Project string `json:"project,omitempty"`
	State   string `json:"state"` // まだ / している / おわった
	Added   string `json:"added"`
	Started string `json:"started,omitempty"`
	Done    string `json:"done,omitempty"`
	Took    string `json:"took,omitempty"`
}

func (w *World) loadTasks() ([]*Task, error) {
	evs, err := readJSONL[taskEvent](w, "tasks.jsonl")
	if err != nil {
		return nil, err
	}
	byID := map[string]*Task{}
	var order []*Task
	for _, e := range evs {
		switch e.Op {
		case "add":
			t := &Task{ID: e.ID, Content: e.Content, Project: e.Project, AddedAt: e.At}
			byID[e.ID] = t
			order = append(order, t)
		case "start":
			if t := byID[e.ID]; t != nil {
				t.StartedAt = e.At
			}
		case "done":
			if t := byID[e.ID]; t != nil {
				t.DoneAt = e.At
			}
		}
	}
	return order, nil
}

// took は、実際にかかった時間。はじめた時刻があればそこから、無ければ足した時刻から。
func (t *Task) took() (time.Duration, bool) {
	if t.DoneAt.IsZero() {
		return 0, false
	}
	if !t.StartedAt.IsZero() {
		return t.DoneAt.Sub(t.StartedAt), true
	}
	return t.DoneAt.Sub(t.AddedAt), false
}

func (w *World) taskView(t *Task) TaskView {
	v := TaskView{ID: t.ID, Content: t.Content, Project: t.Project, State: "まだ", Added: w.local(t.AddedAt)}
	if !t.StartedAt.IsZero() {
		v.State, v.Started = "している", w.local(t.StartedAt)
	}
	if !t.DoneAt.IsZero() {
		v.State, v.Done = "おわった", w.local(t.DoneAt)
		d, fromStart := t.took()
		if fromStart {
			v.Took = humanize(d)
		} else {
			v.Took = humanize(d) + "(足してから終えるまで)"
		}
	}
	return v
}

func (w *World) TaskAdd(content, project string) (TaskView, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return TaskView{}, fmt.Errorf("content が空。やることを一行で書く")
	}
	if project != "" {
		var err error
		if project, err = ProjectName(project); err != nil {
			return TaskView{}, err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadTasks()
	if err != nil {
		return TaskView{}, err
	}
	t := &Task{ID: fmt.Sprintf("t%d", len(all)+1), Content: content, Project: project, AddedAt: w.now()}
	if err := w.appendJSONL("tasks.jsonl", taskEvent{ID: t.ID, At: t.AddedAt, Op: "add", Content: content, Project: project}); err != nil {
		return TaskView{}, err
	}
	return w.taskView(t), nil
}

func (w *World) taskStep(id, op string) (TaskView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadTasks()
	if err != nil {
		return TaskView{}, err
	}
	var t *Task
	for _, x := range all {
		if x.ID == id {
			t = x
		}
	}
	if t == nil {
		return TaskView{}, fmt.Errorf("%q というやることは無い。task の list で id を見る", id)
	}
	if !t.DoneAt.IsZero() {
		return TaskView{}, fmt.Errorf("%s はもう終わっている(%s)", id, w.local(t.DoneAt))
	}
	now := w.now()
	switch op {
	case "start":
		if !t.StartedAt.IsZero() {
			return TaskView{}, fmt.Errorf("%s はもう %s にはじめている", id, w.local(t.StartedAt))
		}
		t.StartedAt = now
	case "done":
		t.DoneAt = now
	}
	if err := w.appendJSONL("tasks.jsonl", taskEvent{ID: id, At: now, Op: op}); err != nil {
		return TaskView{}, err
	}
	return w.taskView(t), nil
}

func (w *World) TaskStart(id string) (TaskView, error) { return w.taskStep(id, "start") }
func (w *World) TaskDone(id string) (TaskView, error)  { return w.taskStep(id, "done") }

// TaskList は、終わっていないものを古い順に。withDone なら、終わったものも新しい順に後ろへ。
func (w *World) TaskList(withDone bool) ([]TaskView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadTasks()
	if err != nil {
		return nil, err
	}
	var open, done []TaskView
	for _, t := range all {
		if t.DoneAt.IsZero() {
			open = append(open, w.taskView(t))
		} else if withDone {
			done = append(done, w.taskView(t))
		}
	}
	for i, j := 0, len(done)-1; i < j; i, j = i+1, j-1 {
		done[i], done[j] = done[j], done[i]
	}
	return append(open, done...), nil
}

func (w *World) openTaskCount() int {
	all, err := w.loadTasks()
	if err != nil {
		return 0
	}
	n := 0
	for _, t := range all {
		if t.DoneAt.IsZero() {
			n++
		}
	}
	return n
}

// Estimate は、content に似た、終わったやることの実績。
type Estimate struct {
	Similar []Similar `json:"similar"`
	Median  string    `json:"median,omitempty"`
	Note    string    `json:"note"`
}

type Similar struct {
	TaskView
	Likeness float64 `json:"likeness"`
}

// bigrams は、空白を除いた 2 文字ずつの組。日本語でも英語でも、単語に切らずに比べられる。
func bigrams(s string) map[string]bool {
	r := []rune(strings.ToLower(strings.Join(strings.Fields(s), "")))
	out := map[string]bool{}
	if len(r) == 1 {
		out[string(r)] = true
	}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

func likeness(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	return float64(inter) / float64(len(a)+len(b)-inter)
}

// MinLikeness より似ていれば、「似た作業」として並べる。
const MinLikeness = 0.2

func (w *World) TaskEstimate(content string) (Estimate, error) {
	if strings.TrimSpace(content) == "" {
		return Estimate{}, fmt.Errorf("content が空。見積もりたい作業を一行で書く")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := w.loadTasks()
	if err != nil {
		return Estimate{}, err
	}
	want := bigrams(content)
	var sims []Similar
	var durs []time.Duration
	for _, t := range all {
		if t.DoneAt.IsZero() {
			continue
		}
		l := likeness(want, bigrams(t.Content))
		if l < MinLikeness {
			continue
		}
		sims = append(sims, Similar{TaskView: w.taskView(t), Likeness: float64(int(l*100)) / 100})
	}
	sort.SliceStable(sims, func(i, j int) bool { return sims[i].Likeness > sims[j].Likeness })
	if len(sims) > 5 {
		sims = sims[:5]
	}
	for _, s := range sims {
		for _, t := range all {
			if t.ID == s.ID {
				d, _ := t.took()
				durs = append(durs, d)
			}
		}
	}
	e := Estimate{Similar: sims}
	if len(durs) == 0 {
		e.Note = "似た作業の実績はまだ無い。はじめるときに task の start、終えたら done を呼ぶと、次の見積もりに使える"
		return e, nil
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })
	e.Median = humanize(durs[len(durs)/2])
	e.Note = "見積もりは短くなりがち。前はこれくらいかかった、という実績を横に置いて決める"
	return e, nil
}
