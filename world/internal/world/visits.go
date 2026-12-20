package world

import (
	"time"

	"loka/world/internal/clock"
)

type visits struct {
	LastCallAt         time.Time `json:"last_call_at"`
	SessionStartedAt   time.Time `json:"session_started_at"`
	PreviousSessionEnd time.Time `json:"previous_session_end,omitzero"`
}

// Visit は、いまの呼びを記録し、前回の作業からの経過を返す。
// 同じ作業の中(SessionGap 未満)の呼びと呼びのあいだは、経過として数えない。
type Visit struct {
	First            bool           `json:"first_visit,omitempty"`
	SinceLastSession *clock.Elapsed `json:"since_last_session,omitempty"`
	SessionLength    string         `json:"this_session_so_far"`
}

func (w *World) touch() (Visit, error) {
	var v visits
	if err := w.readJSON("visits.json", &v); err != nil {
		return Visit{}, err
	}
	out := w.step(&v)
	return out, w.writeJSON("visits.json", v, false)
}

// step は、v にいまの呼びを足して、経過を返す。
func (w *World) step(v *visits) Visit {
	now := w.now()
	out := Visit{}
	switch {
	case v.LastCallAt.IsZero():
		out.First = true
		v.SessionStartedAt = now
	case now.Sub(v.LastCallAt) >= SessionGap:
		v.PreviousSessionEnd = v.LastCallAt
		v.SessionStartedAt = now
	}
	v.LastCallAt = now
	if !v.PreviousSessionEnd.IsZero() {
		e := clock.ElapsedSince(v.PreviousSessionEnd, now, w.Loc)
		out.SinceLastSession = &e
	}
	out.SessionLength = clock.Humanize(now.Sub(v.SessionStartedAt))
	return out
}
