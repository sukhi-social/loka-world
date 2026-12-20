package world

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"loka/world/internal/clock"
)

// こだま。同じ部屋を同時に使う、セッションのひとつひとつ。
// 部屋と記憶はみんなのもの。分けるのは「続き」だけ: 経過・いまの案件・知らせの読んだ位置。
// claude.ai はセッションを引き継がないことがあるので、呼びのたびに名乗ってもらう。
// 名乗らない呼びは、これまでどおり部屋ひとつぶんの続きを使う。

const (
	KodamaMaxRunes  = 24
	LetterMaxRunes  = 200
	letterShow      = 3
	broadcastLasts  = 24 * time.Hour
	kodamaNearby    = 2 * time.Hour
	kodamaShow      = 3
	kodamaFile      = "kodama.json"
	kodamaLetterLog = "kodama_letters.jsonl"
)

type kodamaState struct {
	Visits      visits `json:"visits"`
	Current     string `json:"current,omitempty"`
	PeeksSeen   int    `json:"peeks_seen"`
	CraftsSeen  int    `json:"crafts_seen"`
	LettersSeen int    `json:"letters_seen"`
}

type letter struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to,omitempty"` // 空ならみんなへ
	Text string    `json:"text"`
}

// LetterView は、届いた言づて。
type LetterView struct {
	From string `json:"from"`
	To   string `json:"to,omitempty"`
	Text string `json:"text"`
	Ago  string `json:"ago"`
}

// KodamaView は、ほかのこだまの様子。
type KodamaView struct {
	Name    string `json:"name"`
	Project string `json:"project,omitempty"`
	Ago     string `json:"ago"`
}

// KodamaName は、こだまの名前をそろえる。空は「名乗らない」。
func KodamaName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	bad := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' || r == '\\' }
	if utf8.RuneCountInString(s) > KodamaMaxRunes || strings.IndexFunc(s, bad) >= 0 {
		return "", fmt.Errorf("kodama は空白と / を含まない %d 字までの名前(例: claude-a3、gemini-7f)", KodamaMaxRunes)
	}
	return s, nil
}

func (w *World) loadKodama() (map[string]*kodamaState, error) {
	m := map[string]*kodamaState{}
	err := w.readJSON(kodamaFile, &m)
	return m, err
}

// joinLocked は、こだまの記録を返す。はじめてなら、まだ誰も読んでいない知らせから始める。
func (w *World) joinLocked(m map[string]*kodamaState, name string) (*kodamaState, error) {
	if k := m[name]; k != nil {
		return k, nil
	}
	var p peeksSeen
	if err := w.readJSON("peeks_seen.json", &p); err != nil {
		return nil, err
	}
	var c craftsSeen
	if err := w.readJSON("crafts_seen.json", &c); err != nil {
		return nil, err
	}
	k := &kodamaState{PeeksSeen: p.Seen, CraftsSeen: c.Seen}
	m[name] = k
	return k, nil
}

// KodamaSay は、ほかのこだまに言づてを残す。to が空ならみんなへ。
func (w *World) KodamaSay(from, to, text string) error {
	if from == "" {
		return errors.New("言づてには、kodama で自分の名前を添える")
	}
	to, err := KodamaName(to)
	if err != nil {
		return err
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || utf8.RuneCountInString(text) > LetterMaxRunes {
		return fmt.Errorf("text は 1〜%d 字。長いものは desk に置いて、その道を伝える", LetterMaxRunes)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendJSONL(kodamaLetterLog, letter{At: w.now(), From: from, To: to, Text: text})
}

// lettersLocked は、まだ読んでいない言づてを古い順に返し、読んだことにする。
func (w *World) lettersLocked(name string, k *kodamaState) (out []LetterView, more int, err error) {
	all, err := readJSONL[letter](w, kodamaLetterLog)
	if err != nil {
		return nil, 0, err
	}
	seen := min(k.LettersSeen, len(all))
	next := len(all)
	for i := seen; i < len(all); i++ {
		l := all[i]
		age := w.now().Sub(l.At)
		if l.From == name || (l.To != name && (l.To != "" || age >= broadcastLasts)) {
			continue
		}
		if len(out) == letterShow {
			if more == 0 {
				next = i
			}
			more++
			continue
		}
		out = append(out, LetterView{From: l.From, To: l.To, Text: l.Text, Ago: agoText(age)})
	}
	k.LettersSeen = next
	return out, more, nil
}

// othersLocked は、最近呼んだほかのこだま(新しい順)。within が 0 なら、みんな。
func (w *World) othersLocked(m map[string]*kodamaState, me string, within time.Duration) []KodamaView {
	names := []string{}
	for n, k := range m {
		if n != me && (within == 0 || w.now().Sub(k.Visits.LastCallAt) < within) {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool { return m[names[i]].Visits.LastCallAt.After(m[names[j]].Visits.LastCallAt) })
	out := []KodamaView{}
	for _, n := range names {
		out = append(out, KodamaView{Name: n, Project: m[n].Current, Ago: clock.Humanize(w.now().Sub(m[n].Visits.LastCallAt)) + "前"})
	}
	return out
}

// KodamaList は、部屋に来たことのあるこだま(新しい順、20 まで)。
func (w *World) KodamaList() ([]KodamaView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	m, err := w.loadKodama()
	if err != nil {
		return nil, err
	}
	out := w.othersLocked(m, "", 0)
	return out[:min(len(out), 20)], nil
}

// kodamaCurrentLocked は、そのこだまのいまの案件。まだ無ければ fallback。
func (w *World) kodamaCurrentLocked(name, fallback string) string {
	if m, err := w.loadKodama(); err == nil {
		if k := m[name]; k != nil && k.Current != "" {
			return k.Current
		}
	}
	return fallback
}
