package factory

import "testing"

func TestReviewDayKeepsADayOrClears(t *testing.T) {
	if got, err := ReviewDay(" 2026-12-05 "); err != nil || got != "2026-12-05" {
		t.Fatalf("ReviewDay = %q, %v", got, err)
	}
	if got, err := ReviewDay(""); err != nil || got != "" {
		t.Fatalf("clear = %q, %v", got, err)
	}
	if _, err := ReviewDay("Fri 5 Dec"); err == nil {
		t.Fatal("a spelled-out day was kept")
	}
}
