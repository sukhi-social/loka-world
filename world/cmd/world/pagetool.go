package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"loka/world/internal/gate"
	"loka/world/internal/pages"
	"loka/world/internal/world"
)

func pageTool() tool {
	return tool{
		name: "page", title: "頁を作る",
		desc: "自分たちで頁を作る。正本は desk/<project>/pages/<name>.star(Starlark)か .sara(desk の write で置く)。以下の書き方は .star。.sara の書き方は do=howto。" +
			"載せる = [\"しおり:kakeibo\", \"やること:kakeibo\", \"file:achievements/kakeibo/report.md\"] と先に宣言し、題 = \"…\" と def page(data): を書いて部品を返す。data は宣言した文字を鍵にした dict(しおりは ここまで・次に、やること は id・中身 の list、file は本文)。宣言していないものは渡らない。" +
			"部品: 大見出し(s)・文章(markdown)・たたみ(題, x)・区切り()・見出し(s)・本文(s)・補足(s)・大事(s)・縦([…], 間=\"狭|中|広\")・横([…])・一覧([…])・カード(x)・余白(x)・リンク(x, 外部=\"https://…\" または 内部=(\"案件\", \"kakeibo\"))・紐づけ(x, 種類, 鍵)。" +
			".sara は use std.ui; と 題 := \"…\"; と 載せる := <\"しおり:kakeibo\", \"やること\">; を書き、page : View; page := …; を定義する。渡るのは しおりたち:(案件|ここまで|次に)*・やることたち:(id|中身)*・ファイルたち:(道|本文)*。部品は std.ui の 文章を(Markdown)・たたみに・区切り線・字を・書式を(大見出し・見出し・本文・補足・大事)・縦に・横に・一覧に・カードに・余白を・リンクに・紐づけを。" +
			"置いた頁は、そのまま持ち主の窓口(内部)で見える。外に出すには request で申請し、持ち主が窓口で読んで承認すると /p/<project>/<name> で公開される(申請した時点の写し)。持ち主の「載せない」語や鍵の形があると断る。内部の行き先と紐づけは、公開の写しから外れる。",
		schema: schema([]string{"do"}, prop{
			"do":   enum("howto: .sara の見本と気をつけること / list: 頁の一覧 / preview: 外に出る字を確かめる / request: 公開を申請 / withdraw: 公開と申請を取り下げる", "howto", "list", "preview", "request", "withdraw"),
			"path": str("preview・request: desk/<project>/pages/<name>.star か .sara"),
			"name": str("withdraw: <project>/<name>"),
		}),
		run: func(ctx context.Context, w *rig, a in) (any, error) {
			room := pages.FromWorld{W: w.World}
			deny, err := w.PageDeny()
			if err != nil {
				return nil, err
			}
			switch a.Do {
			case "howto":
				return map[string]any{"見本": pages.SaraExample, "気をつける": []string{
					"desk の write で desk/<project>/pages/<name>.sara に置き、page の preview で確かめる。エラーは何行めかが出る",
					"使うより前に定義を書く。自分を呼ぶ定義は rec",
					"関数には型の行を書く(名前 : 型;)",
					"一度に 2 秒・64MB まで",
				}}, nil
			case "list":
				all, err := room.List()
				if err != nil {
					return nil, err
				}
				req, err := w.PageRequests()
				if err != nil {
					return nil, err
				}
				pub, err := w.PagesPublic()
				if err != nil {
					return nil, err
				}
				state := func(m map[string]world.Snapshot) (out []string) {
					for k := range m {
						out = append(out, k)
					}
					return out
				}
				return map[string]any{"pages": all, "waiting": state(req), "public": state(pub), "載せない": deny}, nil
			case "preview", "request":
				key, ext, err := pages.ParsePath(a.Path)
				if err != nil {
					return nil, err
				}
				got, src, err := room.Source(key)
				if err != nil {
					return nil, err
				}
				if got != ext {
					return nil, fmt.Errorf("%s は無い(同じ名前の %s はある)", a.Path, got)
				}
				p, err := pages.Build(ctx, room, key, ext, src)
				if err != nil {
					return nil, err
				}
				p.Node = pages.Public(p.Node)
				text := pages.Strings(p.Node)
				hit := pages.Denied(deny, p)
				secrets := gate.SecretFindings(append([]string{p.Title}, text...), os.Getenv)
				if a.Do == "preview" {
					return map[string]any{"題": p.Title, "載せる": p.Sources, "外に出る字": text, "載せないに当たる": hit, "鍵の形": secrets}, nil
				}
				if len(hit)+len(secrets) > 0 {
					return nil, fmt.Errorf("公開できないものが入っている: %s。取り除いてから申請しなおす", strings.Join(append(hit, secrets...), "、"))
				}
				s, err := w.PageRequest(world.Snapshot{Key: key, Title: p.Title, Sources: p.Sources,
					HTML: string(p.Node.HTML(nil)), Text: text, By: a.Kodama})
				if err != nil {
					return nil, err
				}
				return map[string]any{"requested": key, "at": s.At, "next": "持ち主が窓口の「頁」で読んで承認すると公開される。それまで外には出ない"}, nil
			case "withdraw":
				ok, err := w.PageWithdraw(a.Name)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, fmt.Errorf("%q の公開も申請も無い。list で名前を見る", a.Name)
				}
				return "取り下げた: " + a.Name, nil
			}
			return nil, badDo("page", a.Do, "howto", "list", "preview", "request", "withdraw")
		},
	}
}
