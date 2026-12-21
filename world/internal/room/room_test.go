package room

import (
	"strings"
	"testing"
	"time"
)

func TestWriteKeepsPreviousInTrash(t *testing.T) {
	b, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	if prev, err := b.Write("desk/kakeibo/plan.md", "一", now); err != nil || prev != "" {
		t.Fatalf("first write: %q %v", prev, err)
	}
	prev, err := b.Write("desk/kakeibo/plan.md", "二", now.Add(time.Second))
	if err != nil || !strings.HasPrefix(prev, ".trash/desk/kakeibo/plan.md.") {
		t.Fatalf("second write: %q %v", prev, err)
	}
	text, trunc, err := b.Read("desk/kakeibo/plan.md")
	if err != nil || text != "二" || trunc {
		t.Fatalf("read: %q %v %v", text, trunc, err)
	}
	tree, _ := b.Tree("", 5)
	for _, e := range tree {
		if strings.Contains(e.Path, ".trash") {
			t.Fatalf("tree shows trash: %v", e)
		}
	}
}

func TestRefusals(t *testing.T) {
	b, _ := Open(t.TempDir())
	now := time.Now()
	for _, p := range []string{"../x", "etc/passwd", ".trash/a", "desk/.trash/a"} {
		if _, err := b.Write(p, "x", now); err == nil {
			t.Errorf("write %q should be refused", p)
		}
	}
	if _, err := b.Write("shared_drive/a.html", "x", now); err == nil || !strings.Contains(err.Error(), "二段の門") {
		t.Errorf("shared_drive should be refused with the gate note, got %v", err)
	}
	if _, err := b.Write("desk", "x", now); err == nil {
		t.Errorf("writing an area itself should be refused")
	}
	if _, _, err := b.Read("desk/none.md"); err == nil || !strings.Contains(err.Error(), "tree") {
		t.Errorf("missing read should name the next move, got %v", err)
	}
}

func TestMove(t *testing.T) {
	b, _ := Open(t.TempDir())
	now := time.Now()
	b.Write("desk/a/x.md", "x", now)
	b.Write("achievements/x.md", "old", now)
	if err := b.Move("desk/a/x.md", "achievements/x.md"); err == nil {
		t.Fatal("move onto existing should be refused")
	}
	if err := b.Move("desk/a/x.md", "achievements/2026/x.md"); err != nil {
		t.Fatal(err)
	}
	if text, _, err := b.Read("achievements/2026/x.md"); err != nil || text != "x" {
		t.Fatalf("%q %v", text, err)
	}
}

func TestAppendAndChanged(t *testing.T) {
	b, _ := Open(t.TempDir())
	if err := b.Append("desk/ひろば/board.md", "一\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Append("desk/ひろば/board.md", "二\n"); err != nil {
		t.Fatal(err)
	}
	text, _, _ := b.Read("desk/ひろば/board.md")
	if text != "一\n二\n" {
		t.Fatalf("append: %q", text)
	}
	if err := b.Append("shared_drive/x.md", "x"); err == nil {
		t.Error("shared_drive へは足せない")
	}
	if err := b.Append("desk/ひろば/board.md", strings.Repeat("あ", MaxAppend)); err == nil {
		t.Error("大きすぎは断る")
	}
	before := time.Now().Add(-time.Minute)
	cs, err := b.Changed("desk/ひろば", before, 0)
	if err != nil || len(cs) != 1 || cs[0].Path != "desk/ひろば/board.md" {
		t.Fatalf("changed: %v %v", cs, err)
	}
	if cs, _ := b.Changed("desk/ひろば", time.Now().Add(time.Minute), 0); len(cs) != 0 {
		t.Fatalf("後の時刻なら空: %v", cs)
	}
	if cs, err := b.Changed("desk/まだ無い", before, 0); err != nil || len(cs) != 0 {
		t.Fatalf("無い道は空: %v %v", cs, err)
	}
}
