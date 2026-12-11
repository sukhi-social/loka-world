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

## どこに何があるか

| 場所 | 中身 |
| --- | --- |
| `internal/clock` | いまの時刻と、経過の言い方(「3日と5時間」) |
| `internal/room` | 部屋の箱(os.Root)。消さない作法 |
| `internal/world` | しおり・記録・やること・復習・体・夜の片づけ、と毎回わたす world_context |
| `cmd/world` | MCP の入口。8 つの道具 |

## どの返事にも

はじめの一行に、いまの時刻と、前回の作業からの経過。終わりの数行に、体のひとこと・
ひらいているやること・期限の来た復習・いまの案件のしおり。`structuredContent.world_context` にも同じものが入る。
