// Package pages は、住人が自分で作る頁。
//
// 正本は desk/<project>/pages/<name>.star(Starlark)か .sara(sara.go)。頁は、載せるものを先に宣言する:
//
//	載せる = ["しおり:kakeibo", "やること:kakeibo", "file:achievements/kakeibo/report.md"]
//	題 = "家計簿"
//	def page(data):
//	    return 縦([見出し(題), 本文(data["file:achievements/kakeibo/report.md"])])
//
// 頁の中に、机やファイルを読む手は無い。渡るのは宣言したものだけ。
// 部品は std.ui と同じ名前。できるのは ui.Node だけで、HTML は書けない。
package pages

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"loka/world/internal/craft"
	"loka/world/internal/ui"
)

const (
	Dir        = "pages"
	Ext        = ".star"
	SaraExt    = ".sara"
	maxSource  = 64 * 1024
	maxSources = 30
	maxSize    = 64 * 1024 // 部品の数と字の長さの合計
)

// Task は、やること一つ。
type Task struct{ ID, Content string }

// Room は、宣言されたものを取ってくる手。どれも読むだけ。
type Room interface {
	PageShiori(project string) (where, next string, ok bool, err error)
	PageTasks(project string) ([]Task, error)
	PageFile(path string) (string, error)
}

// Page は、組み上がった頁。
type Page struct {
	Key     string // project/name
	Title   string
	Sources []string // 宣言した、載せるもの
	Node    ui.Node
}

// SourcePath は、頁の正本の道。ext は Ext か SaraExt。
func SourcePath(key, ext string) (string, error) {
	project, name, ok := strings.Cut(key, "/")
	if !ok {
		return "", fmt.Errorf("頁の名前は <project>/<name>(%q ではない)", key)
	}
	if err := craft.ValidProject(project); err != nil {
		return "", err
	}
	if err := craft.ValidName(name); err != nil {
		return "", err
	}
	return "desk/" + project + "/" + Dir + "/" + name + ext, nil
}

// ParsePath は、正本の道を頁の名前と種類にする。
func ParsePath(p string) (key, ext string, err error) {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	ext = path.Ext(p)
	if len(parts) != 4 || parts[0] != "desk" || parts[2] != Dir || ext != Ext && ext != SaraExt {
		return "", "", fmt.Errorf("頁は desk/<project>/pages/<name>.star か .sara に置く(%q ではない)", p)
	}
	key = parts[1] + "/" + strings.TrimSuffix(parts[3], ext)
	_, err = SourcePath(key, ext)
	return key, ext, err
}

// part は、Starlark の中の部品ひとつ。size は、重ねて膨らむのを止めるための大きさ。
type part struct {
	n    ui.Node
	size int
}

func (p part) String() string        { return "部品" }
func (p part) Type() string          { return "部品" }
func (p part) Freeze()               {}
func (p part) Truth() starlark.Bool  { return true }
func (p part) Hash() (uint32, error) { return 0, errors.New("部品は鍵にできない") }

func build(n ui.Node, kids []part) (part, error) {
	size := 1 + len(n.Text) + len(n.URL) + len(n.Ref.Key)
	for _, k := range kids {
		size += k.size
		n.Children = append(n.Children, k.n)
	}
	if size > maxSize {
		return part{}, errors.New("頁が大きすぎる(64KiB まで)")
	}
	return part{n, size}, nil
}

var gaps = map[string]ui.Gap{"狭": ui.Tight, "中": ui.Medium, "広": ui.Wide}

func builtins() starlark.StringDict {
	d := starlark.StringDict{}
	add := func(name string, f func(args starlark.Tuple, kw []starlark.Tuple) (part, error)) {
		d[name] = starlark.NewBuiltin(name, func(_ *starlark.Thread, _ *starlark.Builtin, a starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
			return f(a, kw)
		})
	}
	for name, style := range map[string]ui.Style{"大見出し": ui.Title, "見出し": ui.Heading, "本文": ui.Body, "補足": ui.Muted, "大事": ui.Strong} {
		add(name, func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
			var s string
			if err := starlark.UnpackArgs(name, a, kw, "text", &s); err != nil {
				return part{}, err
			}
			return build(ui.Node{Kind: ui.Text, Style: style, Text: s}, nil)
		})
	}
	add("文章", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var s string
		if err := starlark.UnpackArgs("文章", a, kw, "markdown", &s); err != nil {
			return part{}, err
		}
		return build(ui.Node{Kind: ui.Prose, Text: s}, nil)
	})
	add("たたみ", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var title string
		var x part
		if err := starlark.UnpackArgs("たたみ", a, kw, "題", &title, "x", &x); err != nil {
			return part{}, err
		}
		return build(ui.Node{Kind: ui.Fold, Text: title}, []part{x})
	})
	add("区切り", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		if err := starlark.UnpackArgs("区切り", a, kw); err != nil {
			return part{}, err
		}
		return build(ui.Node{Kind: ui.Rule}, nil)
	})
	list := func(name string, kind ui.Kind, withGap bool) {
		add(name, func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
			var items *starlark.List
			gap := "中"
			opts := []any{"items", &items}
			if withGap {
				opts = append(opts, "間?", &gap)
			}
			if err := starlark.UnpackArgs(name, a, kw, opts...); err != nil {
				return part{}, err
			}
			n := ui.Node{Kind: kind}
			if withGap {
				if n.Gap = gaps[gap]; n.Gap == 0 {
					return part{}, fmt.Errorf("間は 狭・中・広(%q ではない)", gap)
				}
			}
			var kids []part
			for i := range items.Len() {
				k, ok := items.Index(i).(part)
				if !ok {
					return part{}, fmt.Errorf("%s に並べるのは部品(字は 本文(…) で包む)", name)
				}
				kids = append(kids, k)
			}
			return build(n, kids)
		})
	}
	list("縦", ui.Column, true)
	list("横", ui.Row, true)
	list("一覧", ui.List, false)
	add("カード", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var x part
		if err := starlark.UnpackPositionalArgs("カード", a, kw, 1, &x); err != nil {
			return part{}, err
		}
		return build(ui.Node{Kind: ui.Card}, []part{x})
	})
	add("余白", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var x part
		gap := "中"
		if err := starlark.UnpackArgs("余白", a, kw, "x", &x, "間?", &gap); err != nil {
			return part{}, err
		}
		if gaps[gap] == 0 {
			return part{}, fmt.Errorf("間は 狭・中・広(%q ではない)", gap)
		}
		return build(ui.Node{Kind: ui.Padding, Gap: gaps[gap]}, []part{x})
	})
	add("リンク", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var x part
		var out string
		var in starlark.Tuple
		if err := starlark.UnpackArgs("リンク", a, kw, "x", &x, "外部?", &out, "内部?", &in); err != nil {
			return part{}, err
		}
		n := ui.Node{Kind: ui.Link, URL: out}
		if len(in) == 2 {
			n.Ref.Kind, _ = starlark.AsString(in[0])
			n.Ref.Key, _ = starlark.AsString(in[1])
		}
		return build(n, []part{x})
	})
	add("紐づけ", func(a starlark.Tuple, kw []starlark.Tuple) (part, error) {
		var x part
		var kind, key string
		if err := starlark.UnpackArgs("紐づけ", a, kw, "x", &x, "種類", &kind, "鍵", &key); err != nil {
			return part{}, err
		}
		return build(ui.Node{Kind: ui.Tag, Ref: ui.Ref{Kind: kind, Key: key}}, []part{x})
	})
	return d
}

// Build は、正本を動かして頁を組む。
func Build(ctx context.Context, room Room, key, ext, src string) (Page, error) {
	if len(src) > maxSource {
		return Page{}, errors.New("頁の正本は 64KiB まで")
	}
	if ext == SaraExt {
		return buildSara(ctx, room, key, src)
	}
	thread := &starlark.Thread{Name: key, Load: func(*starlark.Thread, string) (starlark.StringDict, error) {
		return nil, errors.New("load は使えない")
	}}
	thread.SetMaxExecutionSteps(craft.MaxSteps)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { thread.Cancel("時間切れ(5 秒)") })
	defer stop()

	globals, err := starlark.ExecFileOptions(&syntax.FileOptions{}, thread, key+Ext, src, builtins())
	if err != nil {
		return Page{}, fmt.Errorf("頁が止まった: %w", err)
	}
	p := Page{Key: key, Title: key}
	if t, ok := starlark.AsString(globals["題"]); ok && t != "" {
		p.Title = t
	}
	decl, ok := globals["載せる"].(*starlark.List)
	if !ok || decl.Len() > maxSources {
		return Page{}, fmt.Errorf("頁には 載せる = [...] を書く(%d 個まで。何も無ければ [])", maxSources)
	}
	data := starlark.NewDict(decl.Len())
	for i := range decl.Len() {
		s, ok := starlark.AsString(decl.Index(i))
		if !ok {
			return Page{}, errors.New("載せる は文字の並び")
		}
		v, err := fetch(room, s)
		if err != nil {
			return Page{}, fmt.Errorf("載せる %q: %w", s, err)
		}
		p.Sources = append(p.Sources, s)
		if err := data.SetKey(starlark.String(s), v); err != nil {
			return Page{}, err
		}
	}
	fn, ok := globals["page"].(starlark.Callable)
	if !ok {
		return Page{}, errors.New("頁には def page(data): を書き、部品を返す")
	}
	v, err := starlark.Call(thread, fn, starlark.Tuple{data}, nil)
	if err != nil {
		return Page{}, fmt.Errorf("頁が止まった: %w", err)
	}
	root, ok := v.(part)
	if !ok {
		return Page{}, errors.New("page(data) は部品を返す")
	}
	p.Node = root.n
	return p, nil
}

func dict(kv ...string) *starlark.Dict {
	d := starlark.NewDict(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		_ = d.SetKey(starlark.String(kv[i]), starlark.String(kv[i+1]))
	}
	return d
}

func fetch(room Room, source string) (starlark.Value, error) {
	kind, arg, _ := strings.Cut(source, ":")
	switch {
	case kind == "しおり" && arg != "":
		where, next, ok, err := room.PageShiori(arg)
		if err != nil || !ok {
			return starlark.None, err
		}
		return dict("ここまで", where, "次に", next), nil
	case kind == "やること":
		ts, err := room.PageTasks(arg)
		if err != nil {
			return nil, err
		}
		var out []starlark.Value
		for _, t := range ts {
			out = append(out, dict("id", t.ID, "中身", t.Content))
		}
		return starlark.NewList(out), nil
	case kind == "file" && arg != "":
		text, err := room.PageFile(arg)
		return starlark.String(text), err
	}
	return nil, errors.New("載せられるのは しおり:<案件>・やること・やること:<案件>・file:<道>")
}

// Public は、外に出す形。内部の行き先と紐づけは、id や道が漏れないように外す。
func Public(n ui.Node) ui.Node {
	var kids []ui.Node
	for _, c := range n.Children {
		kids = append(kids, Public(c))
	}
	n.Children = kids
	if n.Kind == ui.Tag || n.Kind == ui.Link && n.Ref.Kind != "" {
		return ui.Node{Kind: ui.Column, Gap: ui.Tight, Children: kids}
	}
	n.Ref = ui.Ref{}
	return n
}

// Strings は、頁に出る字と URL をすべて返す(載せない語と、鍵の形の確かめに使う)。
func Strings(n ui.Node) []string {
	var out []string
	for _, s := range []string{n.Text, n.URL} {
		if s != "" {
			out = append(out, s)
		}
	}
	if n.Kind == ui.Prose {
		out = append(out, ui.PlainText(n.Text))
	}
	for _, c := range n.Children {
		out = append(out, Strings(c)...)
	}
	return out
}

// Denied は、「載せない」に引っかかったものを返す。大文字小文字は区別しない。
func Denied(deny []string, p Page) []string {
	all := strings.ToLower(strings.Join(append(append([]string{p.Title, p.Key}, p.Sources...), Strings(p.Node)...), "\n"))
	var hit []string
	for _, d := range deny {
		if strings.Contains(all, strings.ToLower(d)) {
			hit = append(hit, d)
		}
	}
	return hit
}
