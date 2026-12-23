// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

package ahcounter

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 21, 6, 0, 0, 0, time.UTC)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestCountsFromTheInverterSOC(t *testing.T) {
	c, err := Open(filepath.Join(t.TempDir(), "c.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Step(t0, 100, Reading{Current: 10, CurrentAt: t0}); ok {
		t.Fatal("started without a state of charge")
	}
	st, ok := c.Step(t0, 100, Reading{Current: 10, CurrentAt: t0, SOC: 50, HasSOC: true})
	if !ok || st.Ah != 50 || !st.Approximate {
		t.Fatalf("start: %+v", st)
	}
	// 10 A out for 15 s: 0.041667 Ah.
	at := t0.Add(15 * time.Second)
	st, _ = c.Step(at, 100, Reading{Current: -20, CurrentAt: at})
	if !near(st.Ah, 50-10*15.0/3600) {
		t.Fatalf("after discharge: %v", st.Ah)
	}
	// The same reading again counts nothing.
	st2, _ := c.Step(at.Add(5*time.Second), 100, Reading{Current: -20, CurrentAt: at})
	if st2.Ah != st.Ah {
		t.Fatalf("counted a repeated reading: %v", st2.Ah)
	}
	// 20 A in for 30 s.
	at2 := at.Add(30 * time.Second)
	st, _ = c.Step(at2, 100, Reading{Current: 0, CurrentAt: at2})
	if !near(st.Ah, 50-10*15.0/3600+20*30.0/3600) {
		t.Fatalf("after charge: %v", st.Ah)
	}
}

func TestFullResetsAndClears(t *testing.T) {
	c, _ := Open(filepath.Join(t.TempDir(), "c.yaml"))
	c.Step(t0, 200, Reading{CurrentAt: t0, SOC: 80, HasSOC: true})
	at := t0.Add(15 * time.Second)
	st, _ := c.Step(at, 200, Reading{Current: -5, CurrentAt: at, Full: true})
	if st.Ah != 200 || st.Approximate || st.SOC != 100 {
		t.Fatalf("full: %+v", st)
	}
	// A charge current past full does not count over the capacity.
	at = at.Add(15 * time.Second)
	st, _ = c.Step(at, 200, Reading{Current: -50, CurrentAt: at})
	if st.Ah != 200 {
		t.Fatalf("over full: %v", st.Ah)
	}
}

func TestGapMakesItApproximate(t *testing.T) {
	c, _ := Open(filepath.Join(t.TempDir(), "c.yaml"))
	c.Step(t0, 100, Reading{CurrentAt: t0, Full: true})
	at := t0.Add(10 * time.Minute)
	st, _ := c.Step(at, 100, Reading{Current: 50, CurrentAt: at})
	if st.Ah != 100 || !st.Approximate {
		t.Fatalf("after a gap: %+v", st)
	}
}

func TestRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.yaml")
	c, _ := Open(path)
	c.Step(t0, 100, Reading{CurrentAt: t0, Full: true})
	at := t0.Add(15 * time.Second)
	c.Step(at, 100, Reading{Current: 36, CurrentAt: at})
	c.Close(at)

	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at = at.Add(15 * time.Second)
	st, ok := c.Step(at, 100, Reading{Current: 36, CurrentAt: at})
	// The 36 A read before the stop held until this reading.
	if !ok || !near(st.Ah, 100-36*15.0/3600) || st.Approximate {
		t.Fatalf("after a clean restart: %+v", st)
	}

	// No Close: the next start finds an unclean stop.
	c, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := c.Step(at, 100, Reading{CurrentAt: at})
	if !before.Approximate {
		t.Fatalf("after an unclean stop: %+v", before)
	}

	// A new capacity keeps the state of charge.
	st, _ = c.Step(at, 200, Reading{CurrentAt: at})
	if !near(st.SOC, before.SOC) || !near(st.Ah, 2*before.Ah) {
		t.Fatalf("after a new capacity: %+v", st)
	}
}

func TestSavedCountBeforeTheFirstStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.yaml")
	c, _ := Open(path)
	if _, ok := c.Saved(200); ok {
		t.Fatal("a count before the first start")
	}
	c.Step(t0, 200, Reading{CurrentAt: t0, SOC: 70, HasSOC: true, Full: true})
	c.Close(t0)

	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := c.Saved(200)
	if !ok || st.Ah != 200 || st.SOC != 100 || st.Approximate || !st.UpdatedAt.Equal(t0) {
		t.Fatalf("saved: %+v %v", st, ok)
	}
	// A capacity changed meanwhile keeps the state of charge.
	if st, _ := c.Saved(100); st.Ah != 100 || st.SOC != 100 || !st.Approximate {
		t.Fatalf("against another capacity: %+v", st)
	}
}
