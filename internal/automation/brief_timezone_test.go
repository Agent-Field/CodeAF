package automation

import (
	"testing"
	"time"
)

func TestBriefTimeZoneRevisionsBelongToTheFactoryAndMember(t *testing.T) {
	root := t.TempDir()
	const first, second = "https://first.example", "https://second.example"
	save := func(origin, handle, zone string, rev int, want string) {
		t.Helper()
		if _, err := SaveBriefTimeZone(root, origin, handle, BriefZonePreference{Zone: zone, Rev: rev}); err != nil {
			t.Fatal(err)
		}
		if got := BriefTimeZone(root).String(); got != want {
			t.Fatalf("clock zone = %q, want %q", got, want)
		}
	}
	save(first, "alice", "America/Toronto", 8, "America/Toronto")
	save(first, "alice", "Asia/Kolkata", 9, "Asia/Kolkata")
	save(first, "alice", "America/Toronto", 8, "Asia/Kolkata")
	save(first, "alice", "", 10, time.Local.String())
	save(first, "bob", "Pacific/Kiritimati", 1, "Pacific/Kiritimati")
	save(second, "alice", "Pacific/Pago_Pago", 1, "Pacific/Pago_Pago")
	save(first, "alice", "Asia/Kolkata", 9, "Pacific/Pago_Pago")
}
