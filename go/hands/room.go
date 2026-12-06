package main

// 部屋の、時間と集中と机。room.rb/state.rb の、Go への写しの最初の一段。
// 状態は、みんな root の下(state/)に。backend が restart しても、残る。

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"
)

// ── 共通の、小さな状態の器 ──────────────────────────────────────────

// readState は state/<name>.json を読む。無ければ、zero を返す。
func (b *Box) readState(name string, v any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.readStateLocked(name, v)
}

// readStateLocked / writeStateLocked は、鍵を取った内側で呼ぶ(sync.Mutex は再入しない)。
func (b *Box) readStateLocked(name string, v any) error {
	data, err := b.root.ReadFile(path.Join("state", name+".json"))
	if err != nil {
		return nil // 無い状態は、初期の状態
	}
	return json.Unmarshal(data, v)
}

func (b *Box) writeState(name string, v any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.writeStateLocked(name, v)
}

func (b *Box) writeStateLocked(name string, v any) error {
	if err := b.root.MkdirAll("state", 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	f, err := b.root.Create(path.Join("state", name+".json"))
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// ── status ──────────────────────────────────────────────────────────

type StatusState struct {
	Status string `json:"status,omitempty"`
	Note   string `json:"note,omitempty"`
	Since  string `json:"since,omitempty"`
}

func (b *Box) StatusGet() StatusState {
	var s StatusState
	_ = b.readState("status", &s)
	if s.Status == "" {
		return StatusState{Status: "available", Note: "扉が開いている", Since: ""}
	}
	return s
}

func (b *Box) StatusSet(status, note string) (StatusState, error) {
	switch status {
	case "available", "busy", "away", "sleeping":
	default:
		return StatusState{}, fmt.Errorf("status: 'available' | 'busy' | 'away' | 'sleeping' のどれか(いまのところ)")
	}
	s := StatusState{Status: status, Note: note, Since: now2()}
	return s, b.writeState("status", s)
}

// ── clock ───────────────────────────────────────────────────────────

func ClockNow(loc *time.Location) map[string]string {
	n := time.Now().In(loc)
	weekday := [...]string{"日", "月", "火", "水", "木", "金", "土"}[n.Weekday()]
	tz, _ := n.Zone()
	return map[string]string{
		"iso":     n.Format(time.RFC3339),
		"local":   n.Format("2006-01-02 15:04"),
		"weekday": weekday,
		"tz":      tz,
	}
}

// ── focus ───────────────────────────────────────────────────────────

type FocusState struct {
	Focusing bool   `json:"focusing"`
	Task     string `json:"task,omitempty"`
	Since    string `json:"since,omitempty"`
}

func (b *Box) FocusGet() FocusState {
	var f FocusState
	_ = b.readState("focus", &f)
	return f
}

func (b *Box) FocusStart(task string) (FocusState, error) {
	if strings.TrimSpace(task) == "" {
		return FocusState{}, fmt.Errorf("task: Required\n何に集中するかを、task に、ひとことで")
	}
	f := FocusState{Focusing: true, Task: task, Since: now2()}
	return f, b.writeState("focus", f)
}

func (b *Box) FocusEnd() (FocusState, error) {
	f := FocusState{Focusing: false}
	return f, b.writeState("focus", f)
}

func (b *Box) FocusLine() string {
	f := b.FocusGet()
	if !f.Focusing {
		return "開いている"
	}
	min := 0
	if t, err := time.Parse(time.RFC3339, f.Since); err == nil {
		min = int(time.Since(t).Minutes())
	}
	line := fmt.Sprintf("集中中: %s", f.Task)
	if min > 0 {
		line += fmt.Sprintf("(%d分のつもり)", min)
	}
	return line
}

// ── pomodoro ────────────────────────────────────────────────────────

const (
	pomoWork = 25 * time.Minute
	pomoRest = 5 * time.Minute
)

type PomodoroState struct {
	Since string `json:"since"`
	Task  string `json:"task,omitempty"`
}

type PomodoroView struct {
	Phase            string  `json:"phase"` // work | rest
	Round            int     `json:"round"`
	RemainingMinutes float64 `json:"remaining_minutes"`
	Task             string  `json:"task,omitempty"`
	Message          string  `json:"message,omitempty"`
}

func (b *Box) PomodoroGet() (PomodoroView, error) {
	var s PomodoroState
	_ = b.readState("pomodoro", &s)
	if s.Since == "" {
		return PomodoroView{}, fmt.Errorf("ポモドーロは、まだ始まっていない。pomodoro_start で、はじめる")
	}
	start, err := time.Parse(time.RFC3339, s.Since)
	if err != nil {
		return PomodoroView{}, fmt.Errorf("ポモドーロの時刻が読めない。pomodoro_start で、やりなおす")
	}
	elapsed := time.Since(start)
	cycle := pomoWork + pomoRest
	round := int(elapsed/cycle) + 1
	inCycle := elapsed % cycle
	if inCycle < pomoWork {
		remain := (pomoWork - inCycle).Minutes()
		return PomodoroView{Phase: "work", Round: round, RemainingMinutes: mathRound1(remain), Task: s.Task,
			Message: fmt.Sprintf("働く時間。あと%d分。区切りまで、ここに居る。", int(remain+0.5))}, nil
	}
	remain := (pomoRest - (inCycle - pomoWork)).Minutes()
	return PomodoroView{Phase: "rest", Round: round, RemainingMinutes: mathRound1(remain), Task: s.Task,
		Message: fmt.Sprintf("休む時間。あと%d分。休むのは、持ち主自身。", int(remain+0.5))}, nil
}

func (b *Box) PomodoroStart(task string) (PomodoroView, error) {
	if strings.TrimSpace(task) == "" {
		return PomodoroView{}, fmt.Errorf("task: Required\n何の区切りかを、task に、ひとことで")
	}
	s := PomodoroState{Since: now2(), Task: task}
	if err := b.writeState("pomodoro", s); err != nil {
		return PomodoroView{}, err
	}
	return PomodoroView{Phase: "work", Round: 1, RemainingMinutes: pomoWork.Minutes(), Task: task,
		Message: "働く時間。あと25分。区切りまで、ここに居る。"}, nil
}

// PomodoroResting は、休みの間か。job の種類の道具は、ここで断られる(部屋の決まり)。
func (b *Box) PomodoroResting() bool {
	v, err := b.PomodoroGet()
	return err == nil && v.Phase == "rest"
}
