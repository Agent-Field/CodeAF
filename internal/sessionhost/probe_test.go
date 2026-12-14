package sessionhost

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProbeRequiresFenceMounts(t *testing.T) {
	for _, tc := range []struct{ name, failure, mode string }{
		{"denied", "mount / rprivate failed (EACCES): check AppArmor and seccomp profiles", "landlock"},
		{"allowed", "", "full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Report{UserNS: true, UIDSwitch: SwitchReport{OK: true}, Require: modeFenced,
				Landlock: LandlockReport{Available: true, ABI: abstractScopeABI}}
			calls := 0
			got := r.decide(func() string { calls++; return tc.failure })
			out, err := json.Marshal(got)
			if err != nil || calls != 1 || !got.OK || !got.UserNS || got.FenceMode != tc.mode ||
				got.MountError != tc.failure || strings.Contains(string(out), `"mount_error"`) != (tc.failure != "") {
				t.Fatalf("mount attempts = %d, report = %s, err = %v", calls, out, err)
			}
		})
	}
}
