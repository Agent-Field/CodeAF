package modelapi

import "testing"

// SetRoom only raises. Two calls admitted together each set their room before
// either is made, and the second's room already counts the first's quote: a
// ceiling lowered to it would refuse the first call it was raised for.
func TestSetRoomOnlyRaisesTheCeiling(t *testing.T) {
	s, err := Open(Config{Ceiling: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.mu.Lock()
	s.spent, s.reserved = 0.75, 0.25
	s.mu.Unlock()
	ceiling := func() float64 { s.mu.Lock(); defer s.mu.Unlock(); return s.config.Ceiling }
	s.SetRoom(0.5)
	if got := ceiling(); got != 1.5 {
		t.Fatalf("ceiling after room 0.5 on 0.75 spent and 0.25 held = %v, want 1.5", got)
	}
	s.SetRoom(0.1)
	if got := ceiling(); got != 1.5 {
		t.Fatalf("a smaller room lowered the ceiling to %v", got)
	}
	none, err := Open(Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = none.Close() })
	none.SetRoom(3)
	if none.config.Ceiling != 0 {
		t.Fatalf("a server with no ceiling was given one: %v", none.config.Ceiling)
	}
}
