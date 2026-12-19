package world

import (
	"fmt"
	"time"
)

// 朝・昼・夜の分。人は時計や流れ(cron・ルーティン)から、ひとりで来ることがある。
// そのとき、何をすればいいかを部屋が先に並べておく。分は短く、終われば帰ってよい。
//
//	朝: 期限の来た復習と、ひらいているやること、案件のしおり。今日の向きを決める
//	昼: 期限の来た復習だけ。間をあけた想起を、日に二度
//	夜: 夜の片づけ(見渡して提案するだけ)と、体のひとこと
//
// 同じ日の同じ分は、二度目には「もう済んでいる」と添える(やり直しは止めない)。
//
// どの手順をどの順で出すかは「きまり」(正本は rules/portion.sara、動くのは sara2go で作った Go)が決める。

var Parts = []string{"morning", "noon", "night"}

var partName = map[string]string{"morning": "朝", "noon": "昼", "night": "夜"}

type rhythmRun struct {
	At   time.Time `json:"at"`
	Date string    `json:"date"` // 住人の暦での日付
	Part string    `json:"part"`
}

// Portion は、ひとつの分。
type Portion struct {
	Part      string        `json:"part"`
	Date      string        `json:"date"`
	Already   string        `json:"already,omitempty"` // 同じ日に先に来ていれば、その時刻
	Steps     []string      `json:"steps"`
	Reviews   []CardView    `json:"reviews,omitempty"`
	Tasks     []TaskView    `json:"tasks,omitempty"`
	Shiori    []ShioriView  `json:"shiori,omitempty"`
	Tidy      *TidyReport   `json:"tidy,omitempty"`
	LastParts []rhythmBrief `json:"recent,omitempty"`
}

type rhythmBrief struct {
	Date string `json:"date"`
	Part string `json:"part"`
}

// Rhythm は、part の分を並べ、来たことを残す。
func (w *World) Rhythm(part string) (Portion, error) {
	if _, ok := partName[part]; !ok {
		return Portion{}, fmt.Errorf("分は morning・noon・night のどれか(%q ではない)", part)
	}
	now := w.now()
	date := now.In(w.Loc).Format("2006-01-02")
	p := Portion{Part: partName[part], Date: date}

	w.mu.Lock()
	runs, err := readJSONL[rhythmRun](w, "rhythm.jsonl")
	w.mu.Unlock()
	if err != nil {
		return Portion{}, err
	}
	for _, r := range runs {
		if r.Date == date && r.Part == part {
			p.Already = w.local(r.At)
		}
	}
	for i := len(runs) - 1; i >= 0 && len(p.LastParts) < 3; i-- {
		p.LastParts = append(p.LastParts, rhythmBrief{Date: runs[i].Date, Part: partName[runs[i].Part]})
	}

	// 集める: きまりに渡す数と、分に添える中身。
	due, err := w.ReviewDue()
	if err != nil {
		return Portion{}, err
	}
	tasks, err := w.TaskList(false)
	if err != nil {
		return Portion{}, err
	}
	sh, err := w.ShioriList()
	if err != nil {
		return Portion{}, err
	}
	t, err := w.Tidy()
	if err != nil {
		return Portion{}, err
	}
	scene := Scene{Part: partName[part], Reviews: len(due), Tasks: len(tasks), Shiori: len(sh), Tidy: len(t.Items)}

	// 決める: どの手順を、どの順で。正本は rules/portion.sara を sara2go で Go にしたもの。
	// 文言にする: 手順ごとの言い方と、添える中身は部屋が持つ。
	steps, note := decidePortion(scene)
	for _, st := range steps {
		switch st {
		case StepReview:
			p.Reviews = due
		case StepPickTask:
			p.Tasks = tasks
		case StepReadShiori:
			p.Shiori = sh
		case StepTidy:
			p.Tidy = &t
		}
		p.Steps = append(p.Steps, stepText(st, scene))
	}
	if note != "" {
		p.Steps = append(p.Steps, note)
	}
	// ルームの便りは、きまりの外。届いていれば、どの分にも並べる(読むのは住人)。
	w.mu.Lock()
	rn, _ := w.roomNoteLocked()
	w.mu.Unlock()
	if rn != nil && rn.Unread > 0 {
		p.Steps = append(p.Steps, fmt.Sprintf("ルームに持ち主から %d 通届いている。sukhi の room で受け取り、返すなら say で", rn.Unread))
	}
	if p.Already != "" {
		p.Steps = append(p.Steps, fmt.Sprintf("今日の%sは、%s にもう済んでいる。足りないところだけでいい", p.Part, p.Already))
	}
	p.Steps = append(p.Steps, "終わったら、静かに帰ってよい。外へ出すもの(share・sukhi)は、いつも二段の門を通る")

	w.mu.Lock()
	err = w.appendJSONL("rhythm.jsonl", rhythmRun{At: now, Date: date, Part: part})
	w.mu.Unlock()
	if err != nil {
		return Portion{}, err
	}
	return p, nil
}
