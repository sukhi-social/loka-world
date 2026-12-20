// Package ui は、sara の std.ui で組んだ画面の部品を、HTML にする。
// 部品は役と間と並べ方しか言わない。タグと class はここで決め、字はすべてエスケープする。
package ui

import (
	"html"
	"html/template"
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
)

// Style は、字の書式。
type Style int

const (
	Heading Style = iota + 1
	Body
	Muted
	Strong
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
}

var gapClass = map[Gap]string{Tight: "s", Medium: "m", Wide: "l"}

// HTML は、部品を HTML にする。class は頁の側の CSS が色と大きさを持つ。
func (n Node) HTML() template.HTML {
	var b strings.Builder
	n.write(&b)
	return template.HTML(b.String())
}

func (n Node) write(b *strings.Builder) {
	wrap := func(tag, class string) {
		b.WriteString("<" + tag)
		if class != "" {
			b.WriteString(` class="` + class + `"`)
		}
		b.WriteString(">")
		for _, c := range n.Children {
			c.write(b)
		}
		b.WriteString("</" + tag + ">")
	}
	switch n.Kind {
	case Text:
		t := html.EscapeString(n.Text)
		switch n.Style {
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
	case List:
		b.WriteString("<ul>")
		for _, c := range n.Children {
			b.WriteString("<li>")
			c.write(b)
			b.WriteString("</li>")
		}
		b.WriteString("</ul>")
	}
}
