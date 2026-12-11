package macdoor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func post(t *testing.T, url, tok string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(b))
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func TestDoorRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	logf := filepath.Join(t.TempDir(), "mac_exec.log")
	d := &Door{Owner: "kuro43_", LogFile: logf, Now: func() time.Time { return now }, Hold: 2 * time.Second}
	mux := http.NewServeMux()
	d.Mount(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if _, err := d.MintCode("x", 2, "someone"); err == nil {
		t.Fatal("持ち主でなければ code は出ない")
	}
	if _, err := d.MintCode("x", 13, "kuro43_"); err == nil {
		t.Fatal("13 時間は断る")
	}
	verifier := strings.Repeat("m", 43)
	sum := sha256.Sum256([]byte(verifier))
	code, _ := d.MintCode(base64.RawURLEncoding.EncodeToString(sum[:]), 2, "kuro43_")

	if st, _ := post(t, srv.URL+"/mac/token", "", map[string]string{"code": code, "verifier": "wrong"}); st != 400 {
		t.Fatal("verifier がちがえば断る")
	}
	if st, _ := post(t, srv.URL+"/mac/token", "", map[string]string{"code": code, "verifier": verifier}); st != 400 {
		t.Fatal("code は一回きり")
	}
	code, _ = d.MintCode(base64.RawURLEncoding.EncodeToString(sum[:]), 2, "kuro43_")
	st, m := post(t, srv.URL+"/mac/token", "", map[string]string{"code": code, "verifier": verifier})
	if st != 200 {
		t.Fatalf("token: %d %v", st, m)
	}
	tok := m["access_token"].(string)

	if _, err := d.Exec(context.Background(), "ls", "", "見る", 10); err == nil {
		t.Fatal("agent が繋がる前は閉じている")
	}
	if st, _ := post(t, srv.URL+"/mac/poll", "nope", map[string]string{}); st != 401 {
		t.Fatal("鍵なしの poll は 401")
	}
	// 一度目の poll(idle)で、繋がったことになる
	if st, m := post(t, srv.URL+"/mac/poll", tok, map[string]string{"host": "mini"}); st != 200 || m["idle"] != true {
		t.Fatalf("poll: %d %v", st, m)
	}
	if s := d.Status(); !s.Connected || s.Host != "mini" || s.MinutesLeft != 120 {
		t.Fatalf("status: %+v", s)
	}
	if _, err := d.Exec(context.Background(), "ls", "", "", 10); err == nil {
		t.Fatal("reason が要る")
	}

	// agent の役: 待って、命令を受けて、結果を返す
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, m := post(t, srv.URL+"/mac/poll", tok, map[string]string{"host": "mini"})
		j := m["job"].(map[string]any)
		post(t, srv.URL+"/mac/result", tok, map[string]any{"id": j["id"], "exit_code": 0, "stdout": "a.txt\n" + j["cmd"].(string)})
	}()
	time.Sleep(100 * time.Millisecond)
	r, err := d.Exec(context.Background(), "ls ~/Desktop", "", "机の上を見る", 10)
	<-done
	if err != nil || r.ExitCode == nil || *r.ExitCode != 0 || !strings.Contains(r.Stdout, "ls ~/Desktop") {
		t.Fatalf("exec: %+v %v", r, err)
	}
	log, _ := os.ReadFile(logf)
	for _, want := range []string{`"event":"login"`, `"event":"connected"`, `"reason":"机の上を見る"`, `"event":"result"`} {
		if !strings.Contains(string(log), want) {
			t.Errorf("記録に %s が無い: %s", want, log)
		}
	}

	// 期限が来たら、鍵は通らない
	now = now.Add(2*time.Hour + time.Minute)
	if st, _ := post(t, srv.URL+"/mac/poll", tok, map[string]string{}); st != 401 {
		t.Fatal("期限切れの鍵は 401")
	}
	if d.Status().Connected {
		t.Fatal("期限が来たら閉じている")
	}
}
