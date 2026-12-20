package ui

import (
	"bytes"
	"html"
	"regexp"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Markdown の文章。生の HTML は goldmark の既定で落ちる。
// リンクは https だけ(rel を付ける)、ほかは字だけ残す。画像は外を読みに行くので、代わりの字だけにする。
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(onlyHTTPS{}, 100))),
)

type onlyHTTPS struct{}

func (onlyHTTPS) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var drop []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest []byte
		switch l := n.(type) {
		case *ast.Link:
			dest = l.Destination
		case *ast.AutoLink:
			dest = l.URL(reader.Source())
		case *ast.Image:
			drop = append(drop, n)
			return ast.WalkContinue, nil
		default:
			return ast.WalkContinue, nil
		}
		if _, ok := (Node{URL: string(dest)}).external(); ok {
			n.SetAttributeString("rel", []byte("noopener noreferrer"))
		} else {
			drop = append(drop, n)
		}
		return ast.WalkContinue, nil
	})
	// 内側から外す(画像を包んだリンクなど)
	for i := len(drop) - 1; i >= 0; i-- {
		n := drop[i]
		parent := n.Parent()
		if a, ok := n.(*ast.AutoLink); ok {
			parent.ReplaceChild(parent, n, ast.NewString(a.Label(reader.Source())))
			continue
		}
		for c := n.FirstChild(); c != nil; c = n.FirstChild() {
			parent.InsertBefore(parent, n, c)
		}
		parent.RemoveChild(parent, n)
	}
}

func markdownHTML(src string) string {
	var b bytes.Buffer
	if err := markdown.Convert([]byte(src), &b); err != nil {
		return "<pre>" + html.EscapeString(src) + "</pre>"
	}
	return b.String()
}

var tags = regexp.MustCompile(`<[^>]*>`)

// PlainText は、Markdown を描いたときに目に見える字。「載せない」の確かめに使う
// (de*sk*/ のように、記号をはさんで書いても desk/ と読めるため)。
func PlainText(src string) string {
	return html.UnescapeString(tags.ReplaceAllString(markdownHTML(src), ""))
}
