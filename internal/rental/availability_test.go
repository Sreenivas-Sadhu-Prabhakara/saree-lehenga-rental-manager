package rental

import "testing"

// helper: build a ledger with a piece and some bookings, return derived state.
func stateWith(t *testing.T, entries ...Entry) *State {
	t.Helper()
	l := New()
	for _, e := range entries {
		if _, err := l.Append(e); err != nil {
			t.Fatalf("append %v: %v", e.Type, err)
		}
	}
	return l.Derive()
}

func piece(id string) Entry {
	return Entry{Type: EntryPiece, Piece: &Piece{ID: id, Name: id, CleaningDays: 2}}
}

func booking(id, pieceID, out, due string, cleaning int) Entry {
	return Entry{Type: EntryBooking, Booking: &Booking{
		ID: id, PieceID: pieceID, Customer: "Cust " + id,
		OutDate: MustParseDate(out), ReturnDue: MustParseDate(due),
		CleaningDays: cleaning, Currency: "INR",
	}}
}

// The whole point of the tool: an existing booking must be seen as a clash so
// the piece is not promised twice. These cases isolate the EXISTING booking's
// own cleaning buffer, so the proposed booking carries no cleaning of its own
// (0); TestProposedCleaningClashesWithLaterBooking covers the other direction.
func TestClashInclusiveAndCleaning(t *testing.T) {
	asOf := MustParseDate("2026-01-01")
	st := stateWith(t, piece("S-1"), booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))

	cases := []struct {
		name     string
		from, to string
		free     bool
	}{
		{"well before", "2026-02-01", "2026-02-05", true},
		{"ends day before out", "2026-02-05", "2026-02-09", true},
		{"ends on out day", "2026-02-05", "2026-02-10", false}, // inclusive overlap
		{"inside", "2026-02-11", "2026-02-11", false},
		{"starts on due day", "2026-02-12", "2026-02-15", false},
		{"inside cleaning window", "2026-02-13", "2026-02-14", false},       // due 12 + 2 clean = 14
		{"first day free after cleaning", "2026-02-15", "2026-02-16", true}, // 15 is clear
		{"well after", "2026-03-01", "2026-03-05", true},
	}
	for _, c := range cases {
		got := st.CheckAvailability("S-1", MustParseDate(c.from), MustParseDate(c.to), asOf, "", 0)
		if got.Free != c.free {
			t.Errorf("%s: free=%v want %v (%s)", c.name, got.Free, c.free, got.Message)
		}
	}
}

// A booking's OWN cleaning turnaround must be checked against a LATER booking:
// a near-term booking whose cleaning window runs into an already-recorded future
// booking's out date is NOT free, whichever order the two were entered. Without
// this the piece is promised twice and one customer gets it unclean or not at
// all.
func TestProposedCleaningClashesWithLaterBooking(t *testing.T) {
	asOf := MustParseDate("2026-01-15")
	// A future booking E (out 02-07) is already recorded. Piece cleaning = 2.
	st := stateWith(t, piece("S-1"), booking("E", "S-1", "2026-02-07", "2026-02-10", 2))

	// Proposed P: out 02-01, due 02-05, cleaning 2 -> piece not clean until 02-07,
	// the very day E goes out. Its rental days (01..05) do not overlap E at all.
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-01"), MustParseDate("2026-02-05"), asOf, "", 2)
	if got.Free {
		t.Fatalf("proposed cleaning window collides with booking E's out date, but reported free: %s", got.Message)
	}
	if len(got.Clashes) == 0 || got.Clashes[0].BookingID != "E" {
		t.Fatalf("expected a clash with E, got %+v", got.Clashes)
	}

	// One more day of gap (due 02-04, cleaning 2 -> clean on 02-06) is free again.
	ok := st.CheckAvailability("S-1", MustParseDate("2026-02-01"), MustParseDate("2026-02-04"), asOf, "", 2)
	if !ok.Free {
		t.Fatalf("with a clear cleaning gap the piece should be free: %s", ok.Message)
	}
}

// An unknown piece must never read as free — a false reassurance is the worst
// bug class here.
func TestUnknownPieceNotFree(t *testing.T) {
	st := stateWith(t, piece("S-1"))
	got := st.CheckAvailability("S-99", MustParseDate("2026-02-01"), MustParseDate("2026-02-03"), MustParseDate("2026-01-01"), "", -1)
	if got.Free {
		t.Fatal("an unknown piece reported as free")
	}
	if got.Known {
		t.Fatal("an unknown piece reported as known")
	}
}

// A piece typed two ways is one piece: a booking under "s1" must clash with a
// check for "S-1".
func TestIdentityNormalisation(t *testing.T) {
	asOf := MustParseDate("2026-01-01")
	st := stateWith(t, piece("S-1"),
		Entry{Type: EntryBooking, Booking: &Booking{
			ID: "B1", PieceID: " s 1 ", Customer: "x",
			OutDate: MustParseDate("2026-02-10"), ReturnDue: MustParseDate("2026-02-12"),
			CleaningDays: 0, Currency: "INR"}})
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-11"), MustParseDate("2026-02-11"), asOf, "", -1)
	if got.Free {
		t.Fatal("a look-alike piece id was treated as a different piece, so a clash was missed")
	}
}

// An overdue, not-yet-returned booking keeps blocking the piece: it must not
// silently free up once the due date passes.
func TestOverdueStillBlocks(t *testing.T) {
	st := stateWith(t, piece("S-1"), booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	asOf := MustParseDate("2026-03-01") // long past due, no return recorded
	// Board: must read overdue, not free.
	row := st.Board(asOf)[0]
	if row.Status != PieceOverdue {
		t.Fatalf("overdue piece shows %q, want overdue", row.Status)
	}
	// Checking any later range must clash (open-ended block).
	got := st.CheckAvailability("S-1", MustParseDate("2026-03-10"), MustParseDate("2026-03-12"), asOf, "", -1)
	if got.Free {
		t.Fatal("an overdue piece was offered as free for a future date")
	}
	if len(got.Clashes) == 0 || !got.Clashes[0].Overdue {
		t.Fatal("the clash was not flagged as overdue")
	}
}

// A returned booking frees the piece after its cleaning window, and the board
// shows cleaning in between.
func TestReturnThenFree(t *testing.T) {
	st := stateWith(t, piece("S-1"), booking("B1", "S-1", "2026-02-10", "2026-02-12", 2),
		Entry{Type: EntryReturn, Return: &Return{BookingID: "B1", ReturnedOn: MustParseDate("2026-02-11"), Condition: CondGood}})
	// returned on 11th, cleaning through 13th (11+2)
	if s := st.Board(MustParseDate("2026-02-12"))[0].Status; s != PieceCleaning {
		t.Fatalf("status on cleaning day = %q, want cleaning", s)
	}
	if s := st.Board(MustParseDate("2026-02-14"))[0].Status; s != PieceFree {
		t.Fatalf("status after cleaning = %q, want free", s)
	}
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-14"), MustParseDate("2026-02-16"), MustParseDate("2026-02-14"), "", -1)
	if !got.Free {
		t.Fatalf("piece not free after early return + cleaning: %s", got.Message)
	}
}

// A cancelled booking does not block.
func TestCancelFreesPiece(t *testing.T) {
	st := stateWith(t, piece("S-1"), booking("B1", "S-1", "2026-02-10", "2026-02-12", 2),
		Entry{Type: EntryCancel, Cancel: "B1"})
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-10"), MustParseDate("2026-02-12"), MustParseDate("2026-01-01"), "", -1)
	if !got.Free {
		t.Fatal("a cancelled booking still blocked the piece")
	}
}

// Editing a booking must not clash with itself.
func TestIgnoreSelf(t *testing.T) {
	st := stateWith(t, piece("S-1"), booking("B1", "S-1", "2026-02-10", "2026-02-12", 2))
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-10"), MustParseDate("2026-02-12"), MustParseDate("2026-01-01"), "B1", -1)
	if !got.Free {
		t.Fatal("a booking clashed with itself when it should have been ignored")
	}
}

// A retired piece is not free.
func TestRetiredNotFree(t *testing.T) {
	st := stateWith(t, piece("S-1"), Entry{Type: EntryRetire, PieceID: "S-1"})
	got := st.CheckAvailability("S-1", MustParseDate("2026-02-10"), MustParseDate("2026-02-12"), MustParseDate("2026-01-01"), "", -1)
	if got.Free {
		t.Fatal("a retired piece reported free")
	}
	if !got.Retired {
		t.Fatal("retired flag not set")
	}
}
