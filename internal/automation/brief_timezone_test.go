package automation

import (
	"testing"
	"time"
)

func TestBriefTimeZoneRevisionsBelongToTheFactoryAndMember(t *testing.T) {
	root := t.TempDir()
	const first, second = "https://first.example", "https://second.example"
	begin := func(owner string) BriefZoneRequest {
		t.Helper()
		request, err := BeginBriefTimeZone(root, owner)
		if err != nil {
			t.Fatal(err)
		}
		return request
	}
	save := func(request BriefZoneRequest, origin, handle, zone string, rev int, want string) {
		t.Helper()
		if _, err := request.SaveBriefTimeZone(root, origin, handle, BriefZonePreference{Zone: zone, Rev: rev}); err != nil {
			t.Fatal(err)
		}
		if got := BriefTimeZone(root).String(); got != want {
			t.Fatalf("clock zone = %q, want %q", got, want)
		}
	}
	alice := begin("first-alice")
	save(alice, first, "alice", "America/Toronto", 8, "America/Toronto")
	save(alice, first, "alice", "Asia/Kolkata", 9, "Asia/Kolkata")
	save(alice, first, "alice", "America/Toronto", 8, "Asia/Kolkata")
	save(alice, first, "alice", "", 10, time.Local.String())
	save(begin("first-bob"), first, "bob", "Pacific/Kiritimati", 1, "Pacific/Kiritimati")
	save(begin("second-alice"), second, "alice", "Pacific/Pago_Pago", 1, "Pacific/Pago_Pago")
	save(alice, first, "alice", "Asia/Kolkata", 9, "Pacific/Pago_Pago")
	returned := begin("first-alice")
	save(alice, first, "alice", "Asia/Kolkata", 11, time.Local.String())
	save(returned, first, "alice", "America/Toronto", 8, time.Local.String())
}
