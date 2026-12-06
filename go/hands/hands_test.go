package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestBox(t *testing.T) *Box {
	t.Helper()
	b, err := OpenBox(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWriteAndRead(t *testing.T) {
	b := newTestBox(t)
	p, prev, err := b.Write("diary/private/2026-12-06.md", "いちにち目。", time.Now())
	if prev != "" {
		t.Fatalf("first write moves nothing to trash, got %q", prev)
	}
	if err != nil {
		t.Fatal(err)
	}
	if p != "diary/private/2026-12-06.md" {
		t.Fatalf("path: %s", p)
	}
	got, err := b.Read(p)
	if err != nil || got != "いちにち目。" {
		t.Fatalf("read: %q %v", got, err)
	}
}

func TestOverwriteMovesToTrash(t *testing.T) {
	b := newTestBox(t)
	b.Write("diary/public/note.md", "はじめの一文", time.Now()) //nolint:errcheck // 下敷き
	p, prev, err := b.Write("diary/public/note.md", "かき直した", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if prev == "" || !strings.Contains(prev, ".trash/") {
		t.Fatalf("overwrite must report the .trash destination, got %q", prev)
	}
	// 新しいものが在り、前のものは、.trash に残っている。
	got, _ := b.Read(p)
	if got != "かき直した" {
		t.Fatalf("overwritten content: %q", got)
	}
	trashPath, _, err := b.Write(".trash-check-probe", "", time.Now()) // .trash への直書きは断られる
	if err == nil || !strings.Contains(err.Error(), ".trash") {
		t.Fatalf("direct .trash write must be refused, got %q, %v", trashPath, err)
	}
	entries, _ := os.ReadDir(filepath.Join(b.dir, ".trash", "diary", "public"))
	found := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "note.md.") {
			found = true
		}
	}
	if !found {
		t.Fatal("previous version must survive in .trash/")
	}
}

func TestHonestAbsence(t *testing.T) {
	b := newTestBox(t)
	got, err := b.Read("diary/private/2099-01-01.md")
	if err != nil || got != "" {
		t.Fatalf("absence must be honest and quiet: %q %v", got, err)
	}
}

func TestTrashAndLogAreHidden(t *testing.T) {
	b := newTestBox(t)
	os.MkdirAll(filepath.Join(b.dir, "desk", ".trash"), 0o700)
	os.MkdirAll(filepath.Join(b.dir, "desk", ".log"), 0o700)
	b.Write("desk/visible.md", "x", time.Now()) //nolint:errcheck // 下敷き
	tree, err := b.Tree("desk", 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range tree {
		if strings.Contains(line, ".trash") || strings.Contains(line, ".log") {
			t.Fatalf(".trash/.log must not be shown: %v", tree)
		}
	}
}

func TestSymlinkEscapeRefused(t *testing.T) {
	outside := t.TempDir()
	box, err := OpenBox(filepath.Join(outside, "box"))
	if err != nil {
		t.Fatal(err)
	}
	// 箱の外に、秘密を置いて、symlink で指す。
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("ひみつ"), 0o600)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(box.dir, "leak.md")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := box.Read("leak.md"); err == nil {
		t.Fatal("os.Root must refuse the symlink escape")
	}
}

func TestTaskLifecycle(t *testing.T) {
	b := newTestBox(t)
	if tasks := b.LoadTasks(); len(tasks) != 0 {
		t.Fatalf("fresh box has no tasks: %v", tasks)
	}
	if err := b.SaveTasks([]Task{{ID: 1, Content: "ひとつめ"}}); err != nil {
		t.Fatal(err)
	}
	tasks := b.LoadTasks()
	if len(tasks) != 1 || tasks[0].Content != "ひとつめ" {
		t.Fatalf("tasks: %+v", tasks)
	}
	tasks[0].Done = true
	if err := b.SaveTasks(tasks); err != nil {
		t.Fatal(err)
	}
	if !b.LoadTasks()[0].Done {
		t.Fatal("done must persist")
	}
}

// 持ち時間で切られた待ちは、満足とは書かない(lean/Loka/TwoSights.lean の Honest)。
func TestWaitTruncatedIsNotSatisfied(t *testing.T) {
	sec := 1.0
	steps := []Step{
		{ID: "z", Wait: &WaitSpec{Seconds: &sec}},
		{ID: "go", Tool: "echo", When: &When{Ref: "z.wait.satisfied"}},
	}
	call := func(context.Context, string, map[string]any) (any, error) { return "echoed", nil }
	out := runFlow(context.Background(), steps, call, 0.05)
	w := out.Steps[0].Wait
	if out.Steps[0].Status != "timed_out" || w["satisfied"] != false || w["truncated"] != true || w["requested_seconds"] != 1.0 {
		t.Fatalf("切られた待ち: %+v", out.Steps[0])
	}
	if out.Steps[1].Status != "skipped" {
		t.Fatalf("満足でない待ちのあとが、走ってしまった: %+v", out.Steps[1])
	}
}

// 日記は diary/<public|private>/ の外へ書かない。
func TestDiaryStaysInDiary(t *testing.T) {
	b := newTestBox(t)
	ctx := context.Background()
	for _, args := range []map[string]any{
		{"date": "../desk/x", "text": "そと"},
		{"visibility": "../desk", "text": "そと"},
		{"date": "2026-12-06/../../desk/x", "text": "そと"},
	} {
		if _, err := b.dispatch(ctx, "diary_write", args); err == nil {
			t.Fatalf("diary の外へ書けてしまった: %v", args)
		}
	}
	out, err := b.dispatch(ctx, "diary_write", map[string]any{"date": "2026-12-06", "text": "きょう"})
	if err != nil {
		t.Fatal(err)
	}
	if p := out.(map[string]any)["path"]; p != "diary/private/2026-12-06.md" {
		t.Fatalf("既定は private: %v", p)
	}
}
