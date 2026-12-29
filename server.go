package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/saree-lehenga-rental-manager/internal/rental"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 2 << 20 // 2 MiB

// payMethods are the only accepted ways a deposit or fee is recorded as
// received. The value is validated server-side so a stray option label cannot
// become the stored method.
var payMethods = map[string]bool{
	"": true, "cash": true, "gcash": true, "maya": true, "upi": true,
	"bank": true, "card": true, "other": true,
}

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and there is no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/availability", s.handleAvailability)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)
	s.mux.HandleFunc("GET /api/settle-preview", s.handleSettlePreview)
	s.mux.HandleFunc("GET /api/bookings.csv", s.handleExport)

	s.mux.HandleFunc("POST /api/piece", s.handlePiece)
	s.mux.HandleFunc("POST /api/retire", s.handleRetire)
	s.mux.HandleFunc("POST /api/booking", s.handleBooking)
	s.mux.HandleFunc("POST /api/cancel", s.handleCancel)
	s.mux.HandleFunc("POST /api/return", s.handleReturn)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// ---------- views (derived + display strings) ----------

type pieceView struct {
	rental.DerivedPiece
	ValueDisplay   string `json:"valueDisplay"`
	DepositDisplay string `json:"depositDisplay"`
}

type bookingView struct {
	rental.DerivedBooking
	Status         string             `json:"status"`
	RentalDisplay  string             `json:"rentalDisplay"`
	DepositDisplay string             `json:"depositDisplay"`
	Settlement     *rental.Settlement `json:"settlement,omitempty"`
}

type stateResponse struct {
	Today          rental.Date           `json:"today"`
	DataFile       string                `json:"dataFile"`
	Settings       rental.Settings       `json:"settings"`
	DepositPrefill string                `json:"defaultDepositDisplay"`
	Pieces         []pieceView           `json:"pieces"`
	Bookings       []bookingView         `json:"bookings"`
	Custody        rental.DepositCustody `json:"custody"`
	Integrity      rental.Integrity      `json:"integrity"`
	PayMethods     []string              `json:"payMethods"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := rental.Today()
	out := stateResponse{
		Today:      today,
		DataFile:   s.store.Path(),
		Pieces:     []pieceView{},
		Bookings:   []bookingView{},
		PayMethods: []string{"cash", "gcash", "maya", "upi", "bank", "card", "other"},
	}
	s.store.Read(func(l *rental.Ledger) {
		out.Settings = l.Settings
		cur := l.Settings.Currency
		out.DepositPrefill = rental.FormatMoney(l.Settings.DefaultDepositMinor, cur)
		st := l.Derive()
		for _, p := range st.Pieces {
			out.Pieces = append(out.Pieces, pieceView{
				DerivedPiece:   p,
				ValueDisplay:   rental.FormatMoney(p.ValueMinor, cur),
				DepositDisplay: rental.FormatMoney(p.DepositMinor, cur),
			})
		}
		for _, b := range st.Bookings {
			bc := b.Currency
			if bc == "" {
				bc = cur
			}
			bv := bookingView{
				DerivedBooking: b,
				Status:         b.Status(today),
				RentalDisplay:  rental.FormatMoney(b.RentalMinor, bc),
				DepositDisplay: rental.FormatMoney(b.DepositMinor, bc),
			}
			if b.Return != nil {
				set := rental.Settle(b.Booking, *b.Return)
				bv.Settlement = &set
			}
			out.Bookings = append(out.Bookings, bv)
		}
		out.Custody = st.Custody(cur)
		out.Integrity = l.Verify()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := dateParam(r, "asOf", rental.Today())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rows := []rental.BoardRow{}
	s.store.Read(func(l *rental.Ledger) { rows = l.Derive().Board(asOf) })
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "rows": rows})
}

func (s *Server) handleAvailability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err := rental.ParseDate(q.Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	to, err := rental.ParseDate(q.Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := dateParam(r, "asOf", rental.Today())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// cleaning is the turnaround the prospective booking would reserve; absent
	// means "use the piece's own default" (-1).
	cleaning := -1
	if raw := strings.TrimSpace(q.Get("cleaning")); raw != "" {
		if _, e := fmt.Sscanf(raw, "%d", &cleaning); e != nil || cleaning < 0 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("cleaning days must be a whole number of days"))
			return
		}
	}
	var av rental.Availability
	s.store.Read(func(l *rental.Ledger) {
		av = l.Derive().CheckAvailability(q.Get("pieceId"), from, to, asOf, q.Get("ignore"), cleaning)
	})
	writeJSON(w, http.StatusOK, av)
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var iv rental.Integrity
	s.store.Read(func(l *rental.Ledger) { iv = l.Verify() })
	writeJSON(w, http.StatusOK, iv)
}

// handleSettlePreview prices a return before it is recorded, so the operator can
// read the refund against their own sum before committing an append-only entry.
// It parses the deductions with the same money parser the real return uses.
func (s *Server) handleSettlePreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := strings.TrimSpace(q.Get("bookingId"))
	late, err := parseMoneyField("late fee", q.Get("late"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	damage, err := parseMoneyField("damage charge", q.Get("damage"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	extra, err := parseMoneyField("extra cleaning", q.Get("extraClean"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	returnedOn, err := rental.ParseDate(q.Get("returnedOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var found *rental.DerivedBooking
	s.store.Read(func(l *rental.Ledger) {
		for _, b := range l.Derive().Bookings {
			if b.ID == id {
				bb := b
				found = &bb
			}
		}
	})
	if found == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("no such booking"))
		return
	}
	set := rental.Settle(found.Booking, rental.Return{
		BookingID: id, ReturnedOn: returnedOn, Condition: rental.CondGood,
		LateFeeMinor: late, DamageMinor: damage, ExtraCleanMinor: extra,
	})
	writeJSON(w, http.StatusOK, set)
}

// ---------- writes ----------

type pieceReq struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Size         string `json:"size"`
	Color        string `json:"color"`
	Value        string `json:"value"`
	Deposit      string `json:"deposit"`
	CleaningDays int    `json:"cleaningDays"`
	Notes        string `json:"notes"`
}

func (s *Server) handlePiece(w http.ResponseWriter, r *http.Request) {
	var in pieceReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	value, err := parseMoneyField("replacement value", in.Value, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	deposit, err := parseMoneyField("deposit", in.Deposit, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p := &rental.Piece{
		ID: strings.TrimSpace(in.ID), Name: strings.TrimSpace(in.Name),
		Category: strings.TrimSpace(in.Category), Size: strings.TrimSpace(in.Size),
		Color: strings.TrimSpace(in.Color), ValueMinor: value, DepositMinor: deposit,
		CleaningDays: in.CleaningDays, Notes: strings.TrimSpace(in.Notes),
	}
	saved, err := s.store.Append(rental.Entry{Type: rental.EntryPiece, Piece: p})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type retireReq struct {
	PieceID string `json:"pieceId"`
	Reason  string `json:"reason"`
}

func (s *Server) handleRetire(w http.ResponseWriter, r *http.Request) {
	var in retireReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// Refuse to retire a piece that is out: it has not come back yet.
	var blocked string
	s.store.Read(func(l *rental.Ledger) {
		st := l.Derive()
		if _, ok := st.PieceByKey(in.PieceID); !ok {
			blocked = "no such piece is in the register"
			return
		}
		for _, b := range st.BookingsForPiece(in.PieceID) {
			if !b.Cancelled && b.Return == nil && b.OutDate.OnOrBefore(rental.Today()) {
				blocked = "this piece is out on a booking and not yet returned"
			}
		}
	})
	if blocked != "" {
		writeError(w, http.StatusConflict, fmt.Errorf("%s", blocked))
		return
	}
	saved, err := s.store.Append(rental.Entry{Type: rental.EntryRetire, PieceID: strings.TrimSpace(in.PieceID), Reason: strings.TrimSpace(in.Reason)})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type bookingReq struct {
	ID           string `json:"id"`
	PieceID      string `json:"pieceId"`
	Customer     string `json:"customer"`
	Phone        string `json:"phone"`
	OutDate      string `json:"outDate"`
	ReturnDue    string `json:"returnDue"`
	RentalFee    string `json:"rentalFee"`
	Deposit      string `json:"deposit"`
	CleaningDays int    `json:"cleaningDays"`
	PayMethod    string `json:"payMethod"`
	Notes        string `json:"notes"`
	Reason       string `json:"reason"`
}

type bookingResult struct {
	Booking      rental.Entry        `json:"entry"`
	Availability rental.Availability `json:"availability"`
}

func (s *Server) handleBooking(w http.ResponseWriter, r *http.Request) {
	var in bookingReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !payMethods[strings.TrimSpace(in.PayMethod)] {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a recognised payment method", in.PayMethod))
		return
	}
	out, err := rental.ParseDate(in.OutDate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	due, err := rental.ParseDate(in.ReturnDue)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rent, err := parseMoneyField("rental fee", in.RentalFee, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	deposit, err := parseMoneyField("deposit", in.Deposit, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	id := strings.TrimSpace(in.ID)
	var cur string
	s.store.Read(func(l *rental.Ledger) { cur = l.Settings.Currency })
	if id == "" {
		id = s.nextBookingID()
	}
	b := rental.Booking{
		ID: id, PieceID: strings.TrimSpace(in.PieceID), Customer: strings.TrimSpace(in.Customer),
		Phone: strings.TrimSpace(in.Phone), OutDate: out, ReturnDue: due,
		RentalMinor: rent, DepositMinor: deposit, CleaningDays: in.CleaningDays,
		Currency: cur, PayMethod: strings.TrimSpace(in.PayMethod), Notes: strings.TrimSpace(in.Notes),
	}

	// Clash check BEFORE appending: a double-booking is refused, not recorded.
	// Editing an existing booking ignores itself. The check and the append are
	// both under the store lock inside Append's own read of the register, so the
	// window between them is this handler's; for a single-user local tool that
	// is acceptable, and a clash that slips through is still caught on the board.
	var result bookingResult
	s.store.Read(func(l *rental.Ledger) {
		result.Availability = l.Derive().CheckAvailability(b.PieceID, out, due, rental.Today(), id, b.CleaningDays)
	})
	if !result.Availability.Free {
		writeJSON(w, http.StatusConflict, result)
		return
	}
	saved, err := s.store.Append(rental.Entry{Type: rental.EntryBooking, Booking: &b, Reason: strings.TrimSpace(in.Reason)})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result.Booking = saved
	writeJSON(w, http.StatusOK, result)
}

// nextBookingID picks the next free BK-NNNN id.
func (s *Server) nextBookingID() string {
	max := 0
	s.store.Read(func(l *rental.Ledger) {
		for _, b := range l.Derive().Bookings {
			var n int
			if _, err := fmt.Sscanf(b.ID, "BK-%d", &n); err == nil && n > max {
				max = n
			}
		}
	})
	return fmt.Sprintf("BK-%04d", max+1)
}

type cancelReq struct {
	BookingID string `json:"bookingId"`
	Reason    string `json:"reason"`
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var in cancelReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var bad string
	s.store.Read(func(l *rental.Ledger) {
		for _, b := range l.Derive().Bookings {
			if b.ID == strings.TrimSpace(in.BookingID) {
				if b.Return != nil {
					bad = "this booking has already been returned; a return cannot be cancelled"
				}
				return
			}
		}
		bad = "no such booking"
	})
	if bad != "" {
		writeError(w, http.StatusConflict, fmt.Errorf("%s", bad))
		return
	}
	saved, err := s.store.Append(rental.Entry{Type: rental.EntryCancel, Cancel: strings.TrimSpace(in.BookingID), Reason: strings.TrimSpace(in.Reason)})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type returnReq struct {
	BookingID  string `json:"bookingId"`
	ReturnedOn string `json:"returnedOn"`
	Condition  string `json:"condition"`
	LateFee    string `json:"lateFee"`
	Damage     string `json:"damage"`
	ExtraClean string `json:"extraClean"`
	Notes      string `json:"notes"`
}

func (s *Server) handleReturn(w http.ResponseWriter, r *http.Request) {
	var in returnReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	returnedOn, err := rental.ParseDate(in.ReturnedOn)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	late, err := parseMoneyField("late fee", in.LateFee, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	damage, err := parseMoneyField("damage charge", in.Damage, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	extra, err := parseMoneyField("extra cleaning", in.ExtraClean, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var bad string
	s.store.Read(func(l *rental.Ledger) {
		found := false
		for _, b := range l.Derive().Bookings {
			if b.ID == strings.TrimSpace(in.BookingID) {
				found = true
				if b.Cancelled {
					bad = "this booking was cancelled; there is nothing to return"
				} else if b.Return != nil {
					bad = "this booking has already been returned; record a correction if a figure was wrong"
				}
			}
		}
		if !found {
			bad = "no such booking"
		}
	})
	if bad != "" {
		writeError(w, http.StatusConflict, fmt.Errorf("%s", bad))
		return
	}
	ret := &rental.Return{
		BookingID: strings.TrimSpace(in.BookingID), ReturnedOn: returnedOn,
		Condition: strings.TrimSpace(in.Condition), LateFeeMinor: late,
		DamageMinor: damage, ExtraCleanMinor: extra, Notes: strings.TrimSpace(in.Notes),
	}
	saved, err := s.store.Append(rental.Entry{Type: rental.EntryReturn, Return: ret})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type settingsReq struct {
	Shop                string `json:"shop"`
	Currency            string `json:"currency"`
	Market              string `json:"market"`
	DefaultCleaningDays int    `json:"defaultCleaningDays"`
	DefaultDeposit      string `json:"defaultDeposit"`
	TaxNote             string `json:"taxNote"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	cur := strings.ToUpper(strings.TrimSpace(in.Currency))
	if cur != "INR" && cur != "PHP" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("currency must be INR or PHP"))
		return
	}
	market := strings.ToUpper(strings.TrimSpace(in.Market))
	if market != "IN" && market != "PH" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("market must be IN or PH"))
		return
	}
	if in.DefaultCleaningDays < 0 || in.DefaultCleaningDays > 365 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the cleaning turnaround must be between 0 and 365 days"))
		return
	}
	dep, err := parseMoneyField("default deposit", in.DefaultDeposit, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.UpdateSettings(func(st *rental.Settings) error {
		st.Shop = strings.TrimSpace(in.Shop)
		st.Currency = cur
		st.Market = market
		st.DefaultCleaningDays = in.DefaultCleaningDays
		st.DefaultDepositMinor = dep
		st.TaxNote = strings.TrimSpace(in.TaxNote)
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rental-bookings.csv"`)
	s.store.Read(func(l *rental.Ledger) {
		today := rental.Today()
		cur := l.Settings.Currency
		fmt.Fprintln(w, "booking,piece,customer,out_date,return_due,returned_on,status,currency,rental,deposit,deductions,refund")
		for _, b := range l.Derive().Bookings {
			bc := b.Currency
			if bc == "" {
				bc = cur
			}
			returned, deductions, refund := "", "", ""
			if b.Return != nil {
				set := rental.Settle(b.Booking, *b.Return)
				returned = b.Return.ReturnedOn.String()
				deductions = rental.FormatMoney(set.DeductionsMinor, bc)
				refund = rental.FormatMoney(set.RefundMinor, bc)
			}
			fmt.Fprintf(w, "%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n",
				csvCell(b.ID), csvCell(b.PieceID), csvCell(b.Customer),
				b.OutDate, b.ReturnDue, returned, b.Status(today), bc,
				rental.FormatMoney(b.RentalMinor, bc), rental.FormatMoney(b.DepositMinor, bc),
				deductions, refund)
		}
	})
}

// ---------- plumbing ----------

func dateParam(r *http.Request, key string, fallback rental.Date) (rental.Date, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback, nil
	}
	return rental.ParseDate(raw)
}

// parseMoneyField parses a money string, treating empty as nought when allowed.
func parseMoneyField(name, raw string, allowEmpty bool) (rental.Money, error) {
	if strings.TrimSpace(raw) == "" {
		if allowEmpty {
			return 0, nil
		}
		return 0, fmt.Errorf("enter a %s", name)
	}
	m, err := rental.ParseMoney(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return m, nil
}

// csvCell quotes a field that contains a comma, quote or newline.
func csvCell(v string) string {
	if strings.ContainsAny(v, ",\"\n\r") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
