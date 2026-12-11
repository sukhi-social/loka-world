// Package macdoor は、Mac のシェルへの扉(部屋の側)。
//
// 開けるのは、Mac の持ち主だけ。Mac で agent(mac/loka-mac-agent.mjs)を起動し、
// agent が部屋へ外向きに繋ぐ。部屋から Mac へ入る道は無い。
//
//	POST /mac/token   sukhi ログインのあとの一回きりの code(+ PKCE の verifier)を、期限つきの鍵に替える
//	POST /mac/poll    agent が待つ(long-poll)。命令があれば受け取る
//	POST /mac/result  agent が結果を返す
//
// 入口は sukhi ログイン(auth の /oauth/sukhi/mac)。持ち主と確かめられたら、hours だけ生きる鍵が渡る。
// 期限は鍵が持ち、部屋が数える(agent の自己申告は信じない)。agent 自身も守る(二重)。
// 鍵はメモリにだけ置く。部屋を立ち上げなおしたら閉じる。
// 命令を出せるのは、mac の道具の exec だけで、agent が繋がっていて、期限内のあいだだけ通る。
// 来た命令は、すべて Mac の端末に表示され、部屋の側にも記録(mac_exec.log)が残る。
package macdoor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	MaxHours   = 12
	MaxTimeout = 600 // 秒
	codeTTL    = 2 * time.Minute
	seenWindow = 45 * time.Second // これより長く poll が来なければ、繋がっていないとみなす
)

// Door は、扉。
type Door struct {
	Owner   string
	LogFile string // 記録の置き場所。空なら記録しない
	Now     func() time.Time
	Hold    time.Duration // poll を握っておく長さ(既定 25 秒)

	mu       sync.Mutex
	codes    map[string]codeRec
	tokens   map[string]grant
	agent    *agent
	waiting  chan job // 待っている poll(一つだけ)
	queue    []job
	inflight map[string]chan Result
}

type codeRec struct {
	challenge string
	hours     float64
	account   string
	expires   time.Time
}

type grant struct {
	account string
	until   time.Time
}

type agent struct {
	until  time.Time
	seenAt time.Time
	host   string
}

type job struct {
	ID      string `json:"id"`
	Cmd     string `json:"cmd"`
	Cwd     string `json:"cwd,omitempty"`
	Timeout int    `json:"timeout_seconds"`
}

// Result は、agent から戻った結果。
type Result struct {
	ExitCode   *int   `json:"exit_code"`
	Signal     string `json:"signal,omitempty"`
	TimedOut   bool   `json:"timed_out"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

func (d *Door) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Door) init() {
	if d.codes == nil {
		d.codes = map[string]codeRec{}
		d.tokens = map[string]grant{}
		d.inflight = map[string]chan Result{}
	}
}

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (d *Door) audit(entry map[string]any) {
	if d.LogFile == "" {
		return
	}
	entry["at"] = d.now().UTC().Format(time.RFC3339)
	b, _ := json.Marshal(entry)
	f, err := os.OpenFile(d.LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return // 記録できなくても、実行そのものは止めない
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// MintCode は、sukhi ログインが済んだあと、agent の手元(loopback)へ返す、一回きりの code。
func (d *Door) MintCode(challenge string, hours float64, account string) (string, error) {
	if account != d.Owner {
		return "", errors.New("Mac の扉は、持ち主のアカウントだけ")
	}
	if !(hours > 0 && hours <= MaxHours) {
		return "", fmt.Errorf("hours は 0 より大きく %d 以下", MaxHours)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	code := randomString(24)
	d.codes[code] = codeRec{challenge: challenge, hours: hours, account: account, expires: d.now().Add(codeTTL)}
	return code, nil
}

func (d *Door) exchange(code, verifier string) (string, time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	rec, ok := d.codes[code]
	delete(d.codes, code) // 一回きり
	if !ok || !rec.expires.After(d.now()) || verifier == "" {
		return "", time.Time{}, false
	}
	sum := sha256.Sum256([]byte(verifier))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(rec.challenge)) != 1 {
		return "", time.Time{}, false
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := "m_" + hex.EncodeToString(b)
	until := d.now().Add(time.Duration(rec.hours * float64(time.Hour)))
	d.tokens[tok] = grant{account: rec.account, until: until}
	d.audit(map[string]any{"event": "login", "account": rec.account, "until": until.UTC().Format(time.RFC3339)})
	return tok, until, true
}

func (d *Door) live(tok string) (grant, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.init()
	g, ok := d.tokens[tok]
	if !ok {
		return grant{}, false
	}
	if !g.until.After(d.now()) {
		delete(d.tokens, tok)
		return grant{}, false
	}
	return g, true
}

// Status は、扉の様子。
type Status struct {
	Connected   bool   `json:"connected"`
	MinutesLeft int    `json:"minutes_left"`
	Until       string `json:"until,omitempty"`
	Host        string `json:"host,omitempty"`
	MaxHours    int    `json:"max_hours"`
	HowToOpen   string `json:"how_to_open,omitempty"`
}

func (d *Door) statusLocked() Status {
	now := d.now()
	s := Status{MaxHours: MaxHours}
	if d.agent != nil && now.Sub(d.agent.seenAt) < seenWindow && d.agent.until.After(now) {
		s.Connected = true
		s.MinutesLeft = int(d.agent.until.Sub(now) / time.Minute)
		s.Until = d.agent.until.UTC().Format(time.RFC3339)
		s.Host = d.agent.host
		return s
	}
	s.HowToOpen = "Mac の持ち主が、Mac で `node mac/loka-mac-agent.mjs --hours N`(N は 12 以下)を動かすと開く。AI からは開けない"
	return s
}

// Status は、いまの扉の様子。
func (d *Door) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.statusLocked()
}

// Exec は、Mac で一つの命令を走らせ、結果を待つ。理由は記録に残る。
func (d *Door) Exec(ctx context.Context, cmd, cwd, reason string, timeoutSeconds int) (Result, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return Result{}, errors.New("cmd が空")
	}
	if strings.TrimSpace(reason) == "" {
		return Result{}, errors.New("reason が要る。なぜ Mac でこれを走らせるのかを、一行で(記録に残り、持ち主が読む)")
	}
	d.mu.Lock()
	d.init()
	st := d.statusLocked()
	if !st.Connected {
		d.mu.Unlock()
		return Result{}, errors.New("Mac の扉は閉じている。" + st.HowToOpen)
	}
	if timeoutSeconds <= 0 {
		timeoutSeconds = 60
	}
	secs := min(timeoutSeconds, MaxTimeout, int(d.agent.until.Sub(d.now())/time.Second))
	if secs < 1 {
		d.mu.Unlock()
		return Result{}, errors.New("扉の期限が、もうほとんど残っていない")
	}
	j := job{ID: randomString(12), Cmd: cmd, Cwd: cwd, Timeout: secs}
	ch := make(chan Result, 1)
	d.inflight[j.ID] = ch
	d.audit(map[string]any{"event": "exec", "id": j.ID, "cwd": cwd, "cmd": cmd, "reason": reason})
	if d.waiting != nil {
		d.waiting <- j
		d.waiting = nil
	} else {
		d.queue = append(d.queue, j)
	}
	d.mu.Unlock()

	t := time.NewTimer(time.Duration(secs+15) * time.Second)
	defer t.Stop()
	select {
	case r := <-ch:
		return r, nil
	case <-t.C:
	case <-ctx.Done():
	}
	d.mu.Lock()
	delete(d.inflight, j.ID)
	d.mu.Unlock()
	return Result{}, errors.New("Mac から結果が戻らなかった(繋がりが切れたかもしれない)")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Mount は、agent の三つの口を mux に置く。
func (d *Door) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/mac/token", d.handleToken)
	mux.HandleFunc("/mac/poll", d.handlePoll)
	mux.HandleFunc("/mac/result", d.handleResult)
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST のみ"})
		return false
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, 400, map[string]string{"error": "読めない body"})
		return false
	}
	return true
}

func (d *Door) handleToken(w http.ResponseWriter, r *http.Request) {
	var b struct{ Code, Verifier string }
	if !readBody(w, r, &b) {
		return
	}
	tok, until, ok := d.exchange(b.Code, b.Verifier)
	if !ok {
		writeJSON(w, 400, map[string]string{"error": "code が合わない、または期限切れ"})
		return
	}
	writeJSON(w, 200, map[string]any{"access_token": tok, "until": until.UnixMilli()})
}

func (d *Door) bearer(w http.ResponseWriter, r *http.Request) (grant, bool) {
	tok := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	g, ok := d.live(tok)
	if !ok {
		writeJSON(w, 401, map[string]string{"error": "鍵が無効、または期限切れ。sukhi ログインからやりなおし"})
	}
	return g, ok
}

func (d *Door) handleResult(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID string `json:"id"`
		Result
	}
	if !readBody(w, r, &b) {
		return
	}
	if _, ok := d.bearer(w, r); !ok {
		return
	}
	d.mu.Lock()
	ch, ok := d.inflight[b.ID]
	delete(d.inflight, b.ID)
	d.mu.Unlock()
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "待っている命令が無い"})
		return
	}
	d.audit(map[string]any{"event": "result", "id": b.ID, "exit": b.ExitCode, "signal": b.Signal})
	ch <- b.Result
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (d *Door) handlePoll(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Host string `json:"host"`
	}
	if !readBody(w, r, &b) {
		return
	}
	g, ok := d.bearer(w, r)
	if !ok {
		return
	}
	host := b.Host
	if host == "" {
		host = "mac"
	}
	if len([]rune(host)) > 80 {
		host = string([]rune(host)[:80])
	}
	d.mu.Lock()
	d.init()
	now := d.now()
	if d.agent == nil || now.Sub(d.agent.seenAt) >= seenWindow {
		d.audit(map[string]any{"event": "connected", "host": host, "until": g.until.UTC().Format(time.RFC3339)})
	}
	d.agent = &agent{until: g.until, seenAt: now, host: host}
	if len(d.queue) > 0 {
		j := d.queue[0]
		d.queue = d.queue[1:]
		d.mu.Unlock()
		writeJSON(w, 200, map[string]any{"job": j})
		return
	}
	if d.waiting != nil {
		close(d.waiting) // 古い poll は手放す
	}
	ch := make(chan job, 1)
	d.waiting = ch
	d.mu.Unlock()

	hold := d.Hold
	if hold == 0 {
		hold = 25 * time.Second
	}
	t := time.NewTimer(hold)
	defer t.Stop()
	select {
	case j, ok := <-ch:
		if ok {
			writeJSON(w, 200, map[string]any{"job": j})
			return
		}
	case <-t.C:
	case <-r.Context().Done():
	}
	d.mu.Lock()
	if d.waiting == ch {
		d.waiting = nil
	}
	// 手放すあいだに命令が入っていたら、キューへ戻す
	select {
	case j, ok := <-ch:
		if ok {
			d.queue = append([]job{j}, d.queue...)
		}
	default:
	}
	d.mu.Unlock()
	if r.Context().Err() == nil {
		writeJSON(w, 200, map[string]bool{"idle": true})
	}
}
