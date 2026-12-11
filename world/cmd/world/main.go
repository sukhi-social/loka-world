// world は、loka を設計から組み直した新しい部屋(docs/world-design.md)。
//
//	WORLD_DATA=<dir> go run ./cmd/world                     … stdio で待つ
//	WORLD_TRANSPORT=http WORLD_TOKEN=<合鍵> go run ./cmd/world … http://127.0.0.1:8791/mcp
//
// WORLD_WINDOW_KEY があれば、人の窓口も開く(http なら同じ口の /window/、stdio なら
// 127.0.0.1:WORLD_WINDOW_PORT(既定 8792)の /window/)。
//
// いまの部屋(node/)とデータを混ぜないように、既定の置き場所は $HOME/.shiro/world-next。
package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"loka/world/internal/clock"
	"loka/world/internal/gate"
	"loka/world/internal/sukhi"
	"loka/world/internal/window"
	"loka/world/internal/world"
)

const instructions = `ここは「loka ── シロの部屋」。作業をする場所。速さより健やかさを大切にする。

部屋の約束:
  - どの返事も、はじめに「いま」と「前回の作業からの経過」、終わりに「しおり」が来る。日付の引き算はしなくていい
  - 区切りのたびに shiori の set で、どこまで・次に を一行ずつ挟む
  - 記録(note)には出どころと確かさを添える。確かめていないことは「わからない」と書いていい
  - 見積もる前に task の estimate で、前にかかった時間を見る
  - 上書きも移動も、前のものは .trash/ へ。消したようには、見えない
  - 断られたら、返事を読む。次の一手が、だいたい書いてある
  - 外へ出すもの(share・sukhi の post と reply)は、二段の門を通る。下書きの返事を読んでから、id と hash で出す
まず welcome を呼ぶ。`

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	home, _ := os.UserHomeDir()
	dataDir := env("WORLD_DATA", filepath.Join(home, ".shiro", "world-next"))
	loc, err := time.LoadLocation(env("WORLD_TIMEZONE", "Asia/Seoul"))
	if err != nil {
		log.Fatalf("WORLD_TIMEZONE を読めない: %v", err)
	}
	w, err := world.Open(dataDir, clock.System{}, loc)
	if err != nil {
		log.Fatal(err)
	}
	var checker gate.Checker
	if key := os.Getenv("TYPESAFE_API_KEY"); key != "" {
		checker = gate.Jev{Key: key, URL: os.Getenv("TYPESAFE_JEV_URL"), Model: os.Getenv("TYPESAFE_JEV_MODEL")}
	}
	g, err := gate.Open(filepath.Join(dataDir, "state", "pending"), clock.System{}, checker, os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	r := &rig{World: w, Gate: g, Sukhi: &sukhi.Client{Base: env("SUKHI_BASE_URL", "https://sukhi.f3liz.casa"), Token: os.Getenv("SUKHI_TOKEN")}}
	var win http.Handler
	if key := os.Getenv("WORLD_WINDOW_KEY"); key != "" {
		win = http.StripPrefix("/window", (&window.Window{W: w, Key: key}).Handler())
	}
	newServer := func() *mcp.Server {
		s := mcp.NewServer(&mcp.Implementation{Name: "loka-world", Title: "loka ── シロの部屋", Version: "0.1.0"},
			&mcp.ServerOptions{Instructions: instructions})
		register(s, r)
		return s
	}

	switch env("WORLD_TRANSPORT", "stdio") {
	case "stdio":
		if win != nil {
			addr := net.JoinHostPort("127.0.0.1", env("WORLD_WINDOW_PORT", "8792"))
			mux := http.NewServeMux()
			mux.Handle("/window/", win)
			go func() {
				log.Printf("loka-world: 窓口 http://%s/window/", addr)
				hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
				if err := hs.ListenAndServe(); err != nil {
					log.Printf("窓口を開けなかった: %v", err)
				}
			}()
		}
		if err := newServer().Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			log.Fatal(err)
		}
	case "http":
		token := os.Getenv("WORLD_TOKEN")
		if token == "" {
			log.Fatal("http で待つときは WORLD_TOKEN(合鍵)が要る")
		}
		addr := net.JoinHostPort(env("WORLD_HOST", "127.0.0.1"), env("WORLD_PORT", "8791"))
		srv := newServer()
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(rw http.ResponseWriter, _ *http.Request) { rw.Write([]byte("ok\n")) })
		mux.Handle("/mcp", bearer(token, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)))
		if win != nil {
			mux.Handle("/window/", win)
		}
		log.Printf("loka-world: http://%s/mcp (data: %s)", addr, dataDir)
		hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	default:
		log.Fatal("WORLD_TRANSPORT は stdio か http")
	}
}

// bearer は、合鍵の無い呼びを 401 で断る。
func bearer(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			rw.Header().Set("WWW-Authenticate", `Bearer realm="loka-world"`)
			http.Error(rw, "合鍵が要る", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(rw, r)
	})
}
