package main

// 見張り(watch)。待つことを、loka の時計に預ける。
//   watch_start {name, tool, args, until, every, days} … 預ける(読むだけの道具に限る)
//   watch_list                                          … 預けたものの一覧
//   watch_take {id}                                     … 届いたものを受け取る(受け取ると消える)
//
// 作法(loka と同じ):
//   - 見張れるのは、読むだけの道具(L1・L6)。書く道具を、勝手に繰り返さない
//   - 見張りが見張りを増やさない(run_flow も watch も預けない)
//   - 届いたものは、受け取るまで、消えずに残る(state/watches.json)

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type WatchState string

const (
	WatchActive    WatchState = "active"
	WatchDelivered WatchState = "delivered"
	WatchExpired   WatchState = "expired"
	WatchStopped   WatchState = "stopped"
)

type Watch struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args,omitempty"`
	Until   *When          `json:"until"`
	Every   int            `json:"every"` // 秒
	Days    int            `json:"days"`
	Created string         `json:"created_at"`
	Expires string         `json:"expires_at"`
	State   WatchState     `json:"state"`
	Checks  int            `json:"checks"`
	Result  any            `json:"result,omitempty"`
	Reason  string         `json:"reason,omitempty"`
}

// watchable は、時計が見てよい道具(読むだけ)。loka の WATCH_EXCLUDED の、Go 側。
func watchable(tool string) bool {
	switch tool {
	case "status_get", "clock_now", "task_list", "desk_tree", "desk_read", "focus_status", "pomodoro_get":
		return true
	}
	return false // 日記は、見張りに預けない(流れ作業にしない)。書く道具も、預けない
}

type WatchEngine struct {
	box  *Box
	call toolFunc
	mu   sync.Mutex
	life context.Context
}

func NewWatchEngine(b *Box, call toolFunc, life context.Context) *WatchEngine {
	return &WatchEngine{box: b, call: call, life: life}
}

func (e *WatchEngine) load() []Watch {
	var ws []Watch
	_ = e.box.readState("watches", &ws)
	return ws
}

func (e *WatchEngine) save(ws []Watch) error {
	return e.box.writeState("watches", ws)
}

// Resume は、落ちているあいだに預かっていた見張りを、もう一度回し始める。
func (e *WatchEngine) Resume() {
	for _, w := range e.load() {
		if w.State == WatchActive {
			go e.loop(w.ID)
		}
	}
}

func (e *WatchEngine) Start(name, tool string, args map[string]any, until *When, every, days int) (Watch, error) {
	if strings.TrimSpace(name) == "" {
		return Watch{}, fmt.Errorf("name: Required\n何を待つかの名前を、name に。届いたときに、これが見える")
	}
	if !watchable(tool) {
		return Watch{}, fmt.Errorf("tool: 見張れるのは、読むだけの道具(status_get・clock_now・task_list・desk_tree・focus_status・pomodoro_get)。%s は預けられない", tool)
	}
	if until == nil {
		return Watch{}, fmt.Errorf("until: Required\n成り立ったら届ける条件を、until に。when と同じ形のオブジェクトで:\n  例: { \"ref\": \"me.result\", \"contains\": \"探す言葉\" }(自分の結果は me.result)\n  例: { \"ref\": \"me.result.phase\", \"eq\": \"rest\" }")
	}
	if every < 60 {
		return Watch{}, fmt.Errorf("every: 60 秒以上で(見張りは、ゆっくり見るもの。覗きに来ないためにも)")
	}
	if days <= 0 {
		days = 7
	}
	if days > 30 {
		return Watch{}, fmt.Errorf("days: 最長 30 日で")
	}
	w := Watch{
		ID:      fmt.Sprintf("w%s", time.Now().Format("060102150405")),
		Name:    name,
		Tool:    tool,
		Args:    args,
		Until:   until,
		Every:   every,
		Days:    days,
		Created: now2(),
		Expires: time.Now().AddDate(0, 0, days).Format(time.RFC3339),
		State:   WatchActive,
	}
	e.mu.Lock()
	ws := e.load()
	ws = append(ws, w)
	err := e.save(ws)
	e.mu.Unlock()
	if err != nil {
		return Watch{}, err
	}
	go e.loop(w.ID)
	return w, nil
}

func (e *WatchEngine) List() []Watch {
	now := time.Now()
	ws := e.load()
	for i := range ws {
		if ws[i].State == WatchActive {
			if exp, err := time.Parse(time.RFC3339, ws[i].Expires); err == nil && now.After(exp) {
				ws[i].State = WatchExpired
				ws[i].Reason = "期限が来た"
			}
		}
	}
	_ = e.save(ws)
	return ws
}

func (e *WatchEngine) Take(id string) (Watch, bool) {
	ws := e.load()
	now := time.Now()
	for i := range ws {
		if ws[i].ID != id {
			continue
		}
		w := ws[i]
		if w.State == WatchActive {
			if exp, err := time.Parse(time.RFC3339, w.Expires); err == nil && now.After(exp) {
				ws[i].State = WatchExpired
				ws[i].Reason = "期限が来た"
			}
		}
		switch ws[i].State {
		case WatchDelivered, WatchExpired, WatchStopped:
			// 受け取る(消える)。止まったもの・切れたものも、そう伝えて消える。
			taken := ws[i]
			ws = append(ws[:i], ws[i+1:]...)
			_ = e.save(ws)
			return taken, true
		default: // active … 様子だけ返して、消さない
			return w, false
		}
	}
	return Watch{}, false
}

func (e *WatchEngine) Stop(id string) (Watch, bool) {
	ws := e.load()
	for i := range ws {
		if ws[i].ID == id && ws[i].State == WatchActive {
			ws[i].State = WatchStopped
			ws[i].Reason = "外された"
			stopped := ws[i]
			_ = e.save(ws)
			return stopped, true
		}
	}
	return Watch{}, false
}

// loop は、条件が成り立つまで、every 秒ごとに見に行く。
func (e *WatchEngine) loop(id string) {
	for {
		e.mu.Lock()
		ws := e.load()
		var w Watch
		found := false
		for _, x := range ws {
			if x.ID == id {
				w = x
				found = true
			}
		}
		e.mu.Unlock()
		if !found || w.State != WatchActive {
			return
		}
		exp, err := time.Parse(time.RFC3339, w.Expires)
		if err == nil && time.Now().After(exp) {
			e.mark(id, WatchExpired, "期限が来た", nil)
			return
		}

		got, callErr := e.call(e.life, w.Tool, w.Args)
		e.mu.Lock()
		ws = e.load()
		for i := range ws {
			if ws[i].ID != id || ws[i].State != WatchActive {
				continue
			}
			ws[i].Checks++
			if callErr == nil {
				ws[i].Result = got
				// 自分の結果は、実の id でも、me でも参照できる。
				// (呼ぶ側は、id が時刻から決まることを、知らないでよい。)
				c := flowCtx{w.ID: map[string]any{"ok": true, "result": got},
					"me": map[string]any{"ok": true, "result": got}}
				if w.Until == nil || w.Until.check(c) {
					ws[i].State = WatchDelivered
				}
			}
		}
		done := false
		for _, x := range ws {
			if x.ID == id {
				done = x.State == WatchDelivered
			}
		}
		e.save(ws)
		e.mu.Unlock()
		if done {
			return
		}

		select {
		case <-time.After(time.Duration(w.Every) * time.Second):
		case <-e.life.Done():
			return
		}
	}
}

func (e *WatchEngine) mark(id string, st WatchState, reason string, result any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ws := e.load()
	for i := range ws {
		if ws[i].ID == id && ws[i].State == WatchActive {
			ws[i].State = st
			ws[i].Reason = reason
			if result != nil {
				ws[i].Result = result
			}
		}
	}
	_ = e.save(ws)
}
