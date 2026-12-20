package today

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"loka/world/internal/ui"
	"loka/world/internal/world"
)

func TestGeneratedFromCurrentSource(t *testing.T) {
	r, ok := world.RuleByName("today")
	if !ok {
		t.Fatal("正本が無い")
	}
	sum := sha256.Sum256([]byte(r.Text))
	if hex.EncodeToString(sum[:]) != SourceSHA256 {
		t.Fatal("today.sara を変えたら world/internal/rules/sara2go.sh today で作り直す")
	}
}

func TestBuild(t *testing.T) {
	d := Data{
		Shiori: func() (string, string, string, bool) { return "kakeibo", "<script>x</script>", "次", true },
		Tasks:  func(n int) ([]Task, error) { return []Task{{"t1", "領収書を集める"}}, nil },
	}
	node, err := Build(d, 5)
	if err != nil {
		t.Fatal(err)
	}
	got := string(node.HTML(func(r ui.Ref) (string, bool) { return "peek?path=desk/" + r.Key, r.Kind == "案件" }))
	want := `<div class="col gap-m"><a class="link" href="peek?path=desk/kakeibo"><div class="card"><div class="col gap-s"><h3>kakeibo</h3><p>次に: 次</p><p class="muted">ここまで: &lt;script&gt;x&lt;/script&gt;</p></div></div></a><ul><li><div data-kind="やること" data-key="t1"><p>領収書を集める</p></div></li></ul></div>`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	d.Shiori = func() (string, string, string, bool) { return "", "", "", false }
	node, err = Build(d, 5)
	if err != nil || !strings.Contains(string(node.HTML(nil)), "しおりはまだ無い") {
		t.Fatalf("%v %s", err, node.HTML(nil))
	}
}
