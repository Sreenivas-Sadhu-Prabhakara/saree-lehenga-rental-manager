package rental

import "fmt"

// Settlement is what happens to a deposit when a piece comes back: what was
// held, what the shop is keeping, and what goes back to the customer. Every
// figure is in integer minor units of the booking's own currency.
//
// A refund is never negative and a shortfall is never hidden: if the deductions
// come to more than the deposit, the refund is nought and the balance the shop
// must still collect is stated plainly, rather than the amount quietly reading
// as nothing owed either way.
type Settlement struct {
	Currency        string `json:"currency"`
	DepositMinor    Money  `json:"depositMinor"`
	LateFeeMinor    Money  `json:"lateFeeMinor"`
	DamageMinor     Money  `json:"damageMinor"`
	ExtraCleanMinor Money  `json:"extraCleanMinor"`
	DeductionsMinor Money  `json:"deductionsMinor"`
	RefundMinor     Money  `json:"refundMinor"`
	ShortfallMinor  Money  `json:"shortfallMinor"`
	DaysLate        int    `json:"daysLate"`
	Note            string `json:"note"`
}

// Settle works out the settlement of a returned booking from the deposit it
// snapshotted and the deductions the shop typed against this return.
func Settle(b Booking, r Return) Settlement {
	cur := b.Currency
	if cur == "" {
		cur = "INR"
	}
	deductions := r.LateFeeMinor + r.DamageMinor + r.ExtraCleanMinor
	s := Settlement{
		Currency:        cur,
		DepositMinor:    b.DepositMinor,
		LateFeeMinor:    r.LateFeeMinor,
		DamageMinor:     r.DamageMinor,
		ExtraCleanMinor: r.ExtraCleanMinor,
		DeductionsMinor: deductions,
		DaysLate:        DaysBetween(b.ReturnDue, r.ReturnedOn),
	}
	if s.DaysLate < 0 {
		s.DaysLate = 0
	}
	if deductions <= b.DepositMinor {
		s.RefundMinor = b.DepositMinor - deductions
		switch {
		case deductions == 0:
			s.Note = "No deductions: the whole deposit is refundable."
		default:
			s.Note = fmt.Sprintf("Deductions of %s come off the deposit; %s is refundable.",
				FormatMoney(deductions, cur), FormatMoney(s.RefundMinor, cur))
		}
	} else {
		s.RefundMinor = 0
		s.ShortfallMinor = deductions - b.DepositMinor
		s.Note = fmt.Sprintf("Deductions of %s exceed the deposit of %s. Nothing is refundable and %s is still to collect from the customer.",
			FormatMoney(deductions, cur), FormatMoney(b.DepositMinor, cur), FormatMoney(s.ShortfallMinor, cur))
	}
	return s
}
