package rental

import "testing"

func TestParseMoneyGood(t *testing.T) {
	cases := map[string]Money{
		"1000":      100000,
		"1,000":     100000,
		"100,000":   10000000,  // international grouping
		"1,00,000":  10000000,  // Indian grouping, same value
		"12,34,567": 123456700, // Indian
		"1,234,567": 123456700, // international
		"1000.50":   100050,
		"1,000.5":   100050, // one decimal pads to 50
		"0":         0,
		".50":       50,
		"999999.99": 99999999,
	}
	for in, want := range cases {
		got, err := ParseMoney(in)
		if err != nil {
			t.Errorf("ParseMoney(%q) errored: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("ParseMoney(%q) = %d, want %d", in, got, want)
		}
	}
}

// The comma trap: a stray comma, a decimal comma or a misplaced group must be
// refused, not silently turned into the wrong number.
func TestParseMoneyRejects(t *testing.T) {
	bad := []string{"1,5", "1,00,00", "80,50", "1,,000", "1.2.3", "1,000.123", "abc", "12,3", "-5", "", "  "}
	for _, in := range bad {
		if got, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) should have failed, got %d", in, got)
		}
	}
}

// Round-trip: every value the tool formats into an input must parse back to the
// same minor units, in both groupings.
func TestMoneyRoundTrip(t *testing.T) {
	vals := []Money{0, 50, 100, 100050, 10000000, 123456789, 999}
	for _, cur := range []string{"INR", "PHP"} {
		for _, v := range vals {
			s := FormatMoney(v, cur)
			got, err := ParseMoney(s)
			if err != nil {
				t.Errorf("round-trip %d/%s formatted %q did not parse: %v", v, cur, s, err)
				continue
			}
			if got != v {
				t.Errorf("round-trip %d/%s: formatted %q parsed back as %d", v, cur, s, got)
			}
		}
	}
}

func TestFormatGrouping(t *testing.T) {
	if got := FormatMoney(10000000, "INR"); got != "1,00,000.00" {
		t.Errorf("INR 1 lakh = %q", got)
	}
	if got := FormatMoney(10000000, "PHP"); got != "100,000.00" {
		t.Errorf("PHP 100k = %q", got)
	}
}
