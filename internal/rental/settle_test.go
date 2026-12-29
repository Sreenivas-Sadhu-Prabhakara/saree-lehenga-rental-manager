package rental

import "testing"

func bk(deposit Money) Booking {
	return Booking{ID: "B1", PieceID: "S-1", Customer: "x",
		OutDate: MustParseDate("2026-02-10"), ReturnDue: MustParseDate("2026-02-12"),
		DepositMinor: deposit, Currency: "INR"}
}

func TestSettleFullRefund(t *testing.T) {
	s := Settle(bk(500000), Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-12"), Condition: CondGood})
	if s.RefundMinor != 500000 || s.ShortfallMinor != 0 {
		t.Fatalf("full refund: refund=%d shortfall=%d", s.RefundMinor, s.ShortfallMinor)
	}
}

func TestSettleDeductions(t *testing.T) {
	s := Settle(bk(500000), Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-14"), Condition: CondDamaged,
		DamageMinor: 120000, LateFeeMinor: 30000})
	if s.DeductionsMinor != 150000 {
		t.Fatalf("deductions = %d, want 150000", s.DeductionsMinor)
	}
	if s.RefundMinor != 350000 {
		t.Fatalf("refund = %d, want 350000", s.RefundMinor)
	}
	if s.DaysLate != 2 {
		t.Fatalf("days late = %d, want 2", s.DaysLate)
	}
}

// Deductions over the deposit: refund is nought (never negative) and the
// shortfall is stated, not hidden.
func TestSettleShortfall(t *testing.T) {
	s := Settle(bk(500000), Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-12"), Condition: CondDamaged,
		DamageMinor: 800000})
	if s.RefundMinor != 0 {
		t.Fatalf("refund should be nought, got %d", s.RefundMinor)
	}
	if s.ShortfallMinor != 300000 {
		t.Fatalf("shortfall = %d, want 300000", s.ShortfallMinor)
	}
}

// Deposit custody is summed exactly in minor units and drops when a piece is
// returned.
func TestCustody(t *testing.T) {
	l := New()
	l.Append(piece("S-1"))
	l.Append(piece("S-2"))
	l.Append(Entry{Type: EntryBooking, Booking: &Booking{ID: "B1", PieceID: "S-1", Customer: "a",
		OutDate: MustParseDate("2026-02-10"), ReturnDue: MustParseDate("2026-02-12"), DepositMinor: 500000, Currency: "INR"}})
	l.Append(Entry{Type: EntryBooking, Booking: &Booking{ID: "B2", PieceID: "S-2", Customer: "b",
		OutDate: MustParseDate("2026-02-11"), ReturnDue: MustParseDate("2026-02-13"), DepositMinor: 250000, Currency: "INR"}})
	c := l.Derive().Custody("INR")
	if c.TotalMinor != 750000 {
		t.Fatalf("held = %d, want 750000", c.TotalMinor)
	}
	// Return B1: its deposit is no longer held.
	l.Append(Entry{Type: EntryReturn, Return: &Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-12"), Condition: CondGood}})
	if got := l.Derive().Custody("INR").TotalMinor; got != 250000 {
		t.Fatalf("held after return = %d, want 250000", got)
	}
}
