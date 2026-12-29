package rental

import (
	"fmt"
	"strings"
)

// Money is an amount in integer minor units — paise in India, centavos in the
// Philippines. There is no binary float anywhere near a rupee or a peso in this
// tool: a deposit is somebody else's money held in trust, and 0.1 + 0.2 not
// being 0.3 is not a rounding quirk anyone should discover in a refund.
//
// The unit (paise/centavos) is carried in the data model as this integer and
// shown in the interface against the currency on each booking, never left to be
// guessed.
type Money int64

// maxMinor caps an amount at ten billion major units, far above any boutique's
// deposit and well inside int64, so a paste of a huge string cannot overflow.
const maxMinor = Money(1_000_000_000_000) // 10^10 major units in minor

// ParseMoney reads an amount a person typed. It accepts plain digits, a single
// decimal point with up to two fractional digits, and commas ONLY as a
// well-formed thousands separator in either the Indian grouping (1,00,000) or
// the international grouping (100,000). Anything else — a decimal comma
// (80,50), a stray or misplaced group (1,5 or 1,00,00) — is refused with a
// message that quotes what was typed, because silently turning 1,00,000 into
// 100000-the-number or 80,50 into 8050 is how a deposit becomes wrong by a
// factor of a hundred.
func ParseMoney(raw string) (Money, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("enter an amount")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; an amount here is nought or more", raw)
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != ',' && r != '.' {
			return 0, fmt.Errorf("%q is not an amount: use digits, an optional point and commas only for thousands", raw)
		}
	}

	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart = s[:i]
		fracPart = s[i+1:]
		if strings.ContainsRune(fracPart, '.') {
			return 0, fmt.Errorf("%q has more than one decimal point", raw)
		}
		if strings.ContainsRune(fracPart, ',') {
			return 0, fmt.Errorf("%q puts a comma after the decimal point", raw)
		}
		if len(fracPart) > 2 {
			return 0, fmt.Errorf("%q has more than two decimal places; money here is to the paise or centavo", raw)
		}
	}

	digits := strings.ReplaceAll(intPart, ",", "")
	if intPart == "" {
		digits = "0" // ".50" means nought and a half
	} else if digits == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
	}
	// If the integer part carried commas, they must reproduce exactly one of the
	// two accepted groupings of its own digits. This rejects a decimal comma and
	// a misplaced group without having to special-case each.
	if strings.ContainsRune(intPart, ',') {
		if intPart != groupInternational(digits) && intPart != groupIndian(digits) {
			return 0, fmt.Errorf("%q is not a grouped number: write 1,00,000 or 100,000", raw)
		}
	}

	// Build minor units as an integer throughout.
	var minor Money
	for _, r := range digits {
		minor = minor*10 + Money(r-'0')
		if minor > maxMinor {
			return 0, fmt.Errorf("%q is too large", raw)
		}
	}
	minor *= 100
	frac := fracPart + strings.Repeat("0", 2-len(fracPart)) // pad "5" to "50", "" to "00"
	minor += Money(frac[0]-'0')*10 + Money(frac[1]-'0')
	if minor > maxMinor {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	return minor, nil
}

// FormatMoney renders minor units as a grouped decimal string, Indian grouping
// for INR and international grouping for everything else. Both groupings parse
// back through ParseMoney, so any value the tool writes into an input reads back
// to the same minor units — the round-trip the comma trap turns on.
func FormatMoney(m Money, currency string) string {
	neg := m < 0
	if neg {
		m = -m
	}
	whole := int64(m / 100)
	cents := int64(m % 100)
	digits := fmt.Sprintf("%d", whole)
	var grouped string
	if strings.EqualFold(strings.TrimSpace(currency), "INR") {
		grouped = groupIndian(digits)
	} else {
		grouped = groupInternational(digits)
	}
	out := fmt.Sprintf("%s.%02d", grouped, cents)
	if neg {
		out = "-" + out
	}
	return out
}

// groupInternational inserts a comma every three digits from the right.
func groupInternational(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var b strings.Builder
	first := n % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(digits[:first])
	for i := first; i < n; i += 3 {
		b.WriteByte(',')
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// groupIndian inserts a comma before the last three digits, then before every
// two digits above that: 1,00,000 and 12,34,567.
func groupIndian(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	last3 := digits[n-3:]
	rest := digits[:n-3]
	var parts []string
	for len(rest) > 2 {
		parts = append([]string{rest[len(rest)-2:]}, parts...)
		rest = rest[:len(rest)-2]
	}
	if rest != "" {
		parts = append([]string{rest}, parts...)
	}
	return strings.Join(parts, ",") + "," + last3
}
