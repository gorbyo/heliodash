package app

import (
	"testing"
	"time"

	"github.com/gorbyo/heliodash/internal/outages"
)

func TestOutageWindow(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	o := outages.Combine(now, time.UTC, []outages.SourceStatus{{Name: "q"}}, []*outages.Result{{Events: []outages.Event{
		{Start: now.Add(-time.Hour), End: now.Add(-30 * time.Minute), Kind: outages.KindPlanned},
		{Start: now.Add(6 * time.Hour), End: now.Add(10 * time.Hour), Kind: outages.KindPossible},
		{Start: now.Add(7 * time.Hour), End: now.Add(9 * time.Hour), Kind: outages.KindPlanned},
	}}})
	w, next, ok := outageWindow(o, now)
	if !ok || !w.end.Equal(now.Add(7*time.Hour)) || !w.start.Equal(now.Add(7*time.Hour-outageLead)) || !next.End.Equal(now.Add(9*time.Hour)) {
		t.Fatalf("window %v–%v next %+v %v", w.start, w.end, next, ok)
	}
	// 918 Ah from 80% to 95% at 50 A: 137.7 Ah, 2.75 h × 1.15 = 3.17 h
	// before 15:45, so 12:34:59, a minute earlier as whole minutes.
	got := plannedStart(w, outageMargin, 80, 95, 50, 918)
	if want := time.Date(2026, 12, 21, 12, 34, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("planned %s, want %s", got, want)
	}
	if _, _, ok := outageWindow(o, now.Add(10*time.Hour)); ok {
		t.Error("a window after the last outage")
	}
}
