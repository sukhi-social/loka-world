package world

import (
	"fmt"
	"strings"
	"time"
)

// 体のひとこと。減るだけのメーターは作らない(自我消耗は追試でほぼゼロだった)。
// 本人やシロのひとことを、時刻つきで置くだけ。古くなったら、古いと言う。

var BodyWords = []string{"元気", "ふつう", "つかれ", "ねむい", "むり"}

var bodyHints = map[string]string{
	"つかれ": "区切りを短めにする。新しいことは始めずに、いまのものをしおりまで運ぶ",
	"ねむい": "眠いときは推論より「うっかり」(見落とし・反応の遅れ)が増えやすい。確かめ役を強める",
	"むり":  "無理をしているかもしれない。しおりを挟んで、区切ることを提案してよい",
}

// BodyStale より古いひとことは、「いまは変わっているかも」と添える。
const BodyStale = 6 * time.Hour

type bodyRecord struct {
	At   time.Time `json:"at"`
	Who  string    `json:"who"`
	Word string    `json:"word"`
	Note string    `json:"note,omitempty"`
}

type BodyView struct {
	Who   string `json:"who"`
	Word  string `json:"word"`
	Note  string `json:"note,omitempty"`
	Ago   string `json:"ago"`
	Hint  string `json:"hint,omitempty"`
	Stale bool   `json:"stale,omitempty"`
}

func (w *World) BodySay(who, word, note string) (BodyView, error) {
	ok := false
	for _, b := range BodyWords {
		ok = ok || b == word
	}
	if !ok {
		return BodyView{}, fmt.Errorf("word は %s のどれか。ことばにしにくければ note に書く", strings.Join(BodyWords, "・"))
	}
	who = strings.TrimSpace(who)
	if who == "" {
		who = "住人"
	}
	r := bodyRecord{At: w.now(), Who: who, Word: word, Note: strings.TrimSpace(note)}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.appendJSONL("body.jsonl", r); err != nil {
		return BodyView{}, err
	}
	return w.bodyView(r), nil
}

func (w *World) bodyView(r bodyRecord) BodyView {
	d := w.now().Sub(r.At)
	return BodyView{Who: r.Who, Word: r.Word, Note: r.Note, Ago: agoText(d), Hint: bodyHints[r.Word], Stale: d > BodyStale}
}

// BodyLatest は、いちばん新しいひとこと(無ければ nil)。
func (w *World) BodyLatest() (*BodyView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.bodyLatestLocked()
}

func (w *World) bodyLatestLocked() (*BodyView, error) {
	rs, err := readJSONL[bodyRecord](w, "body.jsonl")
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	v := w.bodyView(rs[len(rs)-1])
	return &v, nil
}
