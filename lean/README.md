# loka を Lean に写したもの

`rhombus/` と同じ中身を、Lean 4 に写した。ただし Lean では、決まりを書くだけでなく、
その決まりが守っていることを定理として持つ。Lean 4 本体だけで動き、Mathlib は使わない。

| ファイル | 写したもの |
| --- | --- |
| `Loka/Levels.lean` | 段(L1〜L7)、`LEVEL_LABEL`、`needsReview`、`isReadOnlyByDesign` |
| `Loka/Tools.lean` | 道具の表。`tools.mjs` から `gen_tools.py` で作る(手で書き換えない) |
| `Loka/Rules.lean` | `resolveTool`・`modernize`・`flowRefusal`・`waitRefusal`・`watchRefusal`・`watchMinSeconds`・`CHOOSABLE_TOOLS` |
| `Loka/Outgoing.lean` | 二段(`outgoing.mjs` の `handle`、`levels.rhm` の `Pending`、`yes.rhm`) |

正本は、いまも `tools.mjs` と `outgoing.mjs`。表を変えたら、作りなおす。

```sh
python3 -I lean/gen_tools.py tools.mjs > lean/Loka/Tools.lean
cd lean && lake build
```

## 証明していること

- 文脈は入れ子になっている。watch で置けるもの ⊆ wait で置けるもの ⊆ run で置けるもの(`watch_sub_wait`・`wait_sub_run`)
- watch は読むだけ(L1 か L6)。見張りは見張りを増やさない(`watch_reads_only`・`watch_no_watch`)
- wait に置ける道具は、下書きを作らない(`wait_no_drafts`・`wait_never_drafts`)
- 下書きは実行しない。二段の道具は、accept なしでは走らない(`draft_never_runs`・`twoStep_needs_accept`)
- 走ったなら、前に預けた下書きがあり、期限内で、道具と hash が同じ(`ran_only_if`・`twoStep_ran`)
- 一回の accept で、一回だけ走る(`accept_once`)
- 表について:L7 は `mac_exec` だけ。外に触れる道具は L5 か L6。どの道具も、呼ぶ名前から元に戻る(`resolve_toolOf`)

hash(sha256)と検査(Jev)は、外から渡す関数にした。二段の定理は、その中身に依らない。

## 写していないもの

HTTP サーバー、MCP、`run_flow` の実行(`flow.mjs`)、部屋と状態(`ruby/`)、殻(`hako/`)は写していない。
Rhombus 版と同じく、決まりの部分だけを写した。
