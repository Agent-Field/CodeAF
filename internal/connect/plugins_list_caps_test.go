package connect

import "testing"

// A catalog row says what its connector can do and the person's answer for
// each, the same as describe does, without asking any server.
func TestPluginListCarriesCapabilities(t *testing.T) {
	m, err := NewManager(t.TempDir(), map[string]ClientCredential{"google": {ID: "fake", Secret: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.SetCapabilityState("google", "mail-read", StateOff); err != nil {
		t.Fatal(err)
	}
	for _, p := range m.Plugins() {
		if p.ID != "google" {
			continue
		}
		if len(p.Capabilities) != 4 || p.Capabilities[0].ID != "mail-read" || p.Capabilities[0].State != StateOff {
			t.Fatalf("row capabilities = %+v", p.Capabilities)
		}
		return
	}
	t.Fatal("google is not listed")
}
