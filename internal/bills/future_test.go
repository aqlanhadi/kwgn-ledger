package bills

import "testing"

func TestFutureStopsEachPlanAfterItsLastSlice(t *testing.T) {
	bs := []*Bill{
		{ID: "car", Name: "Car loan", Kind: Loan, Amount: 77700, State: OnTrack, Term: 84, Number: 50, Next: "2026-12-28"},
		{ID: "ezy", Name: "Ezypay", Kind: Instalment, Amount: 8538, State: OnTrack, Term: 12, Number: 6, Next: "2026-10-29"},
		{ID: "rent", Name: "Rent", Kind: Rent, Amount: 170000, State: OnTrack, Next: "2026-12-28"},
		{ID: "gym", Name: "Gym", Kind: Subscription, Amount: 16900, State: Late, Next: "2026-12-01"},
		{ID: "old", Name: "Old plan", Kind: Instalment, Amount: 5000, State: Finished, Term: 6, Number: 6},
		{ID: "gone", Name: "Gone", Kind: Subscription, Amount: 1000, State: Stopped},
	}
	f := FutureOf(bs, "2026-12")
	if len(f.Ends) != 2 || f.Ends[0].Name != "Ezypay" || f.Ends[0].Last != "2027-03" || f.Ends[1].Last != "2029-09" {
		t.Fatalf("ends: %+v", f.Ends)
	}
	// Dec 2026 to three months past Sep 2029.
	if n := len(f.Months); n != 37 || f.Months[0].Month != "2026-12" || f.Months[n-1].Month != "2029-12" {
		t.Fatalf("months: %d, %s … %s", n, f.Months[0].Month, f.Months[n-1].Month)
	}
	at := map[string]FutureMonth{}
	for _, m := range f.Months {
		at[m.Month] = m
	}
	for m, want := range map[string]int64{"2026-12": 77700 + 8538 + 170000 + 16900, "2027-03": 77700 + 8538 + 170000 + 16900,
		"2027-04": 77700 + 170000 + 16900, "2029-09": 77700 + 170000 + 16900, "2029-10": 170000 + 16900} {
		if got := at[m].Total(); got != want {
			t.Errorf("%s: %d, want %d", m, got, want)
		}
	}
	// With nothing ending, a year.
	if f := FutureOf(bs[2:], "2026-12"); len(f.Months) != 12 {
		t.Errorf("no endings: %d months", len(f.Months))
	}
}
