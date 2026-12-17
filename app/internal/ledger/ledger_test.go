package ledger

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestAllocation(t *testing.T) {
	shares, err := Allocate(719, map[string]Cents{"B": 2995, "A": 2995})
	if err != nil || shares["A"] != 360 || shares["B"] != 359 {
		t.Fatal(shares, err)
	}
	for _, weights := range []map[string]Cents{{}, {"A": 0}, {"A": -1}, {"A": math.MaxInt64, "B": 1}} {
		if _, err := Allocate(1, weights); !errors.Is(err, ErrInvalid) {
			t.Fatal(weights)
		}
	}
}

func FuzzConservation(f *testing.F) {
	f.Add(int64(22347), int64(5990), int64(14010))
	f.Add(int64(math.MaxInt64), int64(math.MaxInt64-1), int64(1))
	f.Fuzz(func(t *testing.T, total, x, y int64) {
		if total < 0 || x < 0 || y < 0 || x > math.MaxInt64-y || x+y == 0 {
			t.Skip()
		}
		s, err := Allocate(Cents(total), map[string]Cents{"x": Cents(x), "y": Cents(y)})
		if err != nil || s["x"] < 0 || s["y"] < 0 || s["x"]+s["y"] != Cents(total) {
			t.Fatal(s, err)
		}
	})
}

func TestFeesAndEligibility(t *testing.T) {
	p := Payment{ID: "8812", Items: []Item{{"1", "A", 2995}, {"2", "A", 2995}, {"3", "B", 14010}}, Freight: 2347, Total: 22347}
	fees, err := p.Fees()
	if err != nil || fees["1"] != 360 || fees["2"] != 359 || fees["3"] != 1681 {
		t.Fatal(fees, err)
	}
	p.Total--
	if _, err = p.Fees(); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	now := time.Now()
	delivered := now.Add(-168 * time.Hour)
	if !Eligible(delivered, now, now) || Eligible(delivered.Add(time.Second), now, now) || Eligible(delivered, now.Add(time.Second), now) || Eligible(delivered, time.Time{}, now) {
		t.Fatal("invalid eligibility")
	}
}

func TestRefundWindow(t *testing.T) {
	delivery := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	end := delivery.Add(7 * 24 * time.Hour)
	if !InRefundWindow(delivery, end) || InRefundWindow(delivery, end.Add(time.Nanosecond)) ||
		InRefundWindow(delivery, time.Time{}) || !InRefundWindow(time.Time{}, delivery) {
		t.Fatal("unexpected refund deadline")
	}
}

func TestExactCommission(t *testing.T) {
	rate, err := ParseCommissionPercent("12.5")
	if err != nil {
		t.Fatal(err)
	}
	amount, err := rate.round(1004)
	if err != nil || amount != 126 {
		t.Fatalf("half-cent: %d, %v", amount, err)
	}
	full, err := ParseCommissionPercent("100")
	if err != nil {
		t.Fatal(err)
	}
	amount, err = full.round(math.MaxInt64)
	if err != nil || amount != math.MaxInt64 {
		t.Fatalf("largest amount: %d, %v", amount, err)
	}
	for _, invalid := range []string{"-1", "100.01", "12/3", `"12"`, "true", "1.2abc"} {
		if _, err := ParseCommissionPercent(invalid); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted invalid percentage %q", invalid)
		}
	}
}
