// Package ui は、sara の std.ui で組んだ画面の部品を、HTML にする。
// 部品は役と間と並べ方しか言わない。タグと class はここで決め、字はすべてエスケープする。
package ui

import (
	"html"
	"html/template"
	"net/url"
	"strings"
)

// Kind は、部品の形。
type Kind int

const (
	Text Kind = iota + 1
	Column
	Row
	Card
	List
	Padding
	Link
	Tag
	Prose // Markdown の文章
	Fold  // 題だけ見せて、押すと開く
	Rule  // 区切りの線
)

// Style は、字の書式。
type Style int

const (
	Heading Style = iota + 1
	Body
	Muted
	Strong
	Title // 頁の題
)

// Gap は、間の大きさ。
type Gap int

const (
	Tight Gap = iota + 1
	Medium
	Wide
)

// Node は、部品ひとつ。
type Node struct {
	Kind     Kind
	Style    Style
	Gap      Gap
	Text     string
	Children []Node
	Ref      Ref    // Link の内部の行き先と、Tag の中身
	URL      string // Link の外部の行き先
}

// Ref は、内部の情報への参照。
type Ref struct{ Kind, Key string }

var gapClass = map[Gap]string{Tight: "s", Medium: "m", Wide: "l"}

// Resolver は、内部の参照を URL にする。知らない種類は ok=false(リンクにしない)。
type Resolver func(Ref) (url string, ok bool)

// HTML は、部品を HTML にする。class は頁の側の CSS が色と大きさを持つ。
func (n Node) HTML(resolve Resolver) template.HTML {
	var b strings.Builder
	n.write(&b, resolve)
	return template.HTML(b.String())
}

func (n Node) write(b *strings.Builder, resolve Resolver) {
	wrap := func(tag, class string) {
		b.WriteString("<" + tag)
		if class != "" {
			b.WriteString(` class="` + class + `"`)
		}
		b.WriteString(">")
		for _, c := range n.Children {
			c.write(b, resolve)
		}
		b.WriteString("</" + tag + ">")
	}
	switch n.Kind {
	case Text:
		t := html.EscapeString(n.Text)
		switch n.Style {
		case Title:
			b.WriteString(`<h2 class="title">` + t + "</h2>")
		case Heading:
			b.WriteString("<h3>" + t + "</h3>")
		case Muted:
			b.WriteString(`<p class="muted">` + t + "</p>")
		case Strong:
			b.WriteString("<p><strong>" + t + "</strong></p>")
		default:
			b.WriteString("<p>" + t + "</p>")
		}
	case Column:
		wrap("div", "col gap-"+gapClass[n.Gap])
	case Row:
		wrap("div", "row gap-"+gapClass[n.Gap])
	case Card:
		wrap("div", "card")
	case Padding:
		wrap("div", "pad-"+gapClass[n.Gap])
	case Link:
		to, ok := n.external()
		if n.Ref.Kind != "" && resolve != nil {
			to, ok = resolve(n.Ref)
		}
		if !ok {
			wrap("div", "")
			return
		}
		b.WriteString(`<a class="link" href="` + html.EscapeString(to) + `"`)
		if n.Ref.Kind == "" {
			b.WriteString(` rel="noopener noreferrer"`)
		}
		b.WriteString(">")
		for _, c := range n.Children {
			c.write(b, resolve)
		}
		b.WriteString("</a>")
	case Tag:
		b.WriteString(`<div data-kind="` + html.EscapeString(n.Ref.Kind) + `" data-key="` + html.EscapeString(n.Ref.Key) + `">`)
		for _, c := range n.Children {
			c.write(b, resolve)
		}
		b.WriteString("</div>")
	case Prose:
		b.WriteString(`<div class="prose">` + markdownHTML(n.Text) + "</div>")
	case Fold:
		b.WriteString("<details><summary>" + html.EscapeString(n.Text) + "</summary>")
		for _, c := range n.Children {
			c.write(b, resolve)
		}
		b.WriteString("</details>")
	case Rule:
		b.WriteString("<hr>")
	case List:
		b.WriteString("<ul>")
		for _, c := range n.Children {
			b.WriteString("<li>")
			c.write(b, resolve)
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
}

// external は、外への行き先。https だけを通す。
func (n Node) external() (string, bool) {
	u, err := url.Parse(n.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", false
	}
	return u.String(), true
}
