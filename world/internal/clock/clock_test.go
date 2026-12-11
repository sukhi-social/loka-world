package clock

import (
	"testing"
	"time"
)

func TestHumanize(t *testing.T) {
	cases := map[time.Duration]string{
		45 * time.Second:              "1分未満",
		5 * time.Minute:               "5分",
		90 * time.Minute:              "1時間と30分",
		2 * time.Hour:                 "2時間",
		77 * time.Hour:                "3日と5時間",
		48*time.Hour + 20*time.Minute: "2日",
		-3 * time.Hour:                "3時間",
	}
	for d, want := range cases {
		if got := Humanize(d); got != want {
			t.Errorf("Humanize(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDescribe(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Seoul")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-12-11 08:35 UTC は、ソウルの 17:35(金)。
	n := Describe(time.Date(2026, 12, 11, 8, 35, 0, 0, time.UTC), loc)
	if n.Local != "2026-12-11 17:35" || n.Weekday != "金" || n.PartOfDay != "夕方" || n.TimeZone != "Asia/Seoul" {
		t.Fatalf("got %+v", n)
	}
}
