// Package sights is the Go shape of docs/two-sights.md and lean/Loka/TwoSights.lean.
//
//	bestAtEitherEnd     -> best_is_at_either_end (+ trimming_never_hurts)
//	namesNextCall       -> the design eye of gate_makes_the_resident_look
//	WaitCost / HowToWait-> entrusting_costs_nothing
//	Incubate            -> stepping_aside_beats_grinding (Wallas 1926)
package sights

import (
	"fmt"
	"strings"
)

// PeekMaxMS mirrors loka-pace: a wait is at most 150s; longer waits are entrusted.
const PeekMaxMS = 150_000

// MaxAttempts mirrors the overthinking premise (2505.17813).
const MaxAttempts = 3

// Bounded is the gist-first shape of a long list: both ends, the omitted count,
// and a hint that names the next call.
type Bounded struct {
	Shown   []string
	Omitted int
	Hint    string // empty when nothing was omitted
}

// BestAtEitherEnd keeps the first head and last tail items; the hint names how to see the rest.
func BestAtEitherEnd(items []string, head, tail int, next string) Bounded {
	if head < 0 || tail < 0 || head+tail >= len(items) {
		return Bounded{Shown: items}
	}
	omitted := len(items) - head - tail
	shown := append(append([]string{}, items[:head]...), items[len(items)-tail:]...)
	hint := next
	if hint == "" {
		hint = fmt.Sprintf("残り %d 件。範囲を狭めて、もう一度", omitted)
	}
	return Bounded{Shown: shown, Omitted: omitted, Hint: hint}
}

// nextCallWords are the tell-tale words of a refusal that names the next move.
var nextCallWords = []string{
	"args.do", "do:", "やりなおす", "やり直し", "もう一度", "次は", "選ぶ", "呼ぶ", "accept",
}

// NamesNextCall reports whether a refusal text points at the next call.
func NamesNextCall(text string) bool {
	for _, w := range nextCallWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// SuggestCall renders the canonical call shape: { tool: "x", args: { do: "y" } }.
func SuggestCall(tool, verb string) string {
	if verb == "" {
		return fmt.Sprintf("{ tool: %q }", tool)
	}
	return fmt.Sprintf("{ tool: %q, args: { do: %q } }", tool, verb)
}

// WithNextCall appends the next-call line when a refusal lacks it. Existing text is never dropped.
func WithNextCall(text, tool, verb string) string {
	if NamesNextCall(text) {
		return text
	}
	return text + "\n次は: " + SuggestCall(tool, verb) + " でもう一度(直したうえで)"
}

// WaitCost is linear in the number of peeks; each peek re-reads the whole context.
func WaitCost(peeks, costPerPeek int) int { return peeks * costPerPeek }

// HowToWait returns "peek" for short waits and "entrust" for long ones.
// An entrusted wait costs nothing and starts nothing new (loka-pace).
func HowToWait(ms int) (mode, reason string) {
	if ms <= PeekMaxMS {
		return "peek", fmt.Sprintf("短い待ち(%d秒)。run_flow の wait で、その場で", ms/1000)
	}
	return "entrust", fmt.Sprintf("長い待ち(%d秒)。watch に預けて、離れる。待っているあいだは、新しいことを始めない", ms/1000)
}

// Stage is one of Wallas's four stages (1926).
type Stage string

const (
	Preparation  Stage = "preparation"
	Incubation   Stage = "incubation"
	Illumination Stage = "illumination"
	Verification Stage = "verification"
)

// Problem carries a stage and the number of stalled attempts on it.
type Problem struct {
	Stage    Stage
	Attempts int
}

// Advice is what to do next; empty while the way is clear.
type Advice struct {
	Stage    Stage
	Attempts int
	Advice   string
}

// Incubate advances a problem. progressed=true resets the count (a real step was made);
// past MaxAttempts stalled attempts, it prescribes stepping aside (rest, or something
// entirely different — a walk).
func Incubate(p Problem, progressed bool) Advice {
	next := p.Attempts
	if progressed {
		next = 0
	} else {
		next++
	}
	switch p.Stage {
	case Preparation:
		if next > MaxAttempts {
			return Advice{Stage: Incubation, Advice: "置く。休むか、まったく別のことをする(散歩でも)。浮かんだら、検算してから戻る"}
		}
		return Advice{Stage: Preparation, Attempts: next}
	case Incubation:
		return Advice{Stage: Illumination, Advice: "浮かんだものを、まず書き取る。検算は、その次"}
	case Illumination:
		return Advice{Stage: Verification, Advice: "検算する。証拠と、確かめたことを、机に置く"}
	case Verification:
		return Advice{Stage: Preparation, Advice: "確かめたものを、書庫へ。次の問いへ"}
	default:
		return Advice{Stage: p.Stage, Attempts: next}
	}
}
