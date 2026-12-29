package rental

import "sort"

// DerivedPiece is a piece as it stands after the whole log has been replayed:
// its latest details and whether it has been retired.
type DerivedPiece struct {
	Piece
	Retired bool `json:"retired"`
}

// DerivedBooking is a booking after replay: its latest details, whether it was
// cancelled, and the return that closed it if any.
type DerivedBooking struct {
	Booking
	Cancelled bool    `json:"cancelled"`
	Return    *Return `json:"return,omitempty"`
}

// State is the current picture: pieces and bookings, in first-seen order. It is
// rebuilt from the log every time; nothing here is a stored running total.
type State struct {
	Pieces   []DerivedPiece   `json:"pieces"`
	Bookings []DerivedBooking `json:"bookings"`
}

// Derive replays the append-only log into the current state. Replaying by
// sequence means a correction recorded late reaches the same final state as one
// recorded in order: the last entry that addresses an id wins, wherever it sits.
func (l *Ledger) Derive() *State {
	pieces := map[string]*DerivedPiece{}
	pieceOrder := []string{}
	bookings := map[string]*DerivedBooking{}
	bookingOrder := []string{}

	for _, e := range l.Entries {
		switch e.Type {
		case EntryPiece:
			k := e.Piece.Key()
			dp, ok := pieces[k]
			if !ok {
				dp = &DerivedPiece{}
				pieces[k] = dp
				pieceOrder = append(pieceOrder, k)
			}
			dp.Piece = *e.Piece
			dp.Retired = false // re-adding a retired piece brings it back
		case EntryRetire:
			if dp, ok := pieces[NormKey(e.PieceID)]; ok {
				dp.Retired = true
			}
		case EntryBooking:
			id := e.Booking.ID
			db, ok := bookings[id]
			if !ok {
				db = &DerivedBooking{}
				bookings[id] = db
				bookingOrder = append(bookingOrder, id)
			}
			db.Booking = *e.Booking
		case EntryCancel:
			if db, ok := bookings[e.Cancel]; ok {
				db.Cancelled = true
			}
		case EntryReturn:
			if db, ok := bookings[e.Return.BookingID]; ok {
				r := *e.Return
				db.Return = &r
			}
		}
	}

	st := &State{Pieces: []DerivedPiece{}, Bookings: []DerivedBooking{}}
	for _, k := range pieceOrder {
		st.Pieces = append(st.Pieces, *pieces[k])
	}
	for _, id := range bookingOrder {
		st.Bookings = append(st.Bookings, *bookings[id])
	}
	return st
}

// Booking status, as of a day.
const (
	StatusActive    = "active"
	StatusOverdue   = "overdue"
	StatusReturned  = "returned"
	StatusCancelled = "cancelled"
)

// Status is where a booking stands as of a day: cancelled and returned are
// settled states; a booking still out whose return-due date has passed is
// overdue; anything else is active (current or upcoming).
func (b DerivedBooking) Status(asOf Date) string {
	switch {
	case b.Cancelled:
		return StatusCancelled
	case b.Return != nil:
		return StatusReturned
	case b.ReturnDue.Before(asOf):
		return StatusOverdue
	default:
		return StatusActive
	}
}

// PieceByKey finds a piece by its normalised identity. The second result is
// false when no such piece is in the register — a caller must not read a false
// here as "free".
func (s *State) PieceByKey(id string) (DerivedPiece, bool) {
	k := NormKey(id)
	for _, p := range s.Pieces {
		if p.Key() == k {
			return p, true
		}
	}
	return DerivedPiece{}, false
}

// BookingsForPiece returns every booking of a piece, newest out-date last.
func (s *State) BookingsForPiece(id string) []DerivedBooking {
	k := NormKey(id)
	var out []DerivedBooking
	for _, b := range s.Bookings {
		if b.PieceKey() == k {
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].OutDate.Before(out[j].OutDate) })
	return out
}

// DepositCustody is the total deposit money held right now across every booking
// that is out and not yet settled, with the per-booking breakdown. It is summed
// over the booking snapshots, so it is exact in minor units and does not drift.
type DepositCustody struct {
	Currency   string        `json:"currency"`
	TotalMinor Money         `json:"totalMinor"`
	Lines      []CustodyLine `json:"lines"`
}

// CustodyLine is one held deposit.
type CustodyLine struct {
	BookingID string `json:"bookingId"`
	PieceID   string `json:"pieceId"`
	Customer  string `json:"customer"`
	Minor     Money  `json:"minor"`
	Currency  string `json:"currency"`
}

// Custody totals deposits still held. A booking's deposit is held from the day
// it is made until the piece is returned (and settled) or the booking is
// cancelled. Because each line carries its own currency snapshot, a total is
// only summed within a single currency; a mixed register reports the currency
// of the first held line and leaves lines in another currency out of the sum,
// flagged on the line.
func (s *State) Custody(settingsCurrency string) DepositCustody {
	out := DepositCustody{Currency: settingsCurrency, Lines: []CustodyLine{}}
	for _, b := range s.Bookings {
		if b.Cancelled || b.Return != nil || b.DepositMinor == 0 {
			continue
		}
		cur := b.Currency
		if cur == "" {
			cur = settingsCurrency
		}
		out.Lines = append(out.Lines, CustodyLine{
			BookingID: b.ID, PieceID: b.PieceID, Customer: b.Customer,
			Minor: b.DepositMinor, Currency: cur,
		})
		if out.TotalMinor == 0 && out.Currency == "" {
			out.Currency = cur
		}
		if cur == out.Currency || out.Currency == "" {
			out.Currency = cur
			out.TotalMinor += b.DepositMinor
		}
	}
	return out
}
