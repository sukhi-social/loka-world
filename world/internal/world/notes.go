package world

import (
	"fmt"
	"strings"
	"time"
)

// 記録。いつ・どこから・どれくらい確かか、を添えて残す。
// 人もAIも出どころを取りちがえる。日付と出どころがあれば、古いものを「いま」と取りちがえにくい。
// 「わからない」は減点しない。確かめていないことは、そう書けばいい。

var SureLevels = []string{"確か", "たぶん", "わからない"}

type Note struct {
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
	Text    string    `json:"text"`
	Source  string    `json:"source"`
	Sure    string    `json:"sure"`
	Project string    `json:"project,omitempty"`
}

type NoteView struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Ago     string `json:"ago"`
	Text    string `json:"text"`
	Source  string `json:"source"`
	Sure    string `json:"sure"`
	Project string `json:"project,omitempty"`
}

func (w *World) noteView(n Note) NoteView {
	return NoteView{ID: n.ID, At: w.local(n.At), Ago: agoText(w.now().Sub(n.At)), Text: n.Text, Source: n.Source, Sure: n.Sure, Project: n.Project}
}

func validSure(s string) bool {
	for _, l := range SureLevels {
		if l == s {
			return true
		}
	}
	return false
}

func (w *World) NoteAdd(text, source, sure, project string) (NoteView, error) {
	text, source = strings.TrimSpace(text), strings.TrimSpace(source)
	if text == "" {
		return NoteView{}, fmt.Errorf("text が空。残したいことを書く")
	}
	if source == "" {
		return NoteView{}, fmt.Errorf("source が空。どこから来たか(URL・本・人・「自分で試した」・「自分の推測」など)を書く。出どころの無い記録は置かない")
	}
	if !validSure(sure) {
		return NoteView{}, fmt.Errorf("sure は %s のどれか。確かめていないなら「わからない」でいい", strings.Join(SureLevels, "・"))
	}
	if project != "" {
		var err error
		if project, err = ProjectName(project); err != nil {
			return NoteView{}, err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := readJSONL[Note](w, "notes.jsonl")
	if err != nil {
		return NoteView{}, err
	}
	n := Note{ID: fmt.Sprintf("n%d", len(all)+1), At: w.now(), Text: text, Source: source, Sure: sure, Project: project}
	if err := w.appendJSONL("notes.jsonl", n); err != nil {
		return NoteView{}, err
	}
	return w.noteView(n), nil
}

// NoteFind は、q を含む記録を新しい順に、limit 件まで。q が空なら新しいものから。
func (w *World) NoteFind(q, project string, limit int) ([]NoteView, int, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := readJSONL[Note](w, "notes.jsonl")
	if err != nil {
		return nil, 0, err
	}
	q = strings.ToLower(strings.TrimSpace(q))
	var out []NoteView
	matched := 0
	for i := len(all) - 1; i >= 0; i-- {
		n := all[i]
		if project != "" && n.Project != project {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(n.Text+" "+n.Source), q) {
			continue
		}
		matched++
		if len(out) < limit {
			out = append(out, w.noteView(n))
		}
	}
	return out, matched, nil
}

func agoText(d time.Duration) string {
	if d < time.Minute {
		return "いま"
	}
	return humanize(d) + "前"
}
