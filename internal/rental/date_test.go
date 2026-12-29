package rental

import (
	"testing"
	"time"
)

func TestParseDateRejectsImpossible(t *testing.T) {
	for _, bad := range []string{"2026-02-30", "2027-02-29", "2026-13-01", "12/01/2026", "not-a-date"} {
		if _, err := ParseDate(bad); err == nil {
			t.Errorf("ParseDate(%q) should have failed", bad)
		}
	}
	if d, err := ParseDate(""); err != nil || !d.Zero() {
		t.Errorf("empty date should parse to zero without error")
	}
	if d, err := ParseDate("2028-02-29"); err != nil || d.Day != 29 {
		t.Errorf("a real leap day should parse: %v %v", d, err)
	}
}

func TestInclusiveCompare(t *testing.T) {
	a := MustParseDate("2026-02-10")
	b := MustParseDate("2026-02-12")
	if !a.OnOrBefore(a) || !a.OnOrAfter(a) {
		t.Fatal("a day is on-or-before and on-or-after itself")
	}
	if !a.OnOrBefore(b) || a.OnOrAfter(b) {
		t.Fatal("inclusive compare wrong")
	}
}

func TestAddDaysAcrossLeapFebruary(t *testing.T) {
	// 2028 is a leap year.
	got := AddDays(MustParseDate("2028-02-28"), 1)
	if !got.Equal(NewDate(2028, time.February, 29)) {
		t.Fatalf("28 Feb 2028 + 1 = %s, want 2028-02-29", got)
	}
}
