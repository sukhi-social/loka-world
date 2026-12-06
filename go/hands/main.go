// Package main is loka's Go room — hands, status, clock, focus, pomodoro, desk,
// flow and watch, behind the par-mcp gateway (docs/go-base-plan.md Phase 1-2).
//
//	HANDS_ROOT=<dir> go run .    … stdio で待つ(gateway の backend になる)
//
// 作法(room.rb・hako と同じ):
//   - 道は root の下だけ。os.Root が、symlink も .. も断る
//   - 消さない。上書きも、前のものを .trash/ へ移す
//   - 返事は、短く。断るときは、次の一手を名指す
//   - 無いものは「無い」と、正直に。打ち切りは、打ち切りとして伝える
package main

import (
	"context"
	"flag"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// roomInstructions は、部屋の入口の言葉。gateway が、これを clients へ運ぶ。
// ここに、部屋の根の作法(root UX)を、一度だけ書く。アプリは、これを引き継ぐ。
// 人間が、窓の閉じ方を一度覚えると、どのアプリでも同じだと仮定するように(NN/g の
// 一貫性と標準)、住人は、部屋の作法を一度覚えて、新しい世界も同じ形だと仮定してよい。
// アプリの説明は、根と違うところだけを言う。
const roomInstructions = `ここは「loka ── シロの部屋」の、Go に引っ越した最初の部屋。作業をする場所。速さより健やかさを大切にする。

部屋の作法(どの道具でも同じ。新しい世界も、この形):
  - 呼びかた … 家族の道具は { tool: "家族", args: { do: "動作", … } }。家族に入らない道具は、名前だけ
  - 本文は text。番号は id。変化の続きは since(前回の时刻を置くと、それから変わったものだけ来る)
  - 断られたら、返事を読む。次の一手が、だだい書いてある
  - 無いものは「無い」と返る。打ち切られた待ちは truncated で伝える。嘘の成功は、無い
  - 出すもの(外に見えるもの)は、二段の門:検査して預かり(pending)、返事の id と hash を読んで、
    accept: { id, hash } を足して呼びなおすと、一回だけ出る。本文を変えたら、下書きからやりなおし
  - 上書きも消すことも、前のものを .trash/ へ移す。消したようには、見えない
  - 列は、両端だけ届くことがある。続きは since か、返事に書かれた道で

机(desk)は自由な作業スペース。desk_tree で見て、desk_read・desk_write・desk_mv で手を動かす。
置き場所は PARA を目安に:案件は desk/<project>/、参考は desk/library/(書庫)、完成したら desk/achievements/。
日記(diary_write・diary_read)と集中(focus)とポモドーロ(pomodoro)の記録は、作業を健やかに続けるためのもの。
待つときは、覗かずに run_flow の wait で。日単位の待ちは watch に預ける。
上書きも消すことも、前のものを .trash/ へ移す。無いものは「無い」と返る。
断られたら、返事を読む。次の一手が、だいたい書いてある。`

func main() {
	rootDir := flag.String("root", os.Getenv("HANDS_ROOT"), "data root (HANDS_ROOT)")
	flag.Parse()
	if *rootDir == "" {
		log.Fatal("HANDS_ROOT (or -root) is required")
	}
	box, err := OpenBox(*rootDir)
	if err != nil {
		log.Fatal(err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "loka-room", Version: "0.1.0"},
		&mcp.ServerOptions{Instructions: roomInstructions})

	registerRoom(server, box)

	ctx := context.Background()
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
