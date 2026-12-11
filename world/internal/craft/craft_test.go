package craft

import (
	"context"
	"strings"
	"testing"
	"time"

	"loka/world/internal/room"
)

func box(t *testing.T) *room.Box {
	t.Helper()
	b, err := room.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

var fixed = func() time.Time { return time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC) }

func run(t *testing.T, b *room.Box, src string, args map[string]any) (Result, error) {
	t.Helper()
	return Run(context.Background(), b, fixed, "kakeibo", "t", []byte(src), args)
}

func TestReadsAndWritesOnlyInsideTheProject(t *testing.T) {
	b := box(t)
	b.Write("desk/kakeibo/nov.csv", "食費,1200\n本,800\n", fixed())
	b.Write("desk/other/secret.md", "ひみつ", fixed())
	b.Write("library/ref.md", "参考", fixed())

	src := `
def run(args):
    total = 0
    for line in read(args["file"]).strip().split("\n"):
        total += int(line.split(",")[1])
    write("sum.md", "合計 %d" % total)
    return {"total": total, "files": [e["path"] for e in ls()]}
`
	r, err := run(t, b, src, map[string]any{"file": "nov.csv"})
	if err != nil {
		t.Fatal(err)
	}
	v := r.Value.(map[string]any)
	if v["total"] != int64(2000) || len(r.Wrote) != 1 || r.Wrote[0] != "desk/kakeibo/sum.md" {
		t.Fatalf("%#v %v", v, r.Wrote)
	}
	if text, _, _ := b.Read("desk/kakeibo/sum.md"); text != "合計 2000" {
		t.Fatalf("sum = %q", text)
	}

	for _, bad := range []string{
		`def run(a): return read("../other/secret.md")`,
		`def run(a): return read("../../library/ref.md")`,
		`def run(a): return read("/desk/other/secret.md")`,
		`def run(a): return ls("..")`,
		`def run(a): write("../other/x.md", "x")`,
		`def run(a): write("tools/t.star", "x")`,
	} {
		if _, err := run(t, b, bad, nil); err == nil {
			t.Errorf("must refuse: %s", bad)
		}
	}
}

func TestLimitsAndShape(t *testing.T) {
	b := box(t)
	if _, err := run(t, b, "def run(a):\n    while True:\n        pass\n", nil); err == nil || !strings.Contains(err.Error(), "止まった") {
		t.Fatalf("endless loop: %v", err)
	}
	if _, err := run(t, b, `x = 1`, nil); err == nil || !strings.Contains(err.Error(), "def run") {
		t.Fatalf("no run: %v", err)
	}
	if _, err := run(t, b, `load("x.star", "y")`+"\ndef run(a): return 1", nil); err == nil {
		t.Fatal("load must be refused")
	}
	if _, err := run(t, b, `def run(a): return "x" * 70000`, nil); err == nil || !strings.Contains(err.Error(), "大きすぎる") {
		t.Fatalf("big output: %v", err)
	}
	r, err := run(t, b, `def run(a): return json.encode({"n": a["n"] + 1})`, map[string]any{"n": float64(1)})
	if err != nil || r.Value != `{"n":2}` {
		t.Fatalf("%v %v", r.Value, err)
	}
	if _, err := Run(context.Background(), b, fixed, "../x", "t", []byte(`def run(a): return 1`), nil); err == nil {
		t.Fatal("bad project must be refused")
	}
}

func TestParseTrialPath(t *testing.T) {
	p, n, err := ParseTrialPath("desk/kakeibo/tools/sum_csv.star")
	if err != nil || p != "kakeibo" || n != "sum_csv" {
		t.Fatalf("%s %s %v", p, n, err)
	}
	for _, bad := range []string{"desk/kakeibo/sum.star", "library/x/tools/a.star", "desk/k/tools/Bad.star", "desk/../tools/a.star", "desk/k/tools/a.py"} {
		if _, _, err := ParseTrialPath(bad); err == nil {
			t.Errorf("must refuse %s", bad)
		}
	}
}

func TestCheckCond(t *testing.T) {
	cases := []struct {
		expr   string
		result any
		want   bool
	}{
		{"len(result) > 0", []any{"a"}, true},
		{"len(result) > 0", []any{}, false},
		{`result["connected"]`, map[string]any{"connected": true}, true},
		{`any([m["from"] == "kuro43_" for m in result])`, []map[string]string{{"from": "x"}, {"from": "kuro43_"}}, true},
		{"result == None", nil, true},
	}
	for _, c := range cases {
		got, err := CheckCond(c.expr, c.result)
		if err != nil || got != c.want {
			t.Errorf("%s: got %v, %v", c.expr, got, err)
		}
	}
	if _, err := CheckCond(`load("x", "y")`, nil); err == nil {
		t.Error("文は読めないはず")
	}
	if _, err := CheckCond("[i for i in range(10000000)]", nil); err == nil {
		t.Error("手数の上限で止まるはず")
	}
	if err := ValidCond("len(result"); err == nil {
		t.Error("壊れた式は預からないはず")
	}
	if err := ValidCond(""); err == nil {
		t.Error("空は預からないはず")
	}
}
