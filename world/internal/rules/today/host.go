// Package today は、窓口の「今日」の部品(world/internal/world/rules/today.sara)を、
// sara2go で Go にしたもの。today_gen.go と sara_runtime.go は作ったもので、手で直さない。
// このファイルだけが手で書いた入口: 部品が頼むデータを渡し、返った View を ui の部品に読み替える。
package today

import (
	"errors"
	"sync"

	"loka/world/internal/ui"
)

// Task は、やること一つ。
type Task struct{ ID, Content string }

// Data は、部品が頼めるもの。どれも読むだけ。
type Data struct {
	Shiori func() (project, done, next string, ok bool)
	Tasks  func(limit int) ([]Task, error)
}

const (
	maxNeeds = 20 // 一枚の頁が Need できる回数
	maxTasks = 50
)

// sara2go のランタイムは大域の状態を持つので、一度に一つずつ呼ぶ。
var mu sync.Mutex

// Build は、部品を動かして、できた画面を返す。limit は、やることを何件まで見せるか。
func Build(d Data, limit int) (node ui.Node, err error) {
	mu.Lock()
	defer mu.Unlock()
	defer guard(&err)
	page := asInject(run(today(int64(limit))))
	for range maxNeeds {
		if page.Sum*256+page.Tag == Done {
			return view(page.P), nil
		}
		q, k := open2(page.P)
		a, err := d.answer(asInject(q))
		if err != nil {
			return ui.Node{}, err
		}
		page = asInject(run(apply(k, a)))
	}
	return ui.Node{}, errors.New("部品がデータを頼みすぎている")
}

func (d Data) answer(q Inject) (any, error) {
	switch q.Sum*256 + q.Tag {
	case いまのしおり:
		if p, done, next, ok := d.Shiori(); ok {
			return inj(しおり, Tuple{p, done, next}), nil
		}
	case ひらいたやること:
		n, _ := q.P.(int64)
		ts, err := d.Tasks(int(max(0, min(n, maxTasks))))
		if err != nil {
			return nil, err
		}
		xs := make([]any, len(ts))
		for i, t := range ts {
			xs[i] = Tuple{t.ID, t.Content}
		}
		return inj(やること, mkList(xs...)), nil
	}
	return inj(無い, unit), nil
}

// view は、std.ui の View を読む。構成子の番号は、std.ui の宣言の順(ui の定数と同じ順)。
func view(v any) ui.Node {
	s := asInject(v)
	n := ui.Node{Kind: ui.Kind(s.Tag)}
	switch n.Kind {
	case ui.Text:
		style, text := open2(s.P)
		n.Style = ui.Style(asInject(style).Tag)
		n.Text, _ = text.(string)
	case ui.Column, ui.Row:
		gap, xs := open2(s.P)
		n.Gap = ui.Gap(asInject(gap).Tag)
		n.Children = views(xs)
	case ui.Card:
		n.Children = []ui.Node{view(s.P)}
	case ui.List:
		n.Children = views(s.P)
	case ui.Padding:
		gap, x := open2(s.P)
		n.Gap = ui.Gap(asInject(gap).Tag)
		n.Children = []ui.Node{view(x)}
	case ui.Link:
		to, x := open2(s.P)
		// 先: 1 = 外部 URL、2 = 内部 (種類 | 鍵)
		if t := asInject(to); t.Tag == 1 {
			n.URL, _ = t.P.(string)
		} else {
			n.Ref = ref(open2(t.P))
		}
		n.Children = []ui.Node{view(x)}
	case ui.Tag:
		kind, key, x := open3(s.P)
		n.Ref = ref(kind, key)
		n.Children = []ui.Node{view(x)}
	}
	return n
}

func views(xs any) (out []ui.Node) {
	for {
		h, t, ok := unconsPair(xs)
		if !ok {
			return out
		}
		out = append(out, view(h))
		xs = t
	}
}

// guard は、ランタイムの実行時エラーを err にし、次の呼び出しのために大域の状態を戻す。
func guard(err *error) {
	if r := recover(); r != nil {
		depth, pending = 0, nil
		if e, ok := r.(rtError); ok {
			*err = errors.New("実行時エラー: " + string(e))
			return
		}
		panic(r)
	}
}

func ref(kind, key any) ui.Ref {
	k, _ := kind.(string)
	v, _ := key.(string)
	return ui.Ref{Kind: k, Key: v}
}
