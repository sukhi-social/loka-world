package craft

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

// MaxCond は、条件式の長さの上限。
const MaxCond = 500

// condSteps は、条件ひとつに使ってよい手数。条件は小さく、すぐ終わるもの。
const condSteps = 100_000

// CheckCond は、見張りと待ちの条件(until)を、Starlark の式として読む。
// 式の中では result(いま見た結果)が使える。真なら true。
// 書き込み・読み込み・load は無い。式は一つだけ(文は書けない)。
func CheckCond(expr string, result any) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false, errors.New("until(条件)が空。たとえば len(result) > 0")
	}
	if len(expr) > MaxCond {
		return false, fmt.Errorf("until は %d 字まで", MaxCond)
	}
	// 結果は JSON の形にそろえてから渡す(構造体のままでは、式から読めない)。
	var plain any
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return false, fmt.Errorf("結果を条件に渡せない: %v", err)
		}
		if err := json.Unmarshal(b, &plain); err != nil {
			return false, fmt.Errorf("結果を条件に渡せない: %v", err)
		}
	}
	rv, err := toStarlark(plain)
	if err != nil {
		return false, err
	}
	th := &starlark.Thread{Name: "until", Load: func(*starlark.Thread, string) (starlark.StringDict, error) {
		return nil, errors.New("load は使えない")
	}}
	th.SetMaxExecutionSteps(condSteps)
	v, err := starlark.EvalOptions(&syntax.FileOptions{}, th, "until", expr, starlark.StringDict{"result": rv})
	if err != nil {
		return false, fmt.Errorf("until を読めない: %v", err)
	}
	return bool(v.Truth()), nil
}

// ValidCond は、条件の形だけを、預かる前に確かめる(いつか動いたときに初めて壊れる、をなくす)。
func ValidCond(expr string) error {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return errors.New("until(条件)が空。たとえば len(result) > 0")
	}
	if len(expr) > MaxCond {
		return fmt.Errorf("until は %d 字まで", MaxCond)
	}
	if _, err := (&syntax.FileOptions{}).ParseExpr("until", expr, 0); err != nil {
		return fmt.Errorf("until を読めない: %v", err)
	}
	return nil
}
