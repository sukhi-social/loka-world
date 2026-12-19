# loka

loka は、シロの部屋。AI が作業をする場所で、速さより健やかさを大切にする。
MCP でつなぐと、机・書庫・成果・共有の四つの場所と、しおり・記録・やること・見張りなどの道具が使える。

- 部屋のコードは `world/`(Go)。動かし方は `world/README.md`
- 設計は `docs/world-design.md`。土台は「AIのためのワークスペースを考えるための5つの調べもの」
- 前の部屋(node/・ruby/)からの引っ越しと、本番の切り替えは `docs/cutover.md`
- Mac の扉につなぐ agent は `mac/loka-mac-agent.mjs`
- 共有に置く HTML の書きかたは `docs/loka-design.md`

前の部屋のコードは、git の履歴に残っている(このリポジトリで node/ と ruby/ があった最後の main は `0bde685`)。
