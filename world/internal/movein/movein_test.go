package movein

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"loka/world/internal/clock"
	"loka/world/internal/world"
)

var old = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

func put(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
}

// oldRoom は、前の部屋の形をまねた場所を作る。
func oldRoom(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "data")
	u := "room/users/kuro43_/"
	put(t, src, u+"desk/plan/計画.md", "# 計画\n")
	put(t, src, u+"library/ref.txt", "参考")
	put(t, src, u+"achievements/done.md", "できた")
	put(t, src, u+"shared_drive/hello.html", "<p>hi</p>")
	put(t, src, u+"desk/.trash/old.md", "ごみ")
	put(t, src, u+"diary/public/2026-01-01.md", "---\ndate: '2026-01-01'\nmood: ok\n---\n\nはれ\n")
	put(t, src, u+"diary/private/2026-01-02.md", "---\ndate: '2026-01-02'\n---\n\nないしょ\n")
	put(t, src, u+"misc/z.txt", "?")
	put(t, src, "room/users/someone/desk/q.md", "ほかの人")
	put(t, src, "room/teams/t1/shared_drive/s.md", "チーム")
	put(t, src, "state/passphrase", "secret-pass")
	put(t, src, "state/auth.json", `{"token":"secret-token"}`)
	put(t, src, "state/settings.json", `{}`)
	put(t, src, "state/users/kuro43_/focus.json", `{}`)
	put(t, src, "state/users/kuro43_/rhythm/2026-01-01.jsonl", `{"at":"2026-01-01T09:00:00+09:00","event":"focus_start"}`+"\n")
	put(t, src, "state/users/kuro43_/tasks.jsonl", strings.Join([]string{
		`{"at":"2026-01-01T09:00:00+09:00","op":"add","id":1,"content":"窓をふく","due":null}`,
		`{"at":"2026-01-01T09:10:00+09:00","op":"add","id":2,"content":"手紙を書く","due":"2026-01-05"}`,
		`{"at":"2026-01-01T10:00:00+09:00","op":"done","id":1}`,
		`{"at":"2026-01-01T10:00:00+09:00","op":"done","id":9}`,
		`こわれた行`,
		`{"at":"2026-01-02T09:00:00+09:00","op":"add","id":3,"content":"花に水"}`,
	}, "\n")+"\n")
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "room/users/kuro43_/desk/link")); err != nil {
		t.Fatal(err)
	}
	return src
}

// fingerprint は、場所の中身の指紋(名前・中身・時刻・権限)。
func fingerprint(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		info, _ := os.Lstat(p)
		line := p + " " + info.Mode().String() + " " + info.ModTime().UTC().String()
		if info.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			s := sha256.Sum256(b)
			line += " " + hex.EncodeToString(s[:])
		}
		lines = append(lines, line)
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func TestDryRunWritesNothing(t *testing.T) {
	src := oldRoom(t)
	before := fingerprint(t, src)
	dst := filepath.Join(t.TempDir(), "next")
	rep, err := Run(Plan{Src: src, Dst: dst, Account: "kuro43_", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("dry-run なのに運び先ができた: %v", err)
	}
	if fingerprint(t, src) != before {
		t.Fatal("前の部屋が変わった")
	}
	if len(rep.Files) != 7 || rep.Diary != 2 || rep.Tasks != 3 || rep.TasksDone != 1 {
		t.Fatalf("数がちがう: files=%d diary=%d tasks=%d done=%d", len(rep.Files), rep.Diary, rep.Tasks, rep.TasksDone)
	}
}

func TestMoveIn(t *testing.T) {
	src := oldRoom(t)
	before := fingerprint(t, src)
	dst := filepath.Join(t.TempDir(), "next")
	rep, err := Run(Plan{Src: src, Dst: dst, Account: "kuro43_"})
	if err != nil {
		t.Fatal(err)
	}
	if fingerprint(t, src) != before {
		t.Fatal("前の部屋が変わった")
	}

	want := map[string]string{
		"room/desk/plan/計画.md":                     "# 計画\n",
		"room/library/ref.txt":                     "参考",
		"room/achievements/done.md":                "できた",
		"room/shared_drive/hello.html":             "<p>hi</p>",
		"room/library/diary/public/2026-01-01.md":  "---\ndate: '2026-01-01'\nmood: ok\n---\n\nはれ\n",
		"room/library/diary/private/2026-01-02.md": "---\ndate: '2026-01-02'\n---\n\nないしょ\n",
	}
	for rel, body := range want {
		p := filepath.Join(dst, filepath.FromSlash(rel))
		b, err := os.ReadFile(p)
		if err != nil || string(b) != body {
			t.Fatalf("%s: %q %v", rel, b, err)
		}
		info, _ := os.Stat(p)
		if !info.ModTime().Equal(old) {
			t.Fatalf("%s の時刻が変わった: %v", rel, info.ModTime())
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s の権限: %v", rel, info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "room/library/前の部屋/rhythm/2026-01-01.jsonl")); err != nil {
		t.Fatal(err)
	}

	// 鍵・ごみ箱・リンク・ほかの人のものは、運び先のどこにも無い。
	filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if d.Type()&fs.ModeSymlink != 0 {
			t.Fatalf("リンクが運ばれた: %s", p)
		}
		if d.Type().IsRegular() {
			b, _ := os.ReadFile(p)
			for _, s := range []string{"secret-pass", "secret-token", "ごみ", "ほかの人", "チーム"} {
				if strings.Contains(string(b), s) && !strings.HasSuffix(p, ReportFile) {
					t.Fatalf("%s に %q が運ばれた", p, s)
				}
			}
		}
		return nil
	})

	// 報告。
	b, err := os.ReadFile(filepath.Join(dst, "state", ReportFile))
	if err != nil {
		t.Fatal(err)
	}
	var got Report
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.TaskIDs["2"] != "t2" || len(got.OtherAccounts) != 1 || got.OtherAccounts[0] != "someone" {
		t.Fatalf("報告: %+v", got)
	}
	skipped := map[string]bool{}
	for _, s := range rep.Skipped {
		skipped[s.Path] = true
	}
	for _, p := range []string{"state/passphrase", "state/auth.json", "state/settings.json", "room/teams/t1",
		"room/users/kuro43_/misc", "room/users/kuro43_/desk/.trash", "room/users/kuro43_/desk/link",
		"state/users/kuro43_/focus.json", "state/users/kuro43_/tasks.jsonl:4", "state/users/kuro43_/tasks.jsonl:5"} {
		if !skipped[p] {
			t.Errorf("報告に %s が無い", p)
		}
	}

	// 新しい部屋で開ける。タスクが続きから数えられる。
	w, err := world.Open(dst, &clock.Fixed{T: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	all, err := w.TaskList(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("タスク: %+v", all)
	}
	var letter world.TaskView
	for _, v := range all {
		if v.ID == "t2" {
			letter = v
		}
		if v.ID == "t1" && v.State != "おわった" {
			t.Fatalf("t1 は終わっているはず: %+v", v)
		}
	}
	if letter.Content != "手紙を書く(期日 2026-01-05)" || letter.State != "まだ" {
		t.Fatalf("t2: %+v", letter)
	}
	nv, err := w.TaskAdd("つぎ", "")
	if err != nil || nv.ID != "t4" {
		t.Fatalf("次の id: %+v %v", nv, err)
	}
	if got, _, err := w.Room.Read("library/diary/public/2026-01-01.md"); err != nil || !strings.Contains(got, "はれ") {
		t.Fatalf("書庫の日記を読めない: %q %v", got, err)
	}
}

func TestRefusesUnsafePlaces(t *testing.T) {
	src := oldRoom(t)
	full := t.TempDir()
	put(t, full, "x", "前からある")
	cases := map[string]Plan{
		"空ではない":    {Src: src, Dst: full, Account: "kuro43_"},
		"前の部屋の中":   {Src: src, Dst: filepath.Join(src, "next"), Account: "kuro43_"},
		"前の部屋そのもの": {Src: src, Dst: src, Account: "kuro43_"},
		"前の部屋を含む":  {Src: src, Dst: filepath.Dir(src), Account: "kuro43_"},
		"いない住人":    {Src: src, Dst: filepath.Join(t.TempDir(), "n"), Account: "nobody"},
		"変な住人":     {Src: src, Dst: filepath.Join(t.TempDir(), "n"), Account: "../x"},
		"前の部屋が無い":  {Src: filepath.Join(t.TempDir(), "none"), Dst: filepath.Join(t.TempDir(), "n"), Account: "kuro43_"},
	}
	before := fingerprint(t, src)
	for name, p := range cases {
		if _, err := Run(p); err == nil {
			t.Errorf("%s: 断るはず", name)
		}
	}
	if fingerprint(t, src) != before {
		t.Fatal("前の部屋が変わった")
	}
	if b, _ := os.ReadFile(filepath.Join(full, "x")); string(b) != "前からある" {
		t.Fatal("空ではない運び先を触った")
	}
}
