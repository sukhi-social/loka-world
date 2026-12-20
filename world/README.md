# world ── 設計から組み直した、新しい loka

`docs/world-design.md` の設計を、Go で建てたもの。前の部屋(node/・ruby/)は片付けて、git の履歴にだけ残っている。
データの置き場所は、前の部屋とは分けてある(既定は `$HOME/.shiro/world-next`)。

## 動かす

```sh
cd world
go test ./...
WORLD_DATA=/tmp/world go run ./cmd/world                                  # stdio で待つ
WORLD_TRANSPORT=http WORLD_TOKEN=合鍵 go run ./cmd/world                   # http://127.0.0.1:8791/mcp
WORLD_TRANSPORT=http WORLD_PUBLIC_URL=https://loka.example WORLD_PASSPHRASE=合言葉 go run ./cmd/world  # 入口つき
```

| 変数 | 使いみち |
| --- | --- |
| `WORLD_DATA` | 部屋と記録の置き場所(既定 `$HOME/.shiro/world-next`) |
| `WORLD_TIMEZONE` | 時刻のタイムゾーン(既定 `Asia/Seoul`) |
| `WORLD_TRANSPORT` | `stdio`(既定)か `http` |
| `WORLD_TOKEN` | http のときの合鍵(bearer)。入口を開かないなら要る。入口を開いても、前からの合鍵として通る |
| `WORLD_PUBLIC_URL` | 外から見えるこの部屋の URL。あると入口(OAuth 2.1)が開く |
| `WORLD_PASSPHRASE` | 入口の同意の合言葉。無ければ、sukhi でのログインだけ |
| `WORLD_OWNER` / `WORLD_ALLOWED_ACCOUNTS` | 持ち主の sukhi アカウント(既定 `kuro43_`)と、ほかに入ってよいアカウント(カンマ区切り) |
| `WORLD_SUKHI_LOGIN` / `WORLD_MAC` | `off` で、sukhi でのログイン / Mac の扉を閉じる(既定はどちらも開く) |
| `SUKHI_CLIENT_ID` / `SUKHI_CLIENT_SECRET` | sukhi のログイン用の登録。無ければ、はじめて使うときに部屋が自分で登録する |
| `WORLD_HOST` / `WORLD_PORT` | http の待ち受け(既定 `127.0.0.1:8791`) |
| `WORLD_WINDOW_KEY` | 持ち主の窓口の鍵。あると `/window/` が開く。入口を開いていれば持ち主の sukhi アカウントでも入れる(stdio のときは `127.0.0.1:WORLD_WINDOW_PORT`、既定 8792) |
| `SUKHI_BASE_URL` / `SUKHI_TOKEN` | sukhi の広場と声の鍵(既定 `https://sukhi.f3liz.casa`)。鍵が無いと sukhi は断る |
| `MATRIX_TOKEN` / `MATRIX_ROOM` | sukhi の Matrix の、手だけのアカウントの鍵(端末つき)と、持ち主とふたりのルームの id。両方あるとルームの手がつく(段階6) |
| `MATRIX_HOMESERVER` / `MATRIX_OWNER` | Matrix のホームサーバー(既定は `SUKHI_BASE_URL` の `/.well-known/matrix/client` から)と、持ち主の Matrix ID(既定は鍵のサーバー名と `WORLD_OWNER` から) |
| `TYPESAFE_API_KEY` | 門の検査(Jev)の鍵。無いと、文章のある下書きは門で止まる(`TYPESAFE_JEV_URL` / `TYPESAFE_JEV_MODEL` で上書き可) |

## どこに何があるか

| 場所 | 中身 |
| --- | --- |
| `internal/clock` | いまの時刻と、経過の言い方(「3日と5時間」) |
| `internal/room` | 部屋の箱(os.Root)。消さない作法 |
| `internal/world` | しおり・記録・やること・復習・体・夜の片づけ、と毎回わたす world_context |
| `internal/gate` | 二段の門。下書き → 確かめて一度だけ出す。秘密の形と Jev の検査。hash はいまの部屋と同じ |
| `internal/sukhi` | sukhi(Mastodon 互換)への声。返信は元より広げない |
| `internal/matrix` | sukhi の Matrix への小さな手。/sync・送る・ルームの顔ぶれ・ルームを作る。暗号化は扱わない |
| `internal/window` | 持ち主の窓口。shared_drive を見る、机は理由を書いてのぞく |
| `internal/craft` | 道具を育てる箱。Starlark の試しの道具を、その案件の机の中だけで動かす。見張りの条件もここで読む |
| `internal/auth` | 入口。OAuth 2.1 の認可サーバーと、/mcp の鍵の確かめ |
| `internal/macdoor` | Mac の扉。agent の long-poll と、期限つきの鍵 |
| `internal/movein` | 前の部屋からの引っ越し。読むだけで運び、運ばなかったものは理由つきで残す |
| `cmd/world` | MCP の入口。13 この道具と、部屋の時計(見張り) |
| `cmd/world-migrate` | 引っ越しの道具(下の段階5) |
| `cmd/world-room` | はじめの一度だけ、持ち主とふたりの Matrix のルームを作る(段階6) |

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

## 入口・見張り・Mac の扉(段階4)

`WORLD_PUBLIC_URL` を渡すと、http の口に入口が開く。Claude などは `/.well-known/oauth-protected-resource` から
入口を見つけ、`/oauth/register` で登録し、同意の画面で合言葉か sukhi でのログインを済ませて鍵をもらう。
PKCE(S256)はいつも要る。鍵は 90 日、refresh は 365 日で、refresh は使うたびに新しくなる。
部屋には鍵の sha256 だけが残る(`state/oauth/tokens.json`)。

待つことは `watch` に預ける。`wait` はひとつの呼びのあいだ(55 秒まで)、`start` は日単位で、部屋の時計が
`every` 秒ごとにのぞき口を見に行く。条件は Starlark の式で、たとえば `len(result) > 0`。
届いたら、どの返事の終わりにも「見張り: …が届いた」と出るので、`take` で受け取る。

Mac の扉は、持ち主が Mac で agent を起動したときだけ開く:

```sh
LOKA_URL=https://loka.example node mac/loka-mac-agent.mjs --hours 2
```

ブラウザで sukhi にログインし、持ち主と確かめられたら、決めた時間だけ `mac` の `exec` が通る。
命令はすべて Mac の端末に表示され、理由と一緒に `state/mac_exec.log` に残る。部屋を立ち上げなおすと閉じる。

## 前の部屋からの引っ越し(段階5)

`world-migrate` が、前の部屋(node/・ruby/)の住人ひとり分の持ち物を、新しい部屋へ運ぶ。
前の部屋は読むだけで、運び先は空か、まだ無い場所だけ。鍵や合言葉は運ばない。

```sh
go run ./cmd/world-migrate -from /path/to/old/data -to /path/to/new/data -account kuro43_ -dry-run
go run ./cmd/world-migrate -from /path/to/old/data -to /path/to/new/data -account kuro43_
```

部屋の四つの場所はそのまま、日記は `library/diary/` へ、タスクは新しい形に書き直す。
運ばなかったものは、理由と一緒に `state/moved-in.json` に残る。

イメージは `Dockerfile`(`world` と `world-migrate` が入る)。本番の切り替えは `../docs/cutover.md`。

## ふたりのルーム(段階6)

sukhi の Matrix に、部屋の手だけのアカウントと持ち主だけのルームを持つ。部屋の時計が `/sync` を一本持ち、
持ち主からの言葉だけを `state/matrix_room.json` に積む。ほかの人の言葉は読まずに数だけ残す。
届くと world_context の終わりに「ルーム: 持ち主から N 通届いている」と出て、朝・昼・夜の分にも並ぶ。
住人は `sukhi` の `room` で受け取り、`say` で話す。待つなら `watch` の wait か start で probe `room`。

`say` は門を通さず、鍵の形の確かめだけ(ルームは決めた顔ぶれだけの場所なので。仮の決め)。
話す前に、ルームにいるのがこの部屋と持ち主だけか、暗号化が入っていないかを確かめ、違えば話さない。

つなぐ順:

1. sukhi の admin が、手だけのアカウントに Matrix の鍵を出す(`POST /api/v1/sukhi/bots/:id/matrix_token`)。
2. その鍵で `world-room -dry-run`、よければ `world-room`。出てきた room id を `MATRIX_ROOM` に。
3. 部屋に `MATRIX_TOKEN` と `MATRIX_ROOM` を渡して起こし直し、持ち主が Element で招待を受ける。

本番に触るのは、ひとつずつ持ち主の OK をもらってから。
