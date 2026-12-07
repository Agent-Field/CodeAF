package serve

import (
	"net/netip"
	"testing"
)

func TestCoarseNetworkKeepsOnlyThePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.77":        "203.0.113.0/24",
		"2001:db8:aa:bb::1":   "2001:db8:aa::/48",
		"::ffff:203.0.113.77": "203.0.113.0/24",
	} {
		if got := coarseNetwork(netip.MustParseAddr(in).Unmap()); got != want {
			t.Errorf("coarseNetwork(%s) = %q, want %q", in, got, want)
		}
	}
	if coarseNetwork(netip.Addr{}) != "" {
		t.Error("an unknown caller has no network")
	}
}
