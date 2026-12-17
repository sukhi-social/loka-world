package world

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// portion.sara の例(expect)と、Go の DefaultPortion が同じ答えになるかを、一つずつ突き合わせる。
// 正本を変えたのに Go を写し忘れたら、ここで止まる。

var (
	expectRe = regexp.MustCompile(`\(\* expect: <(.*)> \*\)`)
	sceneRe  = regexp.MustCompile(`\(\s*分:\s*(\S+)\s*\|\s*復習:\s*(\d+)\s*\|\s*やること:\s*(\d+)\s*\|\s*しおり:\s*(\d+)\s*\|\s*片づけ:\s*(\d+)\s*\)\s*->\s*portion`)
)

func TestPortionMatchesTheSaraExamples(t *testing.T) {
	r, ok := RuleByName("portion")
	if !ok {
		t.Fatal("rules/portion.sara が無い")
	}
	lines := strings.Split(r.Text, "\n")
	checked := 0
	for i, l := range lines {
		m := expectRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		if i+1 >= len(lines) {
			t.Fatalf("%d 行目の expect のあとに例が無い", i+1)
		}
		sm := sceneRe.FindStringSubmatch(lines[i+1])
		if sm == nil {
			t.Fatalf("%d 行目の例が読めない: %s", i+2, lines[i+1])
		}
		n := func(k int) int { v, _ := strconv.Atoi(sm[k]); return v }
		s := Scene{Part: sm[1], Reviews: n(2), Tasks: n(3), Shiori: n(4), Tidy: n(5)}
		var got []string
		for _, st := range DefaultPortion(s) {
			got = append(got, string(st))
		}
		want := strings.Split(m[1], ",")
		for j := range want {
			want[j] = strings.TrimSpace(want[j])
		}
		if strings.Join(got, ", ") != strings.Join(want, ", ") {
			t.Errorf("%d 行目の例 %+v: sara は <%s>、Go は <%s>", i+2, s, strings.Join(want, ", "), strings.Join(got, ", "))
		}
		checked++
	}
	if checked < 3 {
		t.Fatalf("例が少ない(%d)。朝・昼・夜に一つずつは要る", checked)
	}
}

func TestEveryStepHasWords(t *testing.T) {
	for _, st := range []Step{StepReview, StepPickTask, StepReadShiori, StepTidy, StepBody, StepTuckShiori} {
		if stepText(st, Scene{}) == string(st) {
			t.Errorf("手順 %s に文言が無い", st)
		}
	}
}
