package world

import (
	"fmt"
	"time"
)

// ルームの便り ── sukhi の Matrix の、持ち主とふたりのルームから届いた言葉。
//
// 部屋の時計が /sync で待ち、届いたものをここに積む(cmd/world の matrix.go)。
// 積むのは、決めたルームの、持ち主からの言葉だけ。ほかの人の言葉は読まずに数だけ残す。
// 住人は sukhi の room で受け取り、受け取ったものは積みから外れる。

const (
	maxLetters    = 200 // 積んでおく便りの上限。古いものから落とす
	maxLetterText = 4000
	lettersFile   = "matrix_room.json"
)

// Letter は、ひとつの便り。
type Letter struct {
	EventID string    `json:"event_id"`
	From    string    `json:"from"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
}

type letters struct {
	Room      string    `json:"room"`
	NextBatch string    `json:"next_batch,omitempty"`
	Unread    []Letter  `json:"unread,omitempty"`
	Others    int       `json:"others,omitempty"`  // 持ち主でない人の言葉の数(読んでいない)
	Dropped   int       `json:"dropped,omitempty"` // 積みきれずに落とした数
	Note      string    `json:"note,omitempty"`    // いまの様子(暗号化が入った・知らない人がいる など)
	SyncedAt  time.Time `json:"synced_at,omitzero"`
}

func (w *World) loadLetters(room string) (letters, error) {
	var l letters
	if err := w.readJSON(lettersFile, &l); err != nil {
		return letters{}, err
	}
	if l.Room != room {
		// ルームが替わったら、しおり(next_batch)も積みも、はじめから。
		l = letters{Room: room}
	}
	return l, nil
}

// RoomBookmark は、どこまで受け取ったか(/sync の since)。空なら、まだ一度も受け取っていない。
func (w *World) RoomBookmark(room string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	l, err := w.loadLetters(room)
	return l.NextBatch, err
}

// RoomArrival は、/sync 一回分の受け取り。
type RoomArrival struct {
	NextBatch string
	Letters   []Letter // 持ち主からの言葉(古い順)
	Others    int      // ほかの人の言葉の数
	Note      string   // 空でなければ、いまの様子を置きかえる
	ClearNote bool     // 様子を消す
}

// RoomReceive は、受け取ったものを積み、しおりを進める。同じ event_id は二度積まない。
func (w *World) RoomReceive(room string, a RoomArrival) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	l, err := w.loadLetters(room)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, x := range l.Unread {
		seen[x.EventID] = true
	}
	for _, x := range a.Letters {
		if x.EventID != "" && seen[x.EventID] {
			continue
		}
		seen[x.EventID] = true
		if r := []rune(x.Text); len(r) > maxLetterText {
			x.Text = string(r[:maxLetterText]) + "…(長いので切った)"
		}
		l.Unread = append(l.Unread, x)
	}
	if n := len(l.Unread) - maxLetters; n > 0 {
		l.Unread = l.Unread[n:]
		l.Dropped += n
	}
	l.Others += a.Others
	switch {
	case a.Note != "":
		l.Note = a.Note
	case a.ClearNote:
		l.Note = ""
	}
	if a.NextBatch != "" {
		l.NextBatch = a.NextBatch
	}
	l.SyncedAt = w.now()
	return w.writeJSON(lettersFile, l, false)
}

// RoomLetterView は、受け取った便り。
type RoomLetterView struct {
	From string `json:"from"`
	Text string `json:"text"`
	At   string `json:"at"`  // 部屋の時刻(読める形)
	Ago  string `json:"ago"` // いまからどれくらい前か
}

// RoomTaken は、sukhi の room の答え。
type RoomTaken struct {
	Letters []RoomLetterView `json:"letters"`
	Left    int              `json:"left,omitempty"`    // まだ積んである数
	Others  int              `json:"others,omitempty"`  // 持ち主でない人の言葉の数(読まずに数だけ)
	Dropped int              `json:"dropped,omitempty"` // 積みきれずに落とした数
	Note    string           `json:"note,omitempty"`
	Synced  string           `json:"synced,omitempty"` // 最後に受け取りに行ったのはいつか
}

// RoomTake は、積んである便りを、古い順に limit 通まで受け取る。受け取ったものは積みから外れる。
func (w *World) RoomTake(room string, limit int) (RoomTaken, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	l, err := w.loadLetters(room)
	if err != nil {
		return RoomTaken{}, err
	}
	now := w.now()
	n := min(limit, len(l.Unread))
	out := RoomTaken{Letters: []RoomLetterView{}, Left: len(l.Unread) - n, Others: l.Others, Dropped: l.Dropped, Note: l.Note}
	for _, x := range l.Unread[:n] {
		out.Letters = append(out.Letters, RoomLetterView{From: x.From, Text: x.Text,
			At: x.At.In(w.Loc).Format("2006-01-02 15:04"), Ago: agoText(now.Sub(x.At))})
	}
	if !l.SyncedAt.IsZero() {
		out.Synced = agoText(now.Sub(l.SyncedAt))
	}
	l.Unread = l.Unread[n:]
	l.Others, l.Dropped = 0, 0
	if l.Room == "" {
		return out, nil
	}
	return out, w.writeJSON(lettersFile, l, false)
}

// RoomUnread は、まだ受け取っていない便りの数(のぞき口 room が見る)。
func (w *World) RoomUnread(room string) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	l, err := w.loadLetters(room)
	return len(l.Unread), err
}

// RoomNote は、world_context に載せる、ルームの様子。
type RoomNote struct {
	Unread int    `json:"unread"`
	Others int    `json:"others,omitempty"`
	Note   string `json:"note,omitempty"`
}

func (w *World) roomNoteLocked() (*RoomNote, error) {
	var l letters
	if err := w.readJSON(lettersFile, &l); err != nil {
		return nil, err
	}
	if l.Room == "" || len(l.Unread) == 0 && l.Others == 0 && l.Note == "" {
		return nil, nil
	}
	return &RoomNote{Unread: len(l.Unread), Others: l.Others, Note: l.Note}, nil
}

func (n *RoomNote) line() string {
	s := "ルーム: "
	switch {
	case n.Unread > 0:
		s += fmt.Sprintf("持ち主から %d 通届いている。sukhi の room で受け取る", n.Unread)
	default:
		s += "持ち主からの新しい便りは無い"
	}
	if n.Others > 0 {
		s += fmt.Sprintf("。ほかの人の言葉が %d(読んでいない)", n.Others)
	}
	if n.Note != "" {
		s += "。" + n.Note
	}
	return s
}
