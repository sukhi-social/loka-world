// world-room は、はじめの一度だけ、sukhi の Matrix に、部屋と持ち主のふたりのルームを作る。
//
//	MATRIX_TOKEN=… world-room -dry-run      だれとしてどこに作るかだけ見る
//	MATRIX_TOKEN=… world-room               作って、持ち主を招く
//
// ルームは招待制で、暗号化なし(この部屋は暗号を扱わない)。Element で作ると暗号化が既定で入るので、部屋の側から作る。
// 作ったら、出てきた room id を MATRIX_ROOM として部屋の鍵置き場に入れる。持ち主は Element で招待を受ける。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"loka/world/internal/matrix"
)

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	name := flag.String("name", "loka の部屋", "ルームの名前")
	owner := flag.String("owner", env("MATRIX_OWNER", ""), "招く持ち主の Matrix ID(空なら、鍵のサーバー名と WORLD_OWNER から作る)")
	dry := flag.Bool("dry-run", false, "作らずに、だれとしてどこに作るかだけを出す")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	hs := os.Getenv("MATRIX_HOMESERVER")
	if hs == "" {
		hs = matrix.Discover(ctx, nil, env("SUKHI_BASE_URL", "https://sukhi.f3liz.casa"))
	}
	c := &matrix.Client{Base: hs, Token: os.Getenv("MATRIX_TOKEN")}
	if err := c.Ready(); err != nil {
		fail(err)
	}
	me, err := c.WhoAmI(ctx)
	if err != nil {
		fail(fmt.Errorf("鍵がだれのものか聞けなかった: %w", err))
	}
	who := *owner
	if who == "" {
		_, server, ok := strings.Cut(me.UserID, ":")
		if !ok {
			fail(fmt.Errorf("鍵の Matrix ID %q からサーバー名が読めない。-owner で持ち主を書く", me.UserID))
		}
		who = "@" + strings.ToLower(env("WORLD_OWNER", "kuro43_")) + ":" + server
	}
	if who == me.UserID {
		fail(fmt.Errorf("持ち主(%s)が、鍵の持ち主と同じ。部屋の手だけのアカウントの鍵を使う", who))
	}
	fmt.Printf("ホームサーバー: %s\n部屋の手: %s(端末 %s)\n招く持ち主: %s\nルームの名前: %s\n", hs, me.UserID, me.DeviceID, who, *name)
	if *dry {
		fmt.Println("(-dry-run なので、まだ作っていない)")
		return
	}
	room, err := c.CreateRoom(ctx, *name, []string{who})
	if err != nil {
		fail(fmt.Errorf("ルームを作れなかった: %w", err))
	}
	if enc, err := c.Encrypted(ctx, room); err == nil && enc {
		fmt.Fprintln(os.Stderr, "気をつけて: ルームに暗号化が入っている。この部屋はこのルームでは話さない")
	}
	fmt.Printf("作った: %s\n次に: MATRIX_ROOM=%s を部屋の鍵置き場に入れて、部屋を起こし直す。持ち主は Element で招待を受ける\n", room, room)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "world-room:", err)
	os.Exit(1)
}
