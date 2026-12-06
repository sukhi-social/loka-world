package main

// 流れ(run_flow)。flow.mjs の写し。
//   steps: [{id?, tool, args?, when?, on_error?, wait?}]
//   - id … 手順の名前。あとから ${id.result.x} / ${id.ok} / ${id.error} / ${id.wait.satisfied} で使う
//   - when … 合わなければ、その手順を飛ばす {ref, eq|ne|gt|lt|contains|exists} / {all} / {any} / {not}
//   - on_error … "stop"(既定)か "continue"
//   - wait … tool の代わりに書く。{seconds} か {tool,args,until,every,timeout}
//
// 正直さの作法(docs/two-sights.md):
//   - 言った秒数より短く切られた待ちは、satisfied: false・truncated: true・requested_seconds で伝える(status: "timed_out")
//   - 時間切れは失敗ではない。status: "timed_out"、satisfied: false

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

const flowMaxSecondsDefault = 55 // loka と同じ。WORLD_FLOW_MAX_SECONDS(HANDS_FLOW_MAX_SECONDS)で替える

// ── 文脈と、参照 ────────────────────────────────────────────────────

type flowCtx map[string]map[string]any

// lookup は "id.ok" / "id.error" / "id.result.x.y" / "id.wait.satisfied" を読む。
func (c flowCtx) lookup(ref string) (any, bool) {
	parts := strings.SplitN(ref, ".", 2)
	id := parts[0]
	step, ok := c[id]
	if !ok {
		return nil, false
	}
	if len(parts) == 1 {
		return step, true
	}
	return lookupPath(step, parts[1])
}

func lookupPath(v any, p string) (any, bool) {
	for _, k := range strings.Split(p, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok = m[k]
		if !ok {
			return nil, false
		}
	}
	return v, true
}

// ── when ────────────────────────────────────────────────────────────

type When struct {
	Ref         string          `json:"ref,omitempty"`
	Eq          json.RawMessage `json:"eq,omitempty"`
	Ne          json.RawMessage `json:"ne,omitempty"`
	Gt          *float64        `json:"gt,omitempty"`
	Lt          *float64        `json:"lt,omitempty"`
	Contains    string          `json:"contains,omitempty"`
	NotContains string          `json:"not_contains,omitempty"`
	Exists      *bool           `json:"exists,omitempty"`
	All         []When          `json:"all,omitempty"`
	Any         []When          `json:"any,omitempty"`
	Not         *When           `json:"not,omitempty"`
}

func num(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

func (w *When) check(c flowCtx) bool {
	if len(w.All) > 0 {
		for i := range w.All {
			if !w.All[i].check(c) {
				return false
			}
		}
		return true
	}
	if len(w.Any) > 0 {
		for i := range w.Any {
			if w.Any[i].check(c) {
				return true
			}
		}
		return false
	}
	if w.Not != nil {
		return !w.Not.check(c)
	}
	got, ok := c.lookup(w.Ref)
	if w.Exists != nil {
		return *w.Exists == ok
	}
	if !ok {
		return false
	}
	if w.Eq != nil {
		var want any
		if err := json.Unmarshal(w.Eq, &want); err != nil {
			return false
		}
		return fmt.Sprint(got) == fmt.Sprint(want)
	}
	if w.Ne != nil {
		var want any
		if err := json.Unmarshal(w.Ne, &want); err != nil {
			return false
		}
		return fmt.Sprint(got) != fmt.Sprint(want)
	}
	if w.Gt != nil || w.Lt != nil {
		g, ok := num(got)
		if !ok {
			return false
		}
		if w.Gt != nil && !(g > *w.Gt) {
			return false
		}
		if w.Lt != nil && !(g < *w.Lt) {
			return false
		}
		return true
	}
	if w.Contains != "" {
		return strings.Contains(fmt.Sprint(got), w.Contains)
	}
	if w.NotContains != "" {
		return !strings.Contains(fmt.Sprint(got), w.NotContains)
	}
	// 比較子が無い when は、「ref が、まっとうな値を指している」の意味。
	// ({"ref":"c.ok"} で、前の手が成功していたら実行 ── 一番自然な書きかた。)
	switch g := got.(type) {
	case nil:
		return false
	case bool:
		return g
	case string:
		return g != ""
	case float64:
		return g != 0
	}
	return true
}

// ── ${} の、埋め ────────────────────────────────────────────────────

var refRe = regexp.MustCompile(`\$\{([^}]+)\}`)

func resolveArgs(args map[string]any, c flowCtx) map[string]any {
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = resolveVal(v, c)
	}
	return out
}

func resolveVal(v any, c flowCtx) any {
	switch t := v.(type) {
	case string:
		if m := refRe.FindStringSubmatch(t); m != nil && refRe.FindAllStringIndex(t, -1) != nil &&
			refRe.FindAllStringIndex(t, -1)[0][0] == 0 && refRe.FindAllStringIndex(t, -1)[0][1] == len(t) {
			if got, ok := c.lookup(m[1]); ok {
				return got // ひとつの参照そのものなら、型を保って渡す
			}
		}
		return refRe.ReplaceAllStringFunc(t, func(s string) string {
			ref := s[2 : len(s)-1]
			if got, ok := c.lookup(ref); ok {
				return fmt.Sprint(got)
			}
			return s // 述べてもらえなかった参照は、そのまま残す(黙って消さない)
		})
	case map[string]any:
		return resolveArgs(t, c)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = resolveVal(e, c)
		}
		return out
	}
	return v
}

// ── 流れ ────────────────────────────────────────────────────────────

type Step struct {
	ID      string         `json:"id,omitempty"`
	Tool    string         `json:"tool,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
	When    *When          `json:"when,omitempty"`
	OnError string         `json:"on_error,omitempty"`
	Wait    *WaitSpec      `json:"wait,omitempty"`
}

type WaitSpec struct {
	Seconds  *float64       `json:"seconds,omitempty"`
	Tool     string         `json:"tool,omitempty"`
	Args     map[string]any `json:"args,omitempty"`
	Until    *When          `json:"until,omitempty"`
	Every    *float64       `json:"every,omitempty"`
	EveryRef string         `json:"every_ref,omitempty"`
	Timeout  *float64       `json:"timeout,omitempty"`
}

type StepResult struct {
	ID     string         `json:"id,omitempty"`
	Tool   string         `json:"tool,omitempty"`
	Status string         `json:"status"` // ok | failed | skipped | timed_out
	Result any            `json:"result,omitempty"`
	Error  string         `json:"error,omitempty"`
	Wait   map[string]any `json:"wait,omitempty"`
}

type FlowResult struct {
	Ok        bool         `json:"ok"`
	StoppedAt string       `json:"stopped_at,omitempty"`
	Steps     []StepResult `json:"steps"`
}

// toolFunc は、流れが呼べる道具。名前は、ファミリーの呼びかた(tool + args.do)。
type toolFunc func(ctx context.Context, tool string, args map[string]any) (any, error)

func runFlow(ctx context.Context, steps []Step, call toolFunc, maxSeconds float64) FlowResult {
	res := FlowResult{Ok: true}
	c := flowCtx{}
	start := time.Now()
	remaining := func() float64 {
		return maxSeconds - time.Since(start).Seconds()
	}
	for i, step := range steps {
		id := step.ID
		if id == "" {
			id = fmt.Sprintf("s%d", i+1)
		}
		if step.When != nil && !step.When.check(c) {
			res.Steps = append(res.Steps, StepResult{ID: id, Tool: step.Tool, Status: "skipped"})
			continue
		}
		// 待つ。tool の代わりに wait。
		if step.Wait != nil {
			sr, dur := doWait(ctx, step, c, call, remaining)
			if dur > maxSeconds*0 { // budget の減りは remaining() が見る
				_ = dur
			}
			c[id] = map[string]any{"wait": sr.Wait, "ok": sr.Status == "ok", "result": sr.Result}
			if sr.Status == "timed_out" && step.OnError == "stop" {
				res.Steps = append(res.Steps, *sr)
				res.Ok = false
				res.StoppedAt = id
				return res
			}
			res.Steps = append(res.Steps, *sr)
			continue
		}
		if step.Tool == "" {
			res.Steps = append(res.Steps, StepResult{ID: id, Status: "failed", Error: "tool か wait の、どちらかを書く"})
			res.Ok = false
			res.StoppedAt = id
			return res
		}
		if step.Tool == "run_flow" {
			res.Steps = append(res.Steps, StepResult{ID: id, Tool: step.Tool, Status: "failed",
				Error: "run_flow の中に run_flow は、置けない(入れ子にしない)"})
			res.Ok = false
			res.StoppedAt = id
			return res
		}
		args := resolveArgs(step.Args, c)
		got, err := call(ctx, step.Tool, args)
		if err != nil {
			c[id] = map[string]any{"ok": false, "error": err.Error()}
			res.Steps = append(res.Steps, StepResult{ID: id, Tool: step.Tool, Status: "failed", Error: err.Error()})
			if step.OnError != "continue" {
				res.Ok = false
				res.StoppedAt = id
				return res
			}
			continue
		}
		c[id] = map[string]any{"ok": true, "result": toMap(got)}
		res.Steps = append(res.Steps, StepResult{ID: id, Tool: step.Tool, Status: "ok", Result: got})
	}
	return res
}

// doWait は、待つ。素の秒数と、道具の条件の、両方。
func doWait(ctx context.Context, step Step, c flowCtx, call toolFunc, remaining func() float64) (*StepResult, float64) {
	w := step.Wait
	id := step.ID
	started := time.Now()
	waited := func() float64 { return math.Round(time.Since(started).Seconds()*10) / 10 }

	if w.Tool == "" {
		want := 0.0
		if w.Seconds != nil {
			want = *w.Seconds
		}
		want = clampN(want, 0, 3600)
		actual := math.Min(want, remaining())
		truncated := actual < want
		if actual > 0 {
			select {
			case <-time.After(time.Duration(actual * float64(time.Second))):
			case <-ctx.Done():
				truncated = true
			}
		}
		// 打ち切りは、満足ではない(lean/Loka/TwoSights.lean の Honest)。
		waitMap := map[string]any{"satisfied": !truncated, "polls": 0, "waited_seconds": waited()}
		status := "ok"
		if truncated {
			waitMap["truncated"] = true
			waitMap["requested_seconds"] = math.Round(want*10) / 10
			status = "timed_out"
		}
		return &StepResult{ID: id, Status: status, Wait: waitMap}, waited()
	}

	every := 5.0
	if w.Every != nil {
		every = clampN(*w.Every, 1, 300)
	}
	timeout := 30.0
	if w.Timeout != nil {
		timeout = clampN(*w.Timeout, 1, 3600)
	}
	deadline := time.Now().Add(time.Duration(math.Min(timeout, remaining()) * float64(time.Second)))
	var last any
	polls := 0
	for {
		if ctx.Err() != nil {
			break
		}
		got, err := call(ctx, w.Tool, resolveArgs(w.Args, c))
		polls++
		if err == nil {
			last = got
			c[id] = map[string]any{"ok": true, "result": toMap(got)}
		} else {
			c[id] = map[string]any{"ok": false, "error": err.Error()}
		}
		if err == nil && w.Until != nil && w.Until.check(c) {
			return &StepResult{ID: id, Tool: w.Tool, Status: "ok", Result: got,
				Wait: map[string]any{"tool": w.Tool, "satisfied": true, "polls": polls, "waited_seconds": waited()}}, waited()
		}
		if !time.Now().Before(deadline) {
			return &StepResult{ID: id, Tool: w.Tool, Status: "timed_out", Result: last,
				Wait: map[string]any{"tool": w.Tool, "satisfied": false, "polls": polls, "waited_seconds": waited()}}, waited()
		}
		gap := every
		if w.EveryRef != "" {
			if hint, ok := c.lookup(w.EveryRef); ok {
				if h, ok2 := num(hint); ok2 && h > 0 {
					gap = math.Max(every, math.Min(h, 300))
				}
			}
		}
		left := time.Until(deadline)
		if time.Duration(gap*float64(time.Second)) > left {
			gap = left.Seconds()
		}
		if gap <= 0 {
			continue
		}
		select {
		case <-time.After(time.Duration(gap * float64(time.Second))):
		case <-ctx.Done():
		}
	}
	return &StepResult{ID: id, Tool: w.Tool, Status: "timed_out",
		Wait: map[string]any{"tool": w.Tool, "satisfied": false, "polls": polls, "waited_seconds": waited()}}, waited()
}

// toMap は、結果を JSON の丸めで map にする(${id.result.x} が、構造体の型に寄らないで読めるように)。
func toMap(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(data, &out); err != nil {
		return v
	}
	return out
}

func clampN(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}
