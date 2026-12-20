// world は、loka を設計から組み直した新しい部屋(docs/world-design.md)。
//
//	WORLD_DATA=<dir> go run ./cmd/world                     … stdio で待つ
//	WORLD_TRANSPORT=http WORLD_TOKEN=<合鍵> go run ./cmd/world … http://127.0.0.1:8791/mcp
//
// WORLD_PUBLIC_URL(外から見える URL)があれば、http の口に入口(OAuth 2.1)も開く。
// Claude などは /oauth/register で登録し、合言葉(WORLD_PASSPHRASE)か sukhi でログインして鍵をもらう。
// sukhi でログインできると、Mac の扉(/mac/…)も開く(WORLD_MAC=off で閉じる)。
// どちらのときも、部屋の時計が 30 秒ごとに見張りを回す。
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

	"loka/world/internal/auth"
	"loka/world/internal/clock"
	"loka/world/internal/gate"
	"loka/world/internal/macdoor"
	"loka/world/internal/matrix"
	"loka/world/internal/pages"
	"loka/world/internal/sukhi"
	"loka/world/internal/window"
	"loka/world/internal/world"
)

const instructions = `ここは「loka ── シロの部屋」。作業をする場所。速さより健やかさを大切にする。

部屋の約束:
  - どの返事も、はじめに「いま」と「前回の作業からの経過」、終わりに「しおり」が来る。日付の引き算はしなくていい
  - 最初に welcome で名前(kodama)を決め、どの道具にも添える。同時にいるほかのこだまと、続きが混ざらない
  - 区切りのたびに shiori の set で、どこまで・次に を一行ずつ挟む
  - 記録(note)には出どころと確かさを添える。確かめていないことは「わからない」と書いていい
  - 見積もる前に task の estimate で、前にかかった時間を見る
  - 上書きも移動も、前のものは .trash/ へ。消したようには、見えない
  - 断られたら、返事を読む。次の一手が、だいたい書いてある
  - 外へ出すもの(share・sukhi の post と reply)は、二段の門を通る。下書きの返事を読んでから、id と hash で出す
  - 何かを待つときは、何度も覗かない。watch の wait か start に預ける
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
	sukhiBase := env("SUKHI_BASE_URL", "https://sukhi.f3liz.casa")
	r := &rig{World: w, Gate: g, Sukhi: &sukhi.Client{Base: sukhiBase, Token: os.Getenv("SUKHI_TOKEN")}}
	if tok, room := os.Getenv("MATRIX_TOKEN"), strings.TrimSpace(os.Getenv("MATRIX_ROOM")); tok != "" && room != "" {
		hs := os.Getenv("MATRIX_HOMESERVER")
		if hs == "" {
			dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			hs = matrix.Discover(dctx, nil, sukhiBase)
			cancel()
		}
		r.Matrix = &roomHand{M: &matrix.Client{Base: hs, Token: tok}, RoomID: room,
			Owner: strings.TrimSpace(os.Getenv("MATRIX_OWNER")), owner: env("WORLD_OWNER", "kuro43_"), lookup: os.Getenv}
		go roomClock(context.Background(), w, r.Matrix)
		log.Printf("loka-world: Matrix のルーム %s(%s)", room, hs)
	}
	go watchClock(context.Background(), r, 30*time.Second)
	var win http.Handler
	var wnd *window.Window
	if key := os.Getenv("WORLD_WINDOW_KEY"); key != "" {
		wnd = &window.Window{W: w, Key: key}
		win = http.StripPrefix("/window", wnd.Handler())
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
		public := strings.TrimRight(os.Getenv("WORLD_PUBLIC_URL"), "/")
		if token == "" && public == "" {
			log.Fatal("http で待つときは WORLD_TOKEN(合鍵)か WORLD_PUBLIC_URL(入口を開く)が要る")
		}
		addr := net.JoinHostPort(env("WORLD_HOST", "127.0.0.1"), env("WORLD_PORT", "8791"))
		srv := newServer()
		mcpHandler := newMCPHandler(srv)
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(rw http.ResponseWriter, _ *http.Request) { rw.Write([]byte("ok\n")) })
		if public == "" {
			mux.Handle("/mcp", bearer(token, mcpHandler))
		} else {
			owner := env("WORLD_OWNER", "kuro43_")
			cfg := auth.Config{Issuer: public, Passphrase: os.Getenv("WORLD_PASSPHRASE"), StaticToken: token,
				Owner: owner, Allowed: splitList(os.Getenv("WORLD_ALLOWED_ACCOUNTS"))}
			if env("WORLD_SUKHI_LOGIN", "on") != "off" {
				cfg.Upstream = &sukhi.Login{Base: sukhiBase, AppFile: filepath.Join(dataDir, "state", "oauth", "sukhi_app.json"),
					ClientID: os.Getenv("SUKHI_CLIENT_ID"), ClientSecret: os.Getenv("SUKHI_CLIENT_SECRET"), Website: public}
				if env("WORLD_MAC", "on") != "off" {
					r.Mac = &macdoor.Door{Owner: owner, LogFile: filepath.Join(dataDir, "state", "mac_exec.log")}
					r.Mac.Mount(mux)
					cfg.Mac = r.Mac
				}
			}
			if cfg.Passphrase == "" && cfg.Upstream == nil {
				log.Fatal("入口を開くなら、WORLD_PASSPHRASE か sukhi でのログインのどちらかが要る")
			}
			if wnd != nil && cfg.Upstream != nil {
				cfg.Window = wnd
				wnd.SukhiStart = auth.WindowStartPath
			}
			a, err := auth.Open(filepath.Join(dataDir, "state", "oauth"), cfg)
			if err != nil {
				log.Fatal(err)
			}
			a.Mount(mux, mcpHandler)
		}
		if win != nil {
			mux.Handle("/window/", win)
		}
		mux.Handle("GET /{$}", guide(public, win != nil))
		mux.Handle("GET /p/{project}/{name}", pages.PublicHandler(w))
		log.Printf("loka-world: http://%s/mcp (data: %s)", addr, dataDir)
		hs := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	default:
		log.Fatal("WORLD_TRANSPORT は stdio か http")
	}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimPrefix(strings.TrimSpace(p), "@"); p != "" {
			out = append(out, p)
		}
	}
	return out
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

// newMCPHandler は、セッションを持たない /mcp の受け口。claude.ai は Mcp-Session-Id を
// 引き継がずに tools/call を送ることがある。部屋はセッションに何も置かないので、毎回ひとりで受ける。
func newMCPHandler(srv *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true})
}
