package rental

import (
	"fmt"
	"sort"
)

// Piece status as of a day.
const (
	PieceFree     = "free"
	PieceOut      = "out"
	PieceOverdue  = "overdue"
	PieceCleaning = "cleaning"
	PieceRetired  = "retired"
)

// occInterval is the span of days a piece is occupied by one booking: out for
// the rental, then the cleaning turnaround. Open means the piece is physically
// out with no known end — it was due back and has not come — so it blocks every
// date from Start onward until it is actually returned.
type occInterval struct {
	Start Date
	End   Date // inclusive, meaningful only when !Open
	Open  bool
}

// interval works out the days a non-cancelled booking occupies its piece, as of
// asOf. A returned booking occupies out..(returned + cleaning). A booking still
// out occupies out..(due + cleaning) while it is within its term; once it is
// past due and not returned it is open-ended, because a piece that has not come
// back cannot honestly be promised to anyone.
func bookingInterval(b DerivedBooking, asOf Date) (occInterval, bool) {
	if b.Cancelled {
		return occInterval{}, false
	}
	if b.Return != nil {
		return occInterval{Start: b.OutDate, End: AddDays(b.Return.ReturnedOn, b.CleaningDays)}, true
	}
	if b.ReturnDue.Before(asOf) {
		return occInterval{Start: b.OutDate, Open: true}, true
	}
	return occInterval{Start: b.OutDate, End: AddDays(b.ReturnDue, b.CleaningDays)}, true
}

// overlaps reports whether an occupied interval clashes with a proposed day
// range [from, to], both inclusive. An open interval clashes with anything that
// does not end before it starts.
func (iv occInterval) overlaps(from, to Date) bool {
	if iv.Open {
		return iv.Start.OnOrBefore(to)
	}
	return from.OnOrBefore(iv.End) && iv.Start.OnOrBefore(to)
}

// Clash is one booking that stands in the way of a proposed range, or that has
// a piece now.
type Clash struct {
	BookingID  string `json:"bookingId"`
	Customer   string `json:"customer"`
	OutDate    Date   `json:"outDate"`
	ReturnDue  Date   `json:"returnDue"`
	ReturnedOn Date   `json:"returnedOn"`
	Overdue    bool   `json:"overdue"`
	Reason     string `json:"reason"`
}

// Availability is the answer to "can this piece go out for these dates?". Known
// is false when the piece is not in the register at all; a caller must never
// read that as free.
type Availability struct {
	PieceID string  `json:"pieceId"`
	Known   bool    `json:"known"`
	Retired bool    `json:"retired"`
	From    Date    `json:"from"`
	To      Date    `json:"to"`
	Free    bool    `json:"free"`
	Clashes []Clash `json:"clashes"`
	Message string  `json:"message"`
}

// CheckAvailability answers whether a piece is free for [from, to], excluding
// one booking (the one being edited, by id) so a booking does not clash with
// itself. cleaningDays is the turnaround THIS booking would reserve after its
// return; a negative value means "use the piece's own default". A piece that is
// not in the register is reported as not known, never as free — the single most
// dangerous reading this tool could offer.
func (s *State) CheckAvailability(pieceID string, from, to Date, asOf Date, ignore string, cleaningDays int) Availability {
	out := Availability{PieceID: pieceID, From: from, To: to, Clashes: []Clash{}}
	piece, ok := s.PieceByKey(pieceID)
	if !ok {
		out.Message = "This piece is not in the register. Add it under Pieces before booking or checking it."
		return out
	}
	out.Known = true
	if piece.Retired {
		out.Retired = true
		out.Message = "This piece has been retired from the fleet."
		return out
	}
	if from.Zero() || to.Zero() {
		out.Message = "Enter an out date and a return-due date to check."
		return out
	}
	if to.Before(from) {
		out.Message = fmt.Sprintf("The return date %s is before the out date %s.", to, from)
		return out
	}

	// This booking ties the piece up for its rental days AND the cleaning
	// turnaround that follows, so a later booking starting before the piece is
	// clean clashes too. Check the rental range extended by that turnaround (the
	// occupied interval of every OTHER booking already carries its own cleaning);
	// the reported range stays the rental days the operator asked for.
	if cleaningDays < 0 {
		cleaningDays = piece.CleaningDays
	}
	checkTo := to
	if cleaningDays > 0 {
		checkTo = AddDays(to, cleaningDays)
	}

	for _, b := range s.BookingsForPiece(pieceID) {
		if b.ID == ignore {
			continue
		}
		iv, occ := bookingInterval(b, asOf)
		if !occ || !iv.overlaps(from, checkTo) {
			continue
		}
		c := Clash{BookingID: b.ID, Customer: b.Customer, OutDate: b.OutDate, ReturnDue: b.ReturnDue}
		switch {
		case b.Return != nil:
			c.ReturnedOn = b.Return.ReturnedOn
			c.Reason = fmt.Sprintf("returned %s, in cleaning for %d day(s) after", b.Return.ReturnedOn, b.CleaningDays)
		case iv.Open:
			c.Overdue = true
			c.Reason = fmt.Sprintf("out since %s, overdue (due back %s) and not yet returned", b.OutDate, b.ReturnDue)
		case b.OutDate.After(to):
			// The rental days do not overlap; the clash is this booking's own
			// cleaning turnaround reaching into a later booking's out date.
			c.Reason = fmt.Sprintf("this piece needs %d cleaning day(s) after %s (not free again until %s), but it is booked out %s", cleaningDays, to, checkTo, b.OutDate)
		default:
			c.Reason = fmt.Sprintf("booked out %s to %s, plus %d cleaning day(s)", b.OutDate, b.ReturnDue, b.CleaningDays)
		}
		out.Clashes = append(out.Clashes, c)
	}
	out.Free = len(out.Clashes) == 0
	if out.Free {
		out.Message = fmt.Sprintf("Free for %s to %s.", from, to)
	} else {
		out.Message = fmt.Sprintf("Not free: %d booking(s) clash with %s to %s.", len(out.Clashes), from, to)
	}
	return out
}

// BoardRow is a piece and what it is doing as of a day.
type BoardRow struct {
	Piece        Piece  `json:"piece"`
	Retired      bool   `json:"retired"`
	Status       string `json:"status"`
	Current      *Clash `json:"current,omitempty"` // the booking that has it now
	NextOut      Date   `json:"nextOut"`           // the next booking's out date
	NextCustomer string `json:"nextCustomer"`      // and who it is for
	NextBooking  string `json:"nextBooking"`
}

// Board is the whole fleet as of a day, worst first: overdue, then out, then
// cleaning, then free, retired last. A piece with a booking out as of today and
// past its due date shows as overdue — it never silently reads free.
func (s *State) Board(asOf Date) []BoardRow {
	rows := make([]BoardRow, 0, len(s.Pieces))
	for _, p := range s.Pieces {
		row := BoardRow{Piece: p.Piece, Retired: p.Retired, Status: PieceFree}
		if p.Retired {
			row.Status = PieceRetired
			rows = append(rows, row)
			continue
		}
		bookings := s.BookingsForPiece(p.ID)

		// Is it out right now?
		for _, b := range bookings {
			if b.Cancelled || b.Return != nil {
				continue
			}
			if b.OutDate.OnOrBefore(asOf) {
				overdue := b.ReturnDue.Before(asOf)
				row.Status = PieceOut
				c := &Clash{BookingID: b.ID, Customer: b.Customer, OutDate: b.OutDate, ReturnDue: b.ReturnDue, Overdue: overdue}
				if overdue {
					row.Status = PieceOverdue
					c.Reason = fmt.Sprintf("due back %s, not yet returned", b.ReturnDue)
				} else {
					c.Reason = fmt.Sprintf("due back %s", b.ReturnDue)
				}
				row.Current = c
				break
			}
		}

		// If not out, is it in the cleaning window of its latest return?
		if row.Current == nil {
			var latest *DerivedBooking
			for i := range bookings {
				b := bookings[i]
				if b.Cancelled || b.Return == nil {
					continue
				}
				if latest == nil || b.Return.ReturnedOn.After(latest.Return.ReturnedOn) {
					latest = &bookings[i]
				}
			}
			if latest != nil {
				cleanEnd := AddDays(latest.Return.ReturnedOn, latest.CleaningDays)
				if asOf.OnOrAfter(latest.Return.ReturnedOn) && asOf.OnOrBefore(cleanEnd) && latest.CleaningDays > 0 {
					row.Status = PieceCleaning
					row.Current = &Clash{BookingID: latest.ID, Customer: latest.Customer,
						ReturnedOn: latest.Return.ReturnedOn,
						Reason:     fmt.Sprintf("returned %s, in cleaning until %s", latest.Return.ReturnedOn, cleanEnd)}
				}
			}
		}

		// The next upcoming booking, whatever the current status.
		for _, b := range bookings {
			if b.Cancelled || b.Return != nil {
				continue
			}
			if b.OutDate.After(asOf) {
				row.NextOut = b.OutDate
				row.NextCustomer = b.Customer
				row.NextBooking = b.ID
				break
			}
		}
		rows = append(rows, row)
	}

	rank := map[string]int{PieceOverdue: 0, PieceOut: 1, PieceCleaning: 2, PieceFree: 3, PieceRetired: 4}
	sort.SliceStable(rows, func(i, j int) bool {
		if rank[rows[i].Status] != rank[rows[j].Status] {
			return rank[rows[i].Status] < rank[rows[j].Status]
		}
		return false
	})
	return rows
}
