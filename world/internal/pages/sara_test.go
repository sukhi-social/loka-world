package pages

import (
	"context"
	"os"
	"strings"
	"testing"
)

type fakeRoom struct{}

func (fakeRoom) PageShiori(p string) (string, string, bool, error) {
	return "\"ここ\" \\ まで\n二行め\t<b>", "次の一手", p == "loka", nil
}
func (fakeRoom) PageTasks(string) ([]Task, error) {
	return []Task{{"t1", "領収書を集める"}}, nil
}
func (fakeRoom) PageFile(string) (string, error) { return "本文\r\n", nil }

const saraHead = "use std.ui;\n\n題 := \"ためし\";\n載せる := <\"しおり:loka\", \"やること\", \"file:a.md\">;\n\npage : View;\n"

const saraPage = saraHead + `しおり札 : (Str | Str | Str) => View;
しおり札 := _ -> (p | d | n) |-> <d, n> -> concat -> 字を -> カードに;

やること行 : (Str | Str) => View;
やること行 := _ -> (id | c) |-> c -> 字を -> 紐づけを ("やること" | id);

page := <
  しおりたち -> map (fn [ _ -> しおり札 ]) -> 縦に (() -> 間.狭),
  やることたち -> map (fn [ _ -> やること行 ]) -> 一覧に,
  "外" -> 字を -> リンクに ("https://example.org" -> 先.外部),
  "内" -> 字を -> リンクに (("案件" | "loka") -> 先.内部) -> 余白を (() -> 間.広)
> -> 縦に (() -> 間.中);
`

func needHost(t *testing.T) {
	if os.Getenv("WORLD_PAGEHOST") == "" {
		t.Skip("WORLD_PAGEHOST が無い(docker build --target pagehost-bin で取り出して指す)")
	}
}

func TestSaraPage(t *testing.T) {
	needHost(t)
	p, err := Build(context.Background(), fakeRoom{}, "loka/a", ".sara", saraPage)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(Strings(p.Node), "|")
	want := "\"ここ\" \\ まで\n二行め\t<b>次の一手|領収書を集める|https://example.org|外|内"
	if p.Title != "ためし" || len(p.Sources) != 3 || got != want {
		t.Fatalf("%q %v %q", p.Title, p.Sources, got)
	}
	out := string(Public(p.Node).HTML(nil))
	if strings.Contains(out, "<b>") || strings.Contains(out, "data-") || strings.Contains(out, "t1") {
		t.Fatal(out)
	}
}

func TestSaraPageStops(t *testing.T) {
	needHost(t)
	for name, body := range map[string]string{
		"型":     "page := (1 + \"a\") -> 字を;\n",
		"回り続ける": "ぐる : Int => View;\nrec ぐる := _ -> n |-> n + 1 -> ぐる;\npage := 0 -> ぐる;\n",
		"ふくらむ":  "ふえる : Str => Str;\nrec ふえる := _ -> s |-> <s, s> -> concat -> ふえる;\npage := \"a\" -> ふえる -> 字を;\n",
		"深い":    "深く : Int => Int;\nrec 深く := _ -> n |-> (n + 1 -> 深く) + 1;\npage := (0 -> 深く) -> showInt -> 字を;\n",
	} {
		if p, err := Build(context.Background(), fakeRoom{}, "loka/a", ".sara", saraHead+body); err == nil {
			t.Errorf("%s: 止まらなかった: %v", name, Strings(p.Node))
		} else {
			t.Log(name, err)
		}
	}
}

// 見本は、そのまま動く。間違いは、何行めかが出る。
func TestSaraExampleAndLine(t *testing.T) {
	needHost(t)
	if _, err := Build(context.Background(), fakeRoom{}, "loka/a", ".sara", SaraExample); err != nil {
		t.Fatal(err)
	}
	for body, line := range map[string]string{
		"page := 無いもの;\n":              "7 行め",
		"page := (1 + \"a\") -> 字を;\n": "7 行め",
		"page := <;\n":                 "7 行め",
	} {
		_, err := Build(context.Background(), fakeRoom{}, "loka/a", ".sara", saraHead+body)
		if err == nil || !strings.Contains(err.Error(), line) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

func TestSaraDeclaration(t *testing.T) {
	for _, src := range []string{"", "載せる := <a>;\n", "載せる := <>;\n載せる := <>;\n"} {
		if _, err := saraSources(src); err == nil {
			t.Errorf("通ってしまった: %q", src)
		}
	}
}

func TestSaraNewParts(t *testing.T) {
	needHost(t)
	p, err := Build(context.Background(), fakeRoom{}, "loka/a", ".sara", saraHead+`page := <
  "題" -> 字を -> 書式を (() -> 書式.大見出し),
  区切り線,
  "de*sk*/ と **太字**" -> 文章を -> たたみに "開く"
> -> 縦に (() -> 間.中);
`)
	if err != nil {
		t.Fatal(err)
	}
	out := string(p.Node.HTML(nil))
	for _, want := range []string{`<h2 class="title">題</h2>`, "<hr>", "<details><summary>開く</summary>", "<strong>太字</strong>"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q が無い: %s", want, out)
		}
	}
	if len(Denied([]string{"desk/ と"}, Page{Node: p.Node})) == 0 {
		t.Error("描いた字が「載せない」にかからない")
	}
}

func TestStarlarkNewParts(t *testing.T) {
	p, err := Build(context.Background(), fakeRoom{}, "loka/a", ".star", "載せる = []\ndef page(data):\n    return 縦([大見出し(\"題\"), 区切り(), たたみ(\"開く\", 文章(\"**太字**\"))])\n")
	if err != nil {
		t.Fatal(err)
	}
	if out := string(p.Node.HTML(nil)); !strings.Contains(out, "<hr>") || !strings.Contains(out, "<strong>太字</strong>") {
		t.Error(out)
	}
}
