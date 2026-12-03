package main

import "testing"

func TestHostOSVersionNames(t *testing.T) {
	if got := macOSVersion("15.2\n"); got != "macOS 15.2" {
		t.Fatalf("macOSVersion = %q", got)
	}
	if got := osReleaseName("NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nPRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\n"); got != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("osReleaseName = %q", got)
	}
	if got := osReleaseName("NAME=Fedora\nVERSION_ID=41\n"); got != "Fedora 41" {
		t.Fatalf("osReleaseName fallback = %q", got)
	}
}
