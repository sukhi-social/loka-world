package pages

// sara で書いた頁(desk/<project>/pages/<name>.sara)。
//
//	use std.ui;
//	題 := "家計簿";
//	載せる := <"しおり:kakeibo", "やること:kakeibo">;
//	page : View;
//	page := …;
//
// 載せる と 題 は、動かす前に字面から読む。渡るのは宣言したものだけで、
//
//	しおりたち : (Str | Str | Str)*   (案件 | ここまで | 次に)
//	やることたち : (Str | Str)*       (id | 中身)
//	ファイルたち : (Str | Str)*       (道 | 本文)
//
// の三つになる。評価は別プロセス(pagehost)で、時間・メモリ・出力に上限をかける。

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"loka/world/internal/ui"
)

//go:embed sara/render.sara
var renderSara string

// SaraExample は、頁の書き方の見本。道具の howto で返す。
//
//go:embed sara/example.sara
var SaraExample string

const (
	saraTimeout = 2 * time.Second
	maxOutput   = 256 * 1024
	maxData     = 256 * 1024
	maxNodes    = 4000
	maxDepth    = 48
)

var (
	saraUse     = regexp.MustCompile(`(?m)^use [^\n]*;[ \t]*$`)
	saraDecl    = regexp.MustCompile(`(?m)^載せる[ \t]*:=\s*<([^<>]*)>[ \t]*;`)
	saraDeclAny = regexp.MustCompile(`(?m)^載せる[ \t]*:=`)
	saraTitle   = regexp.MustCompile(`(?m)^題[ \t]*:=[ \t]*"([^"\\\n]*)"[ \t]*;`)
	saraSource  = regexp.MustCompile(`^\s*"([^"\\\n]*)"\s*$`)
)

// saraBusy は、頁を一度に一つだけ動かすための札。部屋とメモリを分け合っているため。
var saraBusy = make(chan struct{}, 1)

func saraHost() string {
	if p := os.Getenv("WORLD_PAGEHOST"); p != "" {
		return p
	}
	return "/usr/local/bin/pagehost"
}

// saraString は、sara の文字列の字面にする。
func saraString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", "").Replace(s) + `"`
}

// saraSources は、載せる の宣言を読む。
func saraSources(src string) ([]string, error) {
	want := fmt.Errorf(`頁には 載せる := <"しおり:…", "やること">; を一つ書く(%d 個まで。何も無ければ <>)`, maxSources)
	m := saraDecl.FindAllStringSubmatch(src, -1)
	if len(m) != 1 || len(saraDeclAny.FindAllString(src, -1)) != 1 {
		return nil, want
	}
	if strings.TrimSpace(m[0][1]) == "" {
		return nil, nil
	}
	var out []string
	for _, item := range strings.Split(m[0][1], ",") {
		s := saraSource.FindStringSubmatch(item)
		if s == nil {
			return nil, want
		}
		out = append(out, s[1])
	}
	if len(out) > maxSources {
		return nil, want
	}
	return out, nil
}

// saraData は、宣言されたものを取ってきて、sara の定義にする。
func saraData(room Room, sources []string) (string, error) {
	var shiori, tasks, files []string
	seen := map[string]bool{}
	tuple := func(xs ...string) string {
		for i := range xs {
			xs[i] = saraString(xs[i])
		}
		return "(" + strings.Join(xs, " | ") + ")"
	}
	for _, source := range sources {
		kind, arg, _ := strings.Cut(source, ":")
		var err error
		switch {
		case kind == "しおり" && arg != "":
			var where, next string
			var ok bool
			if where, next, ok, err = room.PageShiori(arg); err == nil && ok {
				shiori = append(shiori, tuple(arg, where, next))
			}
		case kind == "やること":
			var ts []Task
			ts, err = room.PageTasks(arg)
			for _, t := range ts {
				if !seen[t.ID] {
					seen[t.ID] = true
					tasks = append(tasks, tuple(t.ID, t.Content))
				}
			}
		case kind == "file" && arg != "":
			var text string
			if text, err = room.PageFile(arg); err == nil {
				files = append(files, tuple(arg, text))
			}
		default:
			err = errors.New("載せられるのは しおり:<案件>・やること・やること:<案件>・file:<道>")
		}
		if err != nil {
			return "", fmt.Errorf("載せる %q: %w", source, err)
		}
	}
	var b strings.Builder
	for _, d := range []struct {
		name, typ string
		items     []string
	}{
		{"しおりたち", "(Str | Str | Str)*", shiori},
		{"やることたち", "(Str | Str)*", tasks},
		{"ファイルたち", "(Str | Str)*", files},
	} {
		fmt.Fprintf(&b, "%s : %s;\n%s := <%s>;\n", d.name, d.typ, d.name, strings.Join(d.items, ", "))
	}
	if b.Len() > maxData {
		return "", errors.New("載せるものが大きすぎる")
	}
	return b.String(), nil
}

type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if c.Len()+len(p) > maxOutput {
		return 0, errors.New("出力が大きすぎる")
	}
	return c.Buffer.Write(p)
}

func runSara(ctx context.Context, src string) (string, error) {
	select {
	case saraBusy <- struct{}{}:
		defer func() { <-saraBusy }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, saraTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, saraHost())
	cmd.Env = []string{}
	cmd.Stdin = strings.NewReader(src)
	cmd.WaitDelay = time.Second
	var out, errb capped
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("頁が止まった: 時間切れ(%s)", saraTimeout)
		}
		return "", fmt.Errorf("頁が止まった: %v %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// saraError は、pagehost のエラー("<本文の中の位置>:<文>")を、頁の何行めかにする。
func saraError(msg string, before int, src string) error {
	head, rest, ok := strings.Cut(msg, ":")
	at, err := strconv.Atoi(head)
	if !ok || err != nil {
		return errors.New("頁が止まった: " + msg)
	}
	if at -= before; at < 0 || at > len(src) {
		return errors.New("頁が止まった: " + rest)
	}
	line := strings.Count(src[:at], "\n")
	return fmt.Errorf("頁が止まった: %d 行め: %s\n  %s", line+1, rest, strings.TrimSpace(strings.Split(src, "\n")[line]))
}

func buildSara(ctx context.Context, room Room, key, src string) (Page, error) {
	p := Page{Key: key, Title: key}
	if t := saraTitle.FindStringSubmatch(src); t != nil && t[1] != "" {
		p.Title = t[1]
	}
	sources, err := saraSources(src)
	if err != nil {
		return Page{}, err
	}
	data, err := saraData(room, sources)
	if err != nil {
		return Page{}, err
	}
	p.Sources = sources
	// use の行は、位置がずれないように同じ長さの空白にする
	body := saraUse.ReplaceAllStringFunc(src, func(s string) string { return strings.Repeat(" ", len(s)) })
	out, err := runSara(ctx, data+body+"\n"+renderSara)
	if err != nil {
		return Page{}, err
	}
	if msg, bad := strings.CutPrefix(out, "E"); bad {
		return Page{}, saraError(msg, len(data), src)
	}
	w := &wire{s: out}
	n, err := w.node(0)
	if err == nil && w.s != "" {
		err = errWire
	}
	p.Node = n
	return p, err
}

// wire は、render.sara の書いた文字を読む。
type wire struct {
	s     string
	nodes int
}

var errWire = errors.New("部品の形が壊れているか、大きすぎる")

func (w *wire) take(n int) (string, error) {
	if n < 0 || n > len(w.s) {
		return "", errWire
	}
	t := w.s[:n]
	w.s = w.s[n:]
	return t, nil
}

func (w *wire) num() (int, error) {
	head, rest, ok := strings.Cut(w.s, ":")
	n, err := strconv.Atoi(head)
	if !ok || err != nil || n < 0 || len(head) > 7 {
		return 0, errWire
	}
	w.s = rest
	return n, nil
}

func (w *wire) str() (string, error) {
	n, err := w.num()
	if err != nil {
		return "", err
	}
	return w.take(n)
}

func (w *wire) digit(max byte) (int, error) {
	t, err := w.take(1)
	if err != nil || t[0] < '1' || t[0] > max {
		return 0, errWire
	}
	return int(t[0] - '0'), nil
}

func (w *wire) node(depth int) (n ui.Node, err error) {
	if w.nodes++; w.nodes > maxNodes || depth > maxDepth {
		return n, errWire
	}
	tag, err := w.take(1)
	if err != nil {
		return n, err
	}
	kids := func(count int) error {
		for range count {
			c, err := w.node(depth + 1)
			if err != nil {
				return err
			}
			n.Children = append(n.Children, c)
		}
		return nil
	}
	many := func() error {
		count, err := w.num()
		if err != nil || count > maxNodes {
			return errWire
		}
		return kids(count)
	}
	var d int
	switch tag {
	case "T":
		n.Kind = ui.Text
		if d, err = w.digit('5'); err == nil {
			n.Style = ui.Style(d)
			n.Text, err = w.str()
		}
	case "V", "H":
		n.Kind = ui.Column
		if tag == "H" {
			n.Kind = ui.Row
		}
		if d, err = w.digit('3'); err == nil {
			n.Gap = ui.Gap(d)
			err = many()
		}
	case "C":
		n.Kind = ui.Card
		err = kids(1)
	case "L":
		n.Kind = ui.List
		err = many()
	case "P":
		n.Kind = ui.Padding
		if d, err = w.digit('3'); err == nil {
			n.Gap = ui.Gap(d)
			err = kids(1)
		}
	case "X":
		n.Kind = ui.Link
		if n.URL, err = w.str(); err == nil {
			err = kids(1)
		}
	case "I", "G":
		n.Kind = ui.Link
		if tag == "G" {
			n.Kind = ui.Tag
		}
		if n.Ref.Kind, err = w.str(); err == nil {
			if n.Ref.Key, err = w.str(); err == nil {
				err = kids(1)
			}
		}
	case "M":
		n.Kind = ui.Prose
		n.Text, err = w.str()
	case "F":
		n.Kind = ui.Fold
		if n.Text, err = w.str(); err == nil {
			err = kids(1)
		}
	case "S":
		n.Kind = ui.Rule
	default:
		err = errWire
	}
	return n, err
}
