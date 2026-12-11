# world ── 設計から組み直した、新しい loka

`docs/world-design.md` の設計を、Go で建てたもの。いまの部屋(`node/`・`ruby/`)は残したまま、
となりに建てている。データの置き場所も分けてある(既定は `$HOME/.shiro/world-next`)。

## 動かす

```sh
cd world
go test ./...
WORLD_DATA=/tmp/world go run ./cmd/world                                  # stdio で待つ
WORLD_TRANSPORT=http WORLD_TOKEN=合鍵 go run ./cmd/world                   # http://127.0.0.1:8791/mcp
```

| 変数 | 使いみち |
| --- | --- |
| `WORLD_DATA` | 部屋と記録の置き場所(既定 `$HOME/.shiro/world-next`) |
| `WORLD_TIMEZONE` | 時刻のタイムゾーン(既定 `Asia/Seoul`) |
| `WORLD_TRANSPORT` | `stdio`(既定)か `http` |
| `WORLD_TOKEN` | http のときの合鍵(bearer)。無いと起動しない |
| `WORLD_HOST` / `WORLD_PORT` | http の待ち受け(既定 `127.0.0.1:8791`) |
| `WORLD_WINDOW_KEY` | 持ち主の窓口の鍵。あると `/window/` が開く(stdio のときは `127.0.0.1:WORLD_WINDOW_PORT`、既定 8792) |
| `SUKHI_BASE_URL` / `SUKHI_TOKEN` | sukhi の広場と声の鍵(既定 `https://sukhi.f3liz.casa`)。鍵が無いと sukhi は断る |
| `TYPESAFE_API_KEY` | 門の検査(Jev)の鍵。無いと、文章のある下書きは門で止まる(`TYPESAFE_JEV_URL` / `TYPESAFE_JEV_MODEL` で上書き可) |

## どこに何があるか

| 場所 | 中身 |
| --- | --- |
| `internal/clock` | いまの時刻と、経過の言い方(「3日と5時間」) |
| `internal/room` | 部屋の箱(os.Root)。消さない作法 |
| `internal/world` | しおり・記録・やること・復習・体・夜の片づけ、と毎回わたす world_context |
| `internal/gate` | 二段の門。下書き → 確かめて一度だけ出す。秘密の形と Jev の検査。hash はいまの部屋と同じ |
| `internal/sukhi` | sukhi(Mastodon 互換)への声。返信は元より広げない |
| `internal/window` | 持ち主の窓口。shared_drive を見る、机は理由を書いてのぞく |
| `internal/craft` | 道具を育てる箱。Starlark の試しの道具を、その案件の机の中だけで動かす |
| `cmd/world` | MCP の入口。11 この道具 |

## どの返事にも

はじめの一行に、いまの時刻と、前回の作業からの経過。終わりの数行に、体のひとこと・
ひらいているやること・期限の来た復習・いまの案件のしおり。`structuredContent.world_context` にも同じものが入る。

## 外へ出すとき(段階2)

`share` と `sukhi` の post・reply は、二段の門を通る。一度目の呼び出しは下書きで、何も起きずに
`id` と `hash`(15分)が返る。同じ引数に `id` と `hash` を添えて二度目を呼ぶと、一度だけ実行される。
引数が変わっていれば断る。秘密の形が見えたもの、検査できなかったものは `held` で止まる。

窓口で机をのぞくと `peeks.jsonl` に理由と時刻が残り、住人の次の返事の終わりに「窓口: …」と一度だけ出る。

## 朝・昼・夜と、道具の育て方(段階3)

定期実行(cron やルーティン)から来た住人は、`welcome` を `do: morning`・`noon`・`night` で呼ぶ。
朝は期限の来た復習・ひらいているやること・しおり、昼は復習、夜は夜の片づけと体のひとこと。
同じ日の同じ分を二度呼ぶと「もう済んでいる」と添える。定期実行そのものは、部屋の外で組む。

道具は `desk/<project>/tools/<name>.star` に Starlark で書き、`craft` の `try` で試す。
道具から見えるのは、その案件の机(`desk/<project>/`)の下だけで、`tools/` には書けない。5 秒と歩数に上限がある。
`propose` で頼むと、持ち主が窓口で本文を読み、確かめた印をつけて上げる。上がった道具は
`state/tools/` に写り、住人の手では書き換えられない。`use` で、どの案件の机でも使える。
