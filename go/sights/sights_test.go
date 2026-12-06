package sights

import (
	"strings"
	"testing"
)

func TestBestAtEitherEndShort(t *testing.T) {
	b := BestAtEitherEnd([]string{"1", "2", "3"}, 3, 3, "")
	if len(b.Shown) != 3 || b.Omitted != 0 || b.Hint != "" {
		t.Fatalf("short list should pass through, got %+v", b)
	}
}

func TestBestAtEitherEndLong(t *testing.T) {
	b := BestAtEitherEnd([]string{"1", "2", "3", "4", "5", "6", "7", "8"}, 2, 2, "")
	want := []string{"1", "2", "7", "8"}
	if strings.Join(b.Shown, ",") != strings.Join(want, ",") || b.Omitted != 4 || b.Hint == "" {
		t.Fatalf("got %+v", b)
	}
	if !strings.Contains(b.Hint, "4") {
		t.Fatalf("hint should count the omitted: %q", b.Hint)
	}
}

func TestBestAtEitherEndNextCall(t *testing.T) {
	b := BestAtEitherEnd([]string{"1", "2", "3", "4", "5", "6", "7"}, 3, 3, "watch_take({ since: … }) で続きを")
	if !strings.Contains(b.Hint, "watch_take") {
		t.Fatalf("hint should name the next call: %q", b.Hint)
	}
}

func TestNamesNextCall(t *testing.T) {
	if !NamesNextCall("その下書きは無い(期限が切れたか、もう使った)。下書きからやりなおす") {
		t.Fatal("loka's own refusal names the next move")
	}
	if NamesNextCall("だめでした") {
		t.Fatal("bare refusal must not pass")
	}
}

func TestWithNextCall(t *testing.T) {
	fixed := WithNextCall("だめでした", "pomodoro", "get")
	if !strings.HasPrefix(fixed, "だめでした\n") || !strings.Contains(fixed, `{ tool: "pomodoro", args: { do: "get" } }`) {
		t.Fatalf("append next call, keep original: %q", fixed)
	}
	if got := WithNextCall("下書きからやりなおす", "task", ""); got != "下書きからやりなおす" {
		t.Fatalf("existing next-call text must not be touched: %q", got)
	}
}

func TestWaitCost(t *testing.T) {
	if WaitCost(0, 3) != 0 || WaitCost(5, 2) != 10 {
		t.Fatal("wait cost is linear in peeks")
	}
}

func TestHowToWait(t *testing.T) {
	if m, _ := HowToWait(30_000); m != "peek" {
		t.Fatal("short wait peeks")
	}
	if m, _ := HowToWait(PeekMaxMS); m != "peek" {
		t.Fatal("150s is still a peek")
	}
	if m, r := HowToWait(PeekMaxMS + 1); m != "entrust" || !strings.Contains(r, "新しいことを始めない") {
		t.Fatal("long waits are entrusted, and nothing new starts while waiting")
	}
}

func TestIncubateGrindingThenAside(t *testing.T) {
	p := Problem{Stage: Preparation}
	for i := 0; i < MaxAttempts; i++ {
		a := Incubate(p, false)
		p = Problem{Stage: a.Stage, Attempts: a.Attempts}
		if p.Stage != Preparation {
			t.Fatalf("still preparing within MaxAttempts, got %v", p)
		}
	}
	a := Incubate(p, false)
	if a.Stage != Incubation || !strings.Contains(a.Advice, "別のこと") {
		t.Fatalf("past MaxAttempts, step aside: %+v", a)
	}
}

func TestIncubateProgressResets(t *testing.T) {
	a := Incubate(Problem{Stage: Preparation, Attempts: 2}, true)
	if a.Attempts != 0 || a.Stage != Preparation {
		t.Fatalf("progress resets the count: %+v", a)
	}
}

func TestIncubateCycle(t *testing.T) {
	if a := Incubate(Problem{Stage: Incubation}, false); a.Stage != Illumination {
		t.Fatal("incubation -> illumination")
	}
	if a := Incubate(Problem{Stage: Illumination}, false); a.Stage != Verification {
		t.Fatal("illumination -> verification")
	}
	if a := Incubate(Problem{Stage: Verification}, false); a.Stage != Preparation {
		t.Fatal("verification -> back to the desk")
	}
}
