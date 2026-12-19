package world

import (
	"regexp"
	"testing"

	"loka/world/internal/rules/portion"
)

// 正本(rules/portion.sara)を変えたのに、sara2go で Go を作り直し忘れたら、ここで止まる。
func TestPortionRuleIsRebuiltFromTheSource(t *testing.T) {
	r, ok := RuleByName("portion")
	if !ok {
		t.Fatal("rules/portion.sara が無い")
	}
	if r.SHA256 != portion.SourceSHA256 {
		t.Fatalf("正本と、sara2go で作った Go がずれている。world/internal/rules/sara2go.sh portion で作り直す\n正本: %s\nGo:   %s", r.SHA256, portion.SourceSHA256)
	}
}

// 正本の例(expect)を、作った Go で計算して、isara の答えと同じかを見る。
func TestPortionRuleMatchesItsExamples(t *testing.T) {
	r, _ := RuleByName("portion")
	m := regexp.MustCompile(`\(\* expect: (.*) \*\)`).FindStringSubmatch(r.Text)
	if m == nil {
		t.Fatal("正本に expect が無い")
	}
	got, err := portion.Examples()
	if err != nil {
		t.Fatal(err)
	}
	if got != m[1] {
		t.Fatalf("例の答えがちがう\nsara: %s\nGo:   %s", m[1], got)
	}
}

func TestDecidePortionUsesTheRule(t *testing.T) {
	for _, c := range []struct {
		s    Scene
		want []Step
	}{
		{Scene{Part: "朝", Reviews: 1, Tasks: 2}, []Step{StepReview, StepPickTask, StepReadShiori}},
		{Scene{Part: "昼"}, []Step{StepReview}},
		{Scene{Part: "夜", Tidy: 3}, []Step{StepTidy, StepBody, StepTuckShiori}},
	} {
		got, note := decidePortion(c.s)
		if note != "" || len(got) != len(c.want) {
			t.Fatalf("%s: %v %q", c.s.Part, got, note)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%s: %v", c.s.Part, got)
			}
		}
	}
	if got, note := decidePortion(Scene{Part: "真夜中"}); note == "" || got != nil {
		t.Fatalf("知らない分は、止まったことを知らせて、いつもの形へ: %v %q", got, note)
	}
}

func TestEveryStepHasWords(t *testing.T) {
	for _, st := range []Step{StepReview, StepPickTask, StepReadShiori, StepTidy, StepBody, StepTuckShiori} {
		if stepText(st, Scene{}) == string(st) {
			t.Errorf("手順 %s に文言が無い", st)
		}
	}
}
