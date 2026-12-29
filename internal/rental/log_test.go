package rental

import (
	"encoding/json"
	"testing"
)

func TestChainVerifies(t *testing.T) {
	l := New()
	l.Append(piece("S-1"))
	l.Append(booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	l.Append(Entry{Type: EntryReturn, Return: &Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-12"), Condition: CondGood}})
	if iv := l.Verify(); !iv.OK {
		t.Fatalf("a well-formed chain did not verify: %s", iv.Message)
	}
}

// Tamper-evidence, proven: mutate a serialised entry, reload, and the verify
// must name the entry where the chain breaks.
func TestMutationDetected(t *testing.T) {
	l := New()
	l.Append(piece("S-1"))
	l.Append(booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	raw, _ := json.Marshal(l)

	var reloaded Ledger
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	// Alter the deposit on the first booking entry's payload after the fact.
	reloaded.Entries[1].Booking.DepositMinor = 999999
	iv := reloaded.Verify()
	if iv.OK {
		t.Fatal("an altered entry verified as intact")
	}
	if iv.BrokenAt != 2 {
		t.Fatalf("break reported at entry %d, want 2", iv.BrokenAt)
	}
}

// Removing an entry from the middle is caught too.
func TestRemovalDetected(t *testing.T) {
	l := New()
	l.Append(piece("S-1"))
	l.Append(piece("S-2"))
	l.Append(piece("S-3"))
	l.Entries = append(l.Entries[:1], l.Entries[2:]...) // drop entry 2
	if l.Verify().OK {
		t.Fatal("a chain with a removed entry verified as intact")
	}
}

// Replay order (trap 16): a correction recorded late, with an unrelated entry
// in between, must give the same final state as one recorded straight after.
func TestReplayOrderStable(t *testing.T) {
	// A: book, correct the booking's dates immediately.
	a := New()
	a.Append(piece("S-1"))
	a.Append(booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	a.Append(booking("B1", "S-1", "2026-03-10", "2026-03-12", 2)) // correction, same id

	// B: book, an unrelated booking, then the same correction later.
	b := New()
	b.Append(piece("S-1"))
	b.Append(piece("S-2"))
	b.Append(booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	b.Append(booking("B2", "S-2", "2026-02-20", "2026-02-22", 2))
	b.Append(booking("B1", "S-1", "2026-03-10", "2026-03-12", 2)) // correction recorded late

	ab := a.Derive().BookingsForPiece("S-1")
	bb := b.Derive().BookingsForPiece("S-1")
	if len(ab) != 1 || len(bb) != 1 {
		t.Fatalf("expected one B1 booking each, got %d and %d", len(ab), len(bb))
	}
	if !ab[0].OutDate.Equal(bb[0].OutDate) || !ab[0].OutDate.Equal(MustParseDate("2026-03-10")) {
		t.Fatalf("correction did not converge: %s vs %s", ab[0].OutDate, bb[0].OutDate)
	}
}

// Snapshot (trap 15): a booking's cleaning turnaround lives on the booking.
// Changing the shop default later does not change how long a past booking
// blocked its piece.
func TestCleaningSnapshot(t *testing.T) {
	l := New()
	l.Settings.DefaultCleaningDays = 2
	l.Append(piece("S-1"))
	l.Append(booking("B1", "S-1", "2026-02-10", "2026-02-12", 2)) // snapshot 2 days
	// Shop later changes default to 10.
	l.Settings.DefaultCleaningDays = 10
	st := l.Derive()
	// The piece must be free on 2026-02-15 (12 + 2 = 14), not blocked to 22.
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-15"), MustParseDate("2026-02-16"), MustParseDate("2026-01-01"), "", -1)
	if !got.Free {
		t.Fatalf("a later default-cleaning change rewrote a past booking's window: %s", got.Message)
	}
}
