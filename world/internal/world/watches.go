package world

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"loka/world/internal/craft"
)

// 見張り(watch) ── 待つことを、部屋の時計に預ける。
//
// Web の AI は、部屋から呼び出せない。だから日単位で待つには、待つ仕事を部屋の側に預ける。
// 部屋の時計が間をおいて何度も見に行き、条件(until)が成り立ったら、そのときの結果をしまっておく。
// AI は次に来たとき、どの返事にも付く world_context で気づいて、watch の take で受け取る。
//
// 見に行けるのは、読むだけの「のぞき口」(probe)だけ。何かを書く見張りは作らない。

const (
	MaxActiveWatches = 10
	MaxWatchDays     = 30
	defaultWatchDays = 7
	keepFinished     = 14 * 24 * time.Hour // 済んだ・切れた・こわれた見張りを置いておく長さ
	maxErrorsInARow  = 10
	maxWatchResult   = 16 * 1024
)

// Watch は、預かった見張り。
type Watch struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Probe       string         `json:"probe"`
	Args        map[string]any `json:"args,omitempty"`
	Until       string         `json:"until"`
	Every       int            `json:"every"` // 秒
	State       string         `json:"state"` // active | fired | expired | failed
	CreatedAt   time.Time      `json:"created_at"`
	ExpiresAt   time.Time      `json:"expires_at"`
	LastChecked *time.Time     `json:"last_checked_at,omitempty"`
	Checks      int            `json:"checks"`
	Errors      int            `json:"errors"`
	LastError   string         `json:"last_error,omitempty"`
	FiredAt     *time.Time     `json:"fired_at,omitempty"`
	FinishedAt  *time.Time     `json:"finished_at,omitempty"`
	Result      any            `json:"result,omitempty"`
	Truncated   bool           `json:"truncated,omitempty"`
}

// WatchSpec は、預けるときの形。
type WatchSpec struct {
	Name  string
	Probe string
	Args  map[string]any
	Until string
	Every int // 秒
	Days  int
}

// WatchView は、見張りの様子(結果は含まない)。
type WatchView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	Probe       string `json:"probe"`
	Until       string `json:"until"`
	Every       int    `json:"every"`
	Expires     string `json:"expires"`
	Checks      int    `json:"checks"`
	LastChecked string `json:"last_checked,omitempty"`
	Fired       string `json:"fired,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// WatchReady は、world_context に載せる、受け取りを待っている見張り。
type WatchReady struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

// Probe は、のぞき口を、いまの部屋として一度だけ見る。
type Probe func(ctx context.Context, probe string, args map[string]any) (any, error)

type watchFile struct {
	Watches []Watch `json:"watches"`
}

func (w *World) loadWatches() ([]Watch, error) {
	var f watchFile
	if err := w.readJSON("watches.json", &f); err != nil {
		return nil, err
	}
	return f.Watches, nil
}

func (w *World) saveWatches(ws []Watch) error {
	if ws == nil {
		ws = []Watch{}
	}
	return w.writeJSON("watches.json", watchFile{Watches: ws}, false)
}

func (w *World) watchView(x Watch) WatchView {
	v := WatchView{ID: x.ID, Name: x.Name, State: x.State, Probe: x.Probe, Until: x.Until, Every: x.Every,
		Expires: w.local(x.ExpiresAt), Checks: x.Checks, LastError: x.LastError}
	if x.LastChecked != nil {
		v.LastChecked = w.local(*x.LastChecked)
	}
	if x.FiredAt != nil {
		v.Fired = w.local(*x.FiredAt)
	}
	return v
}

func newWatchID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return "w_" + hex.EncodeToString(b)
}

// WatchAdd は、見張りを預かる。のぞき口の名前と間隔は、呼ぶ側(道具)が先に確かめておく。
func (w *World) WatchAdd(s WatchSpec) (WatchView, error) {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return WatchView{}, errors.New("name が要る。何を待っているのか、あとで読んでわかる名前を")
	}
	if len([]rune(s.Name)) > 80 {
		s.Name = string([]rune(s.Name)[:80])
	}
	if err := craft.ValidCond(s.Until); err != nil {
		return WatchView{}, err
	}
	if s.Days == 0 {
		s.Days = defaultWatchDays
	}
	if s.Days < 1 || s.Days > MaxWatchDays {
		return WatchView{}, fmt.Errorf("days(期限)は 1〜%d 日で", MaxWatchDays)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	ws, err := w.loadWatches()
	if err != nil {
		return WatchView{}, err
	}
	active := 0
	for _, x := range ws {
		if x.State == "active" {
			active++
		}
	}
	if active >= MaxActiveWatches {
		return WatchView{}, fmt.Errorf("見張っているものが %d 個ある。要らないものを watch の stop で外してから", MaxActiveWatches)
	}
	t := w.now()
	x := Watch{ID: newWatchID(), Name: s.Name, Probe: s.Probe, Args: s.Args, Until: strings.TrimSpace(s.Until), Every: s.Every,
		State: "active", CreatedAt: t, ExpiresAt: t.Add(time.Duration(s.Days) * 24 * time.Hour)}
	if err := w.saveWatches(append(ws, x)); err != nil {
		return WatchView{}, err
	}
	return w.watchView(x), nil
}

// WatchList は、預かっている見張りの様子。
func (w *World) WatchList() ([]WatchView, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ws, err := w.loadWatches()
	if err != nil {
		return nil, err
	}
	out := []WatchView{}
	for _, x := range ws {
		out = append(out, w.watchView(x))
	}
	return out, nil
}

// WatchTaken は、take の返事。
type WatchTaken struct {
	WatchView
	Result    any    `json:"result,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Message   string `json:"message"`
}

// WatchTake は、届いた見張りを受け取る。済んだ・切れた・こわれたものは、渡して消す。
func (w *World) WatchTake(id string) (WatchTaken, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ws, err := w.loadWatches()
	if err != nil {
		return WatchTaken{}, err
	}
	for i, x := range ws {
		if x.ID != id {
			continue
		}
		out := WatchTaken{WatchView: w.watchView(x)}
		switch x.State {
		case "active":
			out.Message = "まだ見張っている。条件は、成り立っていない"
			return out, nil
		case "fired":
			out.Result, out.Truncated = x.Result, x.Truncated
			out.Message = "条件が成り立ったときの結果。受け取ったので、この見張りは消えた"
		case "expired":
			out.Message = "期限が来るまで、条件は成り立たなかった。この見張りは消えた"
		default:
			out.Message = "のぞき口が続けて失敗したので、止めた(" + x.LastError + ")。この見張りは消えた"
		}
		return out, w.saveWatches(append(ws[:i:i], ws[i+1:]...))
	}
	return WatchTaken{}, fmt.Errorf("見張り %s は無い(もう受け取ったか、外した)。watch の list で確かめる", id)
}

// WatchStop は、見張りを外す。
func (w *World) WatchStop(id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	ws, err := w.loadWatches()
	if err != nil {
		return err
	}
	for i, x := range ws {
		if x.ID == id {
			return w.saveWatches(append(ws[:i:i], ws[i+1:]...))
		}
	}
	return fmt.Errorf("見張り %s は無い", id)
}

func trimResult(v any) (any, bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{"error": "結果を JSON にできなかった"}, true
	}
	if len(b) <= maxWatchResult {
		var plain any
		_ = json.Unmarshal(b, &plain)
		return plain, false
	}
	return map[string]any{"truncated_json": string(b[:maxWatchResult])}, true
}

// TickWatches は、時が来ている見張りを、一回ぶん回す。部屋の時計から間をおいて呼ばれる。
// のぞき口を見ているあいだは鍵を持たない。保存の直前に読み直し、時計が変えたぶんだけを重ねる
// (そのあいだに受け取られたものを、よみがえらせない)。
func (w *World) TickWatches(ctx context.Context, run Probe) (checked, fired int, err error) {
	w.mu.Lock()
	ws, err := w.loadWatches()
	w.mu.Unlock()
	if err != nil {
		return 0, 0, err
	}
	touched := map[string]Watch{}
	for _, x := range ws {
		if x.State != "active" {
			continue
		}
		t := w.now()
		if !t.Before(x.ExpiresAt) {
			x.State, x.FinishedAt = "expired", &t
			touched[x.ID] = x
			continue
		}
		if x.LastChecked != nil && t.Sub(*x.LastChecked) < time.Duration(x.Every)*time.Second {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		checked++
		x.LastChecked, x.Checks = &t, x.Checks+1
		res, perr := run(ctx, x.Probe, x.Args)
		var ok bool
		if perr == nil {
			ok, perr = craft.CheckCond(x.Until, res)
		}
		if perr != nil {
			x.Errors++
			x.LastError = truncate(perr.Error(), 200)
			if x.Errors >= maxErrorsInARow {
				at := w.now()
				x.State, x.FinishedAt = "failed", &at
			}
		} else {
			x.Errors, x.LastError = 0, ""
			if ok {
				at := w.now()
				x.State, x.FiredAt, x.FinishedAt = "fired", &at, &at
				x.Result, x.Truncated = trimResult(res)
				fired++
			}
		}
		touched[x.ID] = x
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	fresh, err := w.loadWatches()
	if err != nil {
		return checked, fired, err
	}
	cutoff := w.now().Add(-keepFinished)
	merged := []Watch{}
	for _, x := range fresh {
		if y, ok := touched[x.ID]; ok {
			x = y
		}
		if x.State != "active" && x.FinishedAt != nil && x.FinishedAt.Before(cutoff) {
			continue // 長く置かれた済みのものは片づける
		}
		merged = append(merged, x)
	}
	if len(touched) > 0 || len(merged) != len(fresh) {
		err = w.saveWatches(merged)
	}
	return checked, fired, err
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// readyWatchesLocked は、受け取りを待っている見張り。
func (w *World) readyWatchesLocked() ([]WatchReady, error) {
	ws, err := w.loadWatches()
	if err != nil {
		return nil, err
	}
	var out []WatchReady
	for _, x := range ws {
		if x.State != "active" {
			out = append(out, WatchReady{ID: x.ID, Name: x.Name, State: x.State})
		}
	}
	return out, nil
}

// WaitOnce は、一つの呼びのあいだだけ、条件が成り立つまで待つ(watch の wait)。
// 時間切れは失敗ではない(Satisfied が false で返る)。
type Waited struct {
	Satisfied bool    `json:"satisfied"`
	Polls     int     `json:"polls"`
	Seconds   float64 `json:"waited_seconds"`
	Result    any     `json:"result,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Message   string  `json:"message"`
}

// Wait は、probe を every ごとに見て、until が成り立つか、seconds が過ぎるまで待つ。
// sleep は試験のために差し替えられる。
func Wait(ctx context.Context, run Probe, probe string, args map[string]any, until string, seconds, every time.Duration,
	now func() time.Time, sleep func(context.Context, time.Duration) error) (Waited, error) {
	if err := craft.ValidCond(until); err != nil {
		return Waited{}, err
	}
	start := now()
	var out Waited
	for {
		res, err := run(ctx, probe, args)
		if err != nil {
			return Waited{}, err
		}
		out.Polls++
		ok, err := craft.CheckCond(until, res)
		if err != nil {
			return Waited{}, err
		}
		out.Result, out.Truncated = trimResult(res)
		out.Seconds = float64(now().Sub(start).Round(100*time.Millisecond)) / float64(time.Second)
		if ok {
			out.Satisfied, out.Message = true, "条件が成り立った"
			return out, nil
		}
		left := seconds - now().Sub(start)
		if left <= 0 {
			out.Message = "時間内には成り立たなかった。もっと長く待つなら、watch の start で部屋に預ける"
			return out, nil
		}
		if err := sleep(ctx, min(every, left)); err != nil {
			out.Message = "待つのを途中でやめた(呼びが切れた)"
			return out, nil
		}
	}
}
