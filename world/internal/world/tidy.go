package world

import (
	"fmt"
	"time"
)

// 夜の片づけ。人の記憶は眠っているあいだに整理される。AI の記録には眠りが無いので、
// 一日の終わりに見渡す時間を置く。ここは見渡して提案するだけ。消さない、変えない。

const (
	TidyShioriAge  = 14 * 24 * time.Hour
	TidyUnsureAge  = 7 * 24 * time.Hour
	TidyTaskAge    = 14 * 24 * time.Hour
	TidyOverdueAge = 3 * 24 * time.Hour
)

type TidyItem struct {
	Kind    string `json:"kind"` // shiori / note / task / review
	ID      string `json:"id"`
	What    string `json:"what"`
	Suggest string `json:"suggest"`
}

type TidyReport struct {
	Items []TidyItem `json:"items"`
	Note  string     `json:"note"`
}

func (w *World) Tidy() (TidyReport, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	var items []TidyItem

	sh, err := w.loadShiori()
	if err != nil {
		return TidyReport{}, err
	}
	for _, s := range sh.Projects {
		if now.Sub(s.At) > TidyShioriAge {
			items = append(items, TidyItem{Kind: "shiori", ID: s.Project,
				What:    fmt.Sprintf("%s のしおりは %s前のまま(次に: %s)", s.Project, humanize(now.Sub(s.At)), s.Next),
				Suggest: "まだ続けるならしおりを挟み直す。終わっていれば desk の move で achievements へ"})
		}
	}

	notes, err := readJSONL[Note](w, "notes.jsonl")
	if err != nil {
		return TidyReport{}, err
	}
	for _, n := range notes {
		if n.Sure == "わからない" && now.Sub(n.At) > TidyUnsureAge {
			items = append(items, TidyItem{Kind: "note", ID: n.ID,
				What:    fmt.Sprintf("「%s」は %s前から「わからない」のまま", short(n.Text), humanize(now.Sub(n.At))),
				Suggest: "確かめられたら、新しい記録として note の add で残す(古いものは消さない)"})
		}
	}

	tasks, err := w.loadTasks()
	if err != nil {
		return TidyReport{}, err
	}
	for _, t := range tasks {
		if t.DoneAt.IsZero() && now.Sub(t.AddedAt) > TidyTaskAge {
			items = append(items, TidyItem{Kind: "task", ID: t.ID,
				What:    fmt.Sprintf("「%s」は足してから %s", short(t.Content), humanize(now.Sub(t.AddedAt))),
				Suggest: "いまもやるのか、持ち主にひとことたずねる"})
		}
	}

	cards, err := w.loadCards()
	if err != nil {
		return TidyReport{}, err
	}
	for _, c := range cards {
		if !c.Retired && now.Sub(c.DueAt) > TidyOverdueAge {
			items = append(items, TidyItem{Kind: "review", ID: c.ID,
				What:    fmt.Sprintf("「%s」の復習が %s遅れている", short(c.Prompt), humanize(now.Sub(c.DueAt))),
				Suggest: "明日の朝に、ひとつだけ思い出してみる"})
		}
	}

	r := TidyReport{Items: items}
	if len(items) == 0 {
		r.Note = "片づけるものは見当たらない。今日はこのまま閉じてよい"
	} else {
		r.Note = "ここに挙げたのは提案だけ。何も消していないし、変えていない"
	}
	return r, nil
}

func short(s string) string {
	r := []rune(s)
	if len(r) > 30 {
		return string(r[:30]) + "…"
	}
	return s
}
