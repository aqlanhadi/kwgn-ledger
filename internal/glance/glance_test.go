package glance

import (
	"testing"

	"github.com/aqlanhadi/kwgn-ledger/internal/bills"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
)

// series builds a day-by-day series from First with the given values.
func series(first string, sen ...int64) Series { return Series{First: first, Sen: sen} }

// steady: a pay of n days starting on start, from `pre` the morning of payday: the salary lands on day 0, then the
// money falls by `fall` a day.
func steady(pre, salary, fall int64, n int) []int64 {
	out := make([]int64, n)
	v := pre + salary
	for i := range out {
		out[i] = v
		v -= fall
	}
	return out
}

func TestBuild(t *testing.T) {
	// Two finished pays of 10 days and a running one, four days in.
	var sen []int64
	sen = append(sen, 0)                               // 2026-01-31: the morning of the first payday
	sen = append(sen, steady(0, 5000, 400, 10)...)     // 2026-02-01 … 02-10: 5000 … 1400, never below zero
	sen = append(sen, steady(1400, 5000, 1000, 10)...) // 2026-02-11 … 02-20: 6400 … -2600; below zero on day 7 (−600)
	sen = append(sen, 7000, 2000, -100, -500)          // 2026-02-21 … 02-24: below zero on day 2
	s := series("2026-01-31", sen...)
	s.Cash, s.Owed = 300, 800
	cs := []*cycles.Cycle{
		{Start: "2026-02-01", End: "2026-02-11", Days: 10},
		{Start: "2026-02-11", End: "2026-02-21", Days: 10},
		{Start: "2026-02-21", Days: 4, Open: true},
	}
	ahead := &bills.Ahead{To: "2026-03-03", Expected: 900, Due: []bills.Due{
		{Date: "2026-02-25", Amount: 400, Card: true, State: "expected"},
		{Date: "2026-02-28", Amount: 500, State: "expected"},
		{Date: "2026-02-22", Amount: 999, State: "paid"},
	}}
	holds := []Hold{
		{Date: "2026-02-24", Sen: 400}, // the card bill due on the 25th: counted once, as the bill
		{Date: "2026-02-24", Sen: 250},
	}
	g := Build(s, cs, ahead, holds, "2026-02-25", "2026-02-24")
	if g == nil {
		t.Fatal("nil")
	}
	if g.Day != 3 || g.Now != -500 || g.Floor != -2600 || g.Cash != 300 || g.Owed != 800 {
		t.Errorf("now: %+v", g)
	}
	if g.Holds != 250 || g.HoldsN != 1 || g.Bills != 900 || g.BillsN != 2 {
		t.Errorf("holds %d (%d), bills %d (%d)", g.Holds, g.HoldsN, g.Bills, g.BillsN)
	}
	// Room: −500 − 250 − 900 + 2600 = 950, over the 6 days from the 25th to the 2nd.
	if g.DaysLeft != 6 || g.Room != 950 || g.PerDay != 158 {
		t.Errorf("allowance: %d days, room %d, %d a day", g.DaysLeft, g.Room, g.PerDay)
	}
	if g.AtAllowance != -2598 {
		t.Errorf("at allowance %d", g.AtAllowance)
	}
	// Ran out on day 2; the past pays: never (counts 10) and day 7 → lower middle 7.
	if g.RanOut != "2026-02-23" || g.RanOutDay != 2 || g.UsualRanOut != 7 {
		t.Errorf("ran out %s day %d, usually %d", g.RanOut, g.RanOutDay, g.UsualRanOut)
	}
	// Pace from day 3 to the last day: 400 and 1000 a day → lower middle 400; 9 days from the end of day 3 to the
	// morning of the next payday (day 10 of this pay is 03-03).
	if g.UsualPace != 400 || g.DaysToNextPay != 10 || g.AtUsual != -500-400*6 {
		t.Errorf("pace %d, next pay day %d, at usual %d", g.UsualPace, g.DaysToNextPay, g.AtUsual)
	}
	// Day 3 of the past pays: 3800 and 3400 → 3400.
	if len(g.Past) != 2 || g.MiddleNow != 3400 || len(g.This.Sen) != 5 || g.This.Sen[0] != -2600 {
		t.Errorf("then and now: %+v %d %+v", len(g.Past), g.MiddleNow, g.This)
	}
	if g.LastYear != nil {
		t.Errorf("no pay a year back: %+v", g.LastYear)
	}
}

func TestBuildNotYetOut(t *testing.T) {
	var sen []int64
	sen = append(sen, 0)
	sen = append(sen, steady(0, 5000, 400, 10)...) // 02-01 … 02-10
	sen = append(sen, 6000, 5500)                  // 02-11, 02-12: the running pay, still above zero
	s := series("2026-01-31", sen...)
	cs := []*cycles.Cycle{{Start: "2026-02-01", End: "2026-02-11", Days: 10}, {Start: "2026-02-11", Days: 2, Open: true}}
	g := Build(s, cs, &bills.Ahead{To: "2026-03-11"}, nil, "2026-02-12", "2026-02-12")
	// 5500 at 400 a day: below zero after 14 days.
	if g.RanOut != "" || g.WillRunOut != "2026-02-26" {
		t.Errorf("ran out %q, will %q", g.RanOut, g.WillRunOut)
	}
	// Room is the whole 5500 above the 1400 floor… less nothing: (5500 − 1400) / 27 days.
	if g.Floor != 1400 || g.PerDay != (5500-1400)/27 {
		t.Errorf("floor %d, %d a day", g.Floor, g.PerDay)
	}
}

func TestBuildOverspent(t *testing.T) {
	s := series("2026-01-31", 0, 100, -900)
	cs := []*cycles.Cycle{{Start: "2026-02-01", Days: 2, Open: true}}
	g := Build(s, cs, &bills.Ahead{To: "2026-03-01", Expected: 50}, nil, "2026-02-02", "2026-02-02")
	if g.Room != -950 || g.PerDay != 0 {
		t.Errorf("room %d, %d a day", g.Room, g.PerDay)
	}
	if Build(s, cs[:0], nil, nil, "2026-02-02", "2026-02-02") != nil {
		t.Error("no pay: want nil")
	}
}
