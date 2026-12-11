// Package craft は、道具の育て方(docs/world-design.md 段階 3)。
//
// 試しの道具は、案件の中で育てる: desk/<project>/tools/<name>.star(Starlark)。
// 動かすときは箱の中だけ。見えるのは desk/<project>/ の下だけで、書くのも そこ(tools/ は除く)だけ。
// 外(ネットワーク・ほかの案件・書庫・共有・部屋の記録)には、道そのものが無い。
// 時間と歩数には上限があり、返しの大きさにも上限がある。
//
// 人が窓口で確かめた道具だけが、部屋の道具に上がる(上げるのは world と window の仕事)。
// 上がった道具も、同じ箱の中で動く。
package craft

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.starlark.net/lib/json"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"loka/world/internal/room"
)

const (
	MaxSteps   = 5_000_000
	Timeout    = 5 * time.Second
	MaxOutput  = 64 * 1024
	MaxSource  = 64 * 1024
	MaxWrites  = 20
	ToolsDir   = "tools"
	SourceExt  = ".star"
	EntryPoint = "run"
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
var projectRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidName は、道具の名前の形を確かめる。
func ValidName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("道具の名前は、英小文字ではじまる英小文字・数字・_ で 32 字まで(%q ではない)", name)
	}
	return nil
}

// ValidProject は、案件の名前の形を確かめる。
func ValidProject(p string) error {
	if !projectRe.MatchString(p) || strings.Contains(p, "..") {
		return fmt.Errorf("案件は desk/<project> のフォルダー名ひとつ(%q ではない)", p)
	}
	return nil
}

// TrialPath は、試しの道具の置き場所。
func TrialPath(project, name string) string {
	return path.Join("desk", project, ToolsDir, name+SourceExt)
}

// ParseTrialPath は、desk/<project>/tools/<name>.star を分ける。
func ParseTrialPath(p string) (project, name string, err error) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) != 4 || parts[0] != "desk" || parts[2] != ToolsDir || !strings.HasSuffix(parts[3], SourceExt) {
		return "", "", fmt.Errorf("試しの道具は desk/<project>/tools/<name>.star に置く(%q ではない)", p)
	}
	project, name = parts[1], strings.TrimSuffix(parts[3], SourceExt)
	if err := ValidProject(project); err != nil {
		return "", "", err
	}
	return project, name, ValidName(name)
}

// Box は、道具が触れる部屋の手。room.Box がこれを満たす。
type Box interface {
	Read(p string) (string, bool, error)
	Write(p, text string, now time.Time) (string, error)
	Tree(p string, depth int) ([]room.Entry, error)
}

// Result は、一回動かした結果。
type Result struct {
	Value  any      `json:"value"`
	Wrote  []string `json:"wrote,omitempty"`
	Prints []string `json:"prints,omitempty"`
	Steps  uint64   `json:"steps"`
}

// Run は、src を project の箱の中で動かし、run(args) の返しを返す。
func Run(ctx context.Context, box Box, now func() time.Time, project, name string, src []byte, args map[string]any) (Result, error) {
	if err := ValidProject(project); err != nil {
		return Result{}, err
	}
	if len(src) > MaxSource {
		return Result{}, fmt.Errorf("道具の本文は %d KiB まで", MaxSource/1024)
	}
	base := path.Join("desk", project)
	var res Result

	inScope := func(p string, writing bool) (string, error) {
		p = strings.TrimSpace(p)
		if p == "" {
			return base, nil
		}
		if strings.HasPrefix(p, "/") {
			return "", fmt.Errorf("道は %s/ からの相対で書く(%q)", base, p)
		}
		full := path.Clean(path.Join(base, p))
		if full != base && !strings.HasPrefix(full, base+"/") {
			return "", fmt.Errorf("%q は箱の外。道具が触れられるのは %s/ の下だけ", p, base)
		}
		if writing && (full == path.Join(base, ToolsDir) || strings.HasPrefix(full, path.Join(base, ToolsDir)+"/")) {
			return "", fmt.Errorf("道具は tools/ には書けない(自分や仲間を書き換えない)")
		}
		return full, nil
	}

	readFn := starlark.NewBuiltin("read", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var p string
		if err := starlark.UnpackArgs(b.Name(), args, kw, "path", &p); err != nil {
			return nil, err
		}
		full, err := inScope(p, false)
		if err != nil {
			return nil, err
		}
		text, trunc, err := box.Read(full)
		if err != nil {
			return nil, err
		}
		if trunc {
			return nil, fmt.Errorf("%q は大きすぎて読み切れない(64KiB まで)", p)
		}
		return starlark.String(text), nil
	})
	lsFn := starlark.NewBuiltin("ls", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		p := ""
		if err := starlark.UnpackArgs(b.Name(), args, kw, "path?", &p); err != nil {
			return nil, err
		}
		full, err := inScope(p, false)
		if err != nil {
			return nil, err
		}
		es, err := box.Tree(full, 1)
		if err != nil {
			return nil, err
		}
		var out []starlark.Value
		for _, e := range es {
			d := starlark.NewDict(3)
			d.SetKey(starlark.String("path"), starlark.String(strings.TrimPrefix(e.Path, base+"/")))
			d.SetKey(starlark.String("dir"), starlark.Bool(e.Dir))
			d.SetKey(starlark.String("size"), starlark.MakeInt64(e.Size))
			out = append(out, d)
		}
		return starlark.NewList(out), nil
	})
	writeFn := starlark.NewBuiltin("write", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var p, text string
		if err := starlark.UnpackArgs(b.Name(), args, kw, "path", &p, "text", &text); err != nil {
			return nil, err
		}
		if len(res.Wrote) >= MaxWrites {
			return nil, fmt.Errorf("一回に書けるのは %d ファイルまで", MaxWrites)
		}
		full, err := inScope(p, true)
		if err != nil {
			return nil, err
		}
		if full == base {
			return nil, errors.New("ファイルの道を書く")
		}
		if _, err := box.Write(full, text, now()); err != nil {
			return nil, err
		}
		res.Wrote = append(res.Wrote, full)
		return starlark.None, nil
	})
	nowFn := starlark.NewBuiltin("now", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		if err := starlark.UnpackArgs(b.Name(), args, kw); err != nil {
			return nil, err
		}
		return starlark.String(now().Format(time.RFC3339)), nil
	})

	predeclared := starlark.StringDict{
		"read": readFn, "ls": lsFn, "write": writeFn, "now": nowFn, "json": json.Module,
	}
	thread := &starlark.Thread{
		Name: name,
		Print: func(_ *starlark.Thread, msg string) {
			if len(res.Prints) < 50 {
				res.Prints = append(res.Prints, msg)
			}
		},
		Load: func(_ *starlark.Thread, module string) (starlark.StringDict, error) {
			return nil, errors.New("load は使えない。ひとつの道具は、ひとつのファイルで書く")
		},
	}
	thread.SetMaxExecutionSteps(MaxSteps)
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { thread.Cancel("時間切れ(5 秒)") })
	defer stop()

	fail := func(err error) (Result, error) {
		if len(res.Wrote) > 0 {
			err = fmt.Errorf("%w(止まる前に書いたもの: %s。前の版は .trash にある)", err, strings.Join(res.Wrote, "、"))
		}
		return res, err
	}

	opts := &syntax.FileOptions{While: true, TopLevelControl: true, GlobalReassign: true}
	globals, err := starlark.ExecFileOptions(opts, thread, name+SourceExt, src, predeclared)
	if err != nil {
		return fail(explain(err))
	}
	fn, ok := globals[EntryPoint].(starlark.Callable)
	if !ok {
		return res, errors.New("道具には def run(args): を書く。args は呼ぶときの引数(dict)")
	}
	sargs, err := toStarlark(args)
	if err != nil {
		return res, err
	}
	v, err := starlark.Call(thread, fn, starlark.Tuple{sargs}, nil)
	res.Steps = thread.ExecutionSteps()
	if err != nil {
		return fail(explain(err))
	}
	out, err := fromStarlark(v, 0)
	if err != nil {
		return fail(err)
	}
	if size := approxSize(out); size > MaxOutput {
		return fail(fmt.Errorf("返しが大きすぎる(%d KiB まで)。まとめてから返すか、write で机に置く", MaxOutput/1024))
	}
	res.Value = out
	return res, nil
}

func explain(err error) error {
	var ee *starlark.EvalError
	if errors.As(err, &ee) {
		return fmt.Errorf("道具が止まった: %s", ee.Backtrace())
	}
	return fmt.Errorf("道具が止まった: %w", err)
}

func toStarlark(v any) (starlark.Value, error) {
	switch x := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(x), nil
	case string:
		return starlark.String(x), nil
	case float64:
		if x == float64(int64(x)) {
			return starlark.MakeInt64(int64(x)), nil
		}
		return starlark.Float(x), nil
	case int:
		return starlark.MakeInt(x), nil
	case []any:
		l := make([]starlark.Value, 0, len(x))
		for _, e := range x {
			sv, err := toStarlark(e)
			if err != nil {
				return nil, err
			}
			l = append(l, sv)
		}
		return starlark.NewList(l), nil
	case map[string]any:
		d := starlark.NewDict(len(x))
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sv, err := toStarlark(x[k])
			if err != nil {
				return nil, err
			}
			d.SetKey(starlark.String(k), sv)
		}
		return d, nil
	}
	return nil, fmt.Errorf("引数に使えない値(%T)", v)
}

func fromStarlark(v starlark.Value, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("返しが深すぎる")
	}
	switch x := v.(type) {
	case starlark.NoneType:
		return nil, nil
	case starlark.Bool:
		return bool(x), nil
	case starlark.String:
		return string(x), nil
	case starlark.Int:
		if i, ok := x.Int64(); ok {
			return i, nil
		}
		return x.String(), nil
	case starlark.Float:
		return float64(x), nil
	case *starlark.List:
		out := make([]any, 0, x.Len())
		for i := 0; i < x.Len(); i++ {
			e, err := fromStarlark(x.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, e)
		}
		return out, nil
	case starlark.Tuple:
		out := make([]any, 0, len(x))
		for _, e := range x {
			ge, err := fromStarlark(e, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, ge)
		}
		return out, nil
	case *starlark.Dict:
		out := map[string]any{}
		for _, item := range x.Items() {
			k, ok := item[0].(starlark.String)
			if !ok {
				return nil, errors.New("返す dict の鍵は文字列にする")
			}
			e, err := fromStarlark(item[1], depth+1)
			if err != nil {
				return nil, err
			}
			out[string(k)] = e
		}
		return out, nil
	}
	return nil, fmt.Errorf("返せない値(%s)。文字・数・真偽・list・dict で返す", v.Type())
}

func approxSize(v any) int {
	switch x := v.(type) {
	case string:
		return len(x)
	case []any:
		n := 2
		for _, e := range x {
			n += approxSize(e) + 1
		}
		return n
	case map[string]any:
		n := 2
		for k, e := range x {
			n += len(k) + approxSize(e) + 4
		}
		return n
	}
	return 16
}
