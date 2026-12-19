// Package portion は、朝・昼・夜の分のきまり(world/internal/world/rules/portion.sara)を、
// sara2go で Go にしたもの。portion_gen.go と sara_runtime.go は作ったもので、手で直さない。
// このファイルだけが手で書いた入口。
package portion

import (
	"errors"
	"fmt"
	"sync"
)

// sara2go のランタイムは、呼び出しの深さなどを大域の変数で持つので、一度に一つずつ呼ぶ。
var mu sync.Mutex

// Decide は、様子を渡して、きまりが返した手順の札の名前を、出す順に返す。
// part は「朝」「昼」「夜」。きまりが実行時エラーで止まったときは、その文面を err で返す。
func Decide(part string, reviews, tasks, shiori, tidy int) (steps []string, err error) {
	var p int
	switch part {
	case "朝":
		p = 朝
	case "昼":
		p = 昼
	case "夜":
		p = 夜
	default:
		return nil, fmt.Errorf("分は 朝・昼・夜 のどれか(%q ではない)", part)
	}
	mu.Lock()
	defer mu.Unlock()
	defer guard(&err)
	v := run(portion(Tuple{inj(p, unit), int64(reviews), int64(tasks), int64(shiori), int64(tidy)}))
	for {
		h, t, ok := unconsPair(v)
		if !ok {
			return steps, nil
		}
		s := asInject(h)
		steps = append(steps, ctorName(s.Sum, s.Tag))
		v = t
	}
}

// Examples は、正本の main(例の束)を Go で計算して、isara と同じ形で見せる。
func Examples() (shown string, err error) {
	mu.Lock()
	defer mu.Unlock()
	defer guard(&err)
	defineAll()
	return show(mainValue), nil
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
