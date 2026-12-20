package world

import (
	"errors"
	"strings"
	"time"
)

// のぞき。人の窓口から、机・書庫・成果を開いたときの記録(docs/world-design.md 段階 2)。
// 人が AI の机に踏み込むときも、黙って入らない。理由を添え、時刻と一緒に残す。
// 残したものは、次の返事の終わり(world_context)で一度だけ、住人に知らせる。

type peek struct {
	At     time.Time `json:"at"`
	Path   string    `json:"path"`
	Reason string    `json:"reason"`
}

type peeksSeen struct {
	Seen int `json:"seen"`
}

// PeekView は、住人に知らせる一枚。
type PeekView struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Ago    string `json:"ago"`
}

// MaxPeekReason は、理由の長さの上限(字数)。
const MaxPeekReason = 200

// LogPeek は、のぞきを残す。理由が無ければ断る。
func (w *World) LogPeek(path, reason string) error {
	reason = strings.Join(strings.Fields(reason), " ")
	if reason == "" {
		return errors.New("のぞく理由を一言添える(例: 進み具合を見たい)")
	}
	if len([]rune(reason)) > MaxPeekReason {
		return errors.New("理由は 200 字までにする")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendJSONL("peeks.jsonl", peek{At: w.now(), Path: path, Reason: reason})
}

// Peeks は、のぞきの記録を新しい順に limit 件まで(窓口の「のぞいた跡」に使う)。
func (w *World) Peeks(limit int) ([]PeekView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	all, err := readJSONL[peek](w, "peeks.jsonl")
	if err != nil {
		return nil, err
	}
	out := []PeekView{}
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, w.peekView(all[i]))
	}
	return out, nil
}

func (w *World) peekView(p peek) PeekView {
	return PeekView{Path: p.Path, Reason: p.Reason, Ago: agoText(w.now().Sub(p.At))}
}

// unseenPeeksLocked は、まだ知らせていないのぞきを返し、知らせたことにする。w.mu を持って呼ぶ。
func (w *World) unseenPeeksLocked(own *int) (shown []PeekView, more int, err error) {
	all, err := readJSONL[peek](w, "peeks.jsonl")
	if err != nil {
		return nil, 0, err
	}
	var s peeksSeen
	if err := w.readJSON("peeks_seen.json", &s); err != nil {
		return nil, 0, err
	}
	from := s.Seen
	if own != nil {
		from = *own
		*own = len(all)
	}
	if from > len(all) {
		from = 0
	}
	fresh := all[from:]
	if len(fresh) == 0 {
		return nil, 0, nil
	}
	const show = 3
	start := 0
	if len(fresh) > show {
		start, more = len(fresh)-show, len(fresh)-show
	}
	for _, p := range fresh[start:] {
		shown = append(shown, w.peekView(p))
	}
	return shown, more, w.writeJSON("peeks_seen.json", peeksSeen{Seen: len(all)}, false)
}
