package rental

import (
	"fmt"
	"strings"
	"unicode"
)

// EntryVersion tags the canonical form every entry is hashed under. It is part
// of the hashed content, so adding a field to a struct below in a later build
// does NOT make an old chain verify as broken: old entries keep hashing under
// the version they were written with. Bump it only when the hashing itself
// changes.
const EntryVersion = "rental-entry-v1"

// Condition is the state a piece comes back in. The values are fixed so a typo
// cannot invent a fourth condition that nothing counts.
const (
	CondGood    = "good"
	CondRepair  = "needs-repair"
	CondDamaged = "damaged"
)

// Piece is one physical outfit in the rental fleet: a saree, lehenga, gown,
// barong or sherwani. It is identified by an ID the shop gives it (a rail tag,
// "S-012"); every comparison of that ID is done on a normalised key so "S-012",
// "s012" and " S 012 " are one piece, not three (which is how a clash gets
// missed).
type Piece struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Size         string `json:"size"`
	Color        string `json:"color"`
	ValueMinor   Money  `json:"valueMinor"`   // replacement value, for reference
	DepositMinor Money  `json:"depositMinor"` // suggested deposit; pre-fills a booking
	CleaningDays int    `json:"cleaningDays"` // turnaround after return; pre-fills a booking
	Notes        string `json:"notes"`
}

// Key is the identity a piece is matched on.
func (p Piece) Key() string { return NormKey(p.ID) }

// Booking reserves one piece for one customer over a day range. The deposit, the
// cleaning turnaround and the currency are SNAPSHOT onto the booking when it is
// made, not read live from settings: changing the shop's default deposit or
// turnaround next month must not silently rewrite what a booking last winter
// held or how long it blocked the piece.
type Booking struct {
	ID           string `json:"id"`
	PieceID      string `json:"pieceId"`
	Customer     string `json:"customer"`
	Phone        string `json:"phone"` // optional; only for a wa.me/sms link the user taps
	OutDate      Date   `json:"outDate"`
	ReturnDue    Date   `json:"returnDue"`
	RentalMinor  Money  `json:"rentalMinor"`  // rental fee (income)
	DepositMinor Money  `json:"depositMinor"` // deposit taken (refundable custody)
	CleaningDays int    `json:"cleaningDays"` // snapshot turnaround this booking reserves
	Currency     string `json:"currency"`     // snapshot unit for every amount above
	PayMethod    string `json:"payMethod"`    // how the deposit/fee was received
	Notes        string `json:"notes"`
}

// PieceKey is the booking's piece identity, normalised.
func (b Booking) PieceKey() string { return NormKey(b.PieceID) }

// Return records a piece coming back and the settlement of its deposit. The
// deductions are typed by the shop against what it is actually keeping — this
// tool asserts no late-fee or damage rate of its own.
type Return struct {
	BookingID       string `json:"bookingId"`
	ReturnedOn      Date   `json:"returnedOn"`
	Condition       string `json:"condition"`
	LateFeeMinor    Money  `json:"lateFeeMinor"`
	DamageMinor     Money  `json:"damageMinor"`
	ExtraCleanMinor Money  `json:"extraCleanMinor"`
	Notes           string `json:"notes"`
}

// Settings are the shop-wide defaults. They pre-fill new bookings and nothing
// more; a figure that matters to a past booking lives on that booking.
type Settings struct {
	Shop                string `json:"shop"`
	Currency            string `json:"currency"` // INR | PHP
	Market              string `json:"market"`   // IN | PH
	DefaultCleaningDays int    `json:"defaultCleaningDays"`
	DefaultDepositMinor Money  `json:"defaultDepositMinor"`
	TaxNote             string `json:"taxNote"`
}

// DefaultSettings is what a fresh register starts with. No tax rate is shipped:
// whether rental income is taxed, at what rate, and whether a security deposit
// is ever taxable are the operator's to confirm with their own authority, so
// the tool holds only a note the operator writes.
func DefaultSettings() Settings {
	return Settings{
		Currency:            "INR",
		Market:              "IN",
		DefaultCleaningDays: 2,
		TaxNote:             "",
	}
}

// Normalise fills blanks on load so an older or hand-written file is usable.
func (s *Settings) Normalise() {
	if strings.TrimSpace(s.Currency) == "" {
		s.Currency = "INR"
	}
	if strings.TrimSpace(s.Market) == "" {
		if strings.EqualFold(s.Currency, "PHP") {
			s.Market = "PH"
		} else {
			s.Market = "IN"
		}
	}
	if s.DefaultCleaningDays < 0 {
		s.DefaultCleaningDays = 0
	}
	if s.DefaultDepositMinor < 0 {
		s.DefaultDepositMinor = 0
	}
}

// EntryType names what an entry records. The log is append-only: there is no
// edit and no delete. A piece detail is changed by a new piece entry; a booking
// is corrected by a new booking entry that supersedes it; a piece leaves the
// fleet with a retire entry. Balances and availability are replayed from the
// whole log, never stored as a mutable running total.
type EntryType string

const (
	EntryPiece   EntryType = "piece"
	EntryRetire  EntryType = "retire"
	EntryBooking EntryType = "booking"
	EntryCancel  EntryType = "cancel"
	EntryReturn  EntryType = "return"
)

// Entry is one immutable line of the register.
type Entry struct {
	Seq        int       `json:"seq"`
	Version    string    `json:"version"`
	Type       EntryType `json:"type"`
	RecordedAt string    `json:"recordedAt"` // RFC3339, the moment it was typed
	Supersedes int       `json:"supersedes,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	PrevHash   string    `json:"prevHash"`
	Hash       string    `json:"hash"` // sha256 of everything above + the payload

	Piece   *Piece   `json:"piece,omitempty"`
	PieceID string   `json:"pieceId,omitempty"` // retire
	Booking *Booking `json:"booking,omitempty"`
	Cancel  string   `json:"cancel,omitempty"` // bookingID
	Return  *Return  `json:"return,omitempty"`
}

// validate checks an entry carries a well-formed payload for its type before it
// is hashed and appended. It does not check against the rest of the log — that
// is the ledger's job — only that the line itself makes sense.
func (e Entry) validate() error {
	switch e.Type {
	case EntryPiece:
		if e.Piece == nil {
			return fmt.Errorf("a piece entry needs a piece")
		}
		if e.Piece.Key() == "" {
			return fmt.Errorf("a piece needs an identifier")
		}
		if e.Piece.CleaningDays < 0 || e.Piece.DepositMinor < 0 || e.Piece.ValueMinor < 0 {
			return fmt.Errorf("a piece cannot carry a negative figure")
		}
	case EntryRetire:
		if NormKey(e.PieceID) == "" {
			return fmt.Errorf("a retire entry needs the piece identifier")
		}
	case EntryBooking:
		if e.Booking == nil {
			return fmt.Errorf("a booking entry needs a booking")
		}
		return e.Booking.validate()
	case EntryCancel:
		if strings.TrimSpace(e.Cancel) == "" {
			return fmt.Errorf("a cancel entry needs the booking identifier")
		}
	case EntryReturn:
		if e.Return == nil {
			return fmt.Errorf("a return entry needs a return")
		}
		return e.Return.validate()
	default:
		return fmt.Errorf("%q is not an entry type", e.Type)
	}
	return nil
}

func (b Booking) validate() error {
	if strings.TrimSpace(b.ID) == "" {
		return fmt.Errorf("a booking needs an identifier")
	}
	if b.PieceKey() == "" {
		return fmt.Errorf("a booking needs a piece")
	}
	if strings.TrimSpace(b.Customer) == "" {
		return fmt.Errorf("a booking needs a customer name")
	}
	if b.OutDate.Zero() || b.ReturnDue.Zero() {
		return fmt.Errorf("a booking needs an out date and a return-due date")
	}
	if b.ReturnDue.Before(b.OutDate) {
		return fmt.Errorf("the return-due date %s is before the out date %s", b.ReturnDue, b.OutDate)
	}
	if b.CleaningDays < 0 {
		return fmt.Errorf("the cleaning turnaround cannot be negative")
	}
	if b.RentalMinor < 0 || b.DepositMinor < 0 {
		return fmt.Errorf("an amount cannot be negative")
	}
	return nil
}

func (r Return) validate() error {
	if strings.TrimSpace(r.BookingID) == "" {
		return fmt.Errorf("a return needs the booking it closes")
	}
	if r.ReturnedOn.Zero() {
		return fmt.Errorf("a return needs the date the piece came back")
	}
	switch r.Condition {
	case CondGood, CondRepair, CondDamaged:
	default:
		return fmt.Errorf("%q is not a known condition", r.Condition)
	}
	if r.LateFeeMinor < 0 || r.DamageMinor < 0 || r.ExtraCleanMinor < 0 {
		return fmt.Errorf("a deduction cannot be negative")
	}
	return nil
}

// NormKey is the identity key: lower case with every character that is not a
// letter or a digit removed. It is what makes "S-012", "s012" and " S 012 " the
// same piece, and "A. Rao" and "a rao" the same look-alike. Matching on the raw
// string is the documented way a tool reports "no clash" on two spellings of
// one thing.
func NormKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
