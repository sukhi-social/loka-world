package world

import (
	"fmt"

	"loka/world/internal/rules/portion"
)

// 朝・昼・夜の分の「きまり」。
//
// 正本は rules/portion.sara。部屋は数えた数(Scene)を渡し、きまりは手順の札を、出す順に返す。
// 文言と、分に添える中身は部屋が持つ。部屋が動かすのは、正本を sara2go で Go にしたもの
// (world/internal/rules/portion)。きまりが止まったときだけ、DefaultPortion(前の Go の決まり)で動く。

// Scene は、きまりに渡す「様子」。日付の引き算は部屋が済ませ、数だけを渡す。
type Scene struct {
	Part    string // 朝・昼・夜
	Reviews int    // 期限の来た復習の札
	Tasks   int    // ひらいているやること
	Shiori  int    // しおり
	Tidy    int    // 夜の片づけの提案
}

// Step は、手順の札。名前は portion.sara の 手順 の和と同じ。
type Step string

const (
	StepReview     Step = "復習する"
	StepPickTask   Step = "やることを選ぶ"
	StepReadShiori Step = "しおりを読む"
	StepTidy       Step = "片づけを見る"
	StepBody       Step = "体を言う"
	StepTuckShiori Step = "しおりを挟む"
)

// decidePortion は、きまりに様子を渡して手順を決める。きまりが止まったり、部屋の知らない札を返したりしたら、
// DefaultPortion で動き、そのことを一行で返す。
func decidePortion(s Scene) (steps []Step, note string) {
	names, err := portion.Decide(s.Part, s.Reviews, s.Tasks, s.Shiori, s.Tidy)
	if err == nil {
		for _, n := range names {
			st := Step(n)
			if !knownStep(st) {
				err = fmt.Errorf("知らない手順 %q", n)
				break
			}
			steps = append(steps, st)
		}
	}
	if err != nil {
		return DefaultPortion(s), fmt.Sprintf("きまり portion が止まったので、いつもの形で(%v)", err)
	}
	return steps, ""
}

func knownStep(st Step) bool {
	switch st {
	case StepReview, StepPickTask, StepReadShiori, StepTidy, StepBody, StepTuckShiori:
		return true
	}
	return false
}

// DefaultPortion は、きまりが止まったときの形。正本を sara にする前の Go の決まりと同じ。
func DefaultPortion(s Scene) []Step {
	switch s.Part {
	case "朝":
		return []Step{StepReview, StepPickTask, StepReadShiori}
	case "昼":
		return []Step{StepReview}
	case "夜":
		return []Step{StepTidy, StepBody, StepTuckShiori}
	}
	return nil
}

// stepText は、手順の札を、住人に見せる一行にする。
func stepText(st Step, s Scene) string {
	switch st {
	case StepReview:
		if s.Reviews == 0 {
			return "復習: 期限の来た札は無い"
		}
		return fmt.Sprintf("復習: %d 枚。一枚ずつ、答えを見ずに思い出してから review の recall、それから grade", s.Reviews)
	case StepPickTask:
		return fmt.Sprintf("やること: %d 件ひらいている。今日とりかかるものを一つ選び、task の start", s.Tasks)
	case StepReadShiori:
		return "しおり: 選んだ案件のしおりを読み、続きから。区切りで shiori の set"
	case StepTidy:
		return fmt.Sprintf("片づけ: 提案が %d 件。どれも消さない。やると決めたものだけ、それぞれの道具で", s.Tidy)
	case StepBody:
		return "体: いまの体のひとことを body の say で(元気・ふつう・つかれ・ねむい・むり)"
	case StepTuckShiori:
		return "しおり: 今日さわった案件に、しおりを挟んでから帰る"
	}
	return string(st)
}
