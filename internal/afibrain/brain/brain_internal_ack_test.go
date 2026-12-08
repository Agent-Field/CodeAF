package brain

import "testing"

func TestIsAcknowledgement(t *testing.T) {
	for _, s := range []string{"ok thanks", "Thanks!", "great, thank you!", "👍", "ok", "got it, thanks afi", "cheers 🙏"} {
		if !isAcknowledgement(s) {
			t.Errorf("%q is an acknowledgement", s)
		}
	}
	for _, s := range []string{"", "ok but which hotel?", "thanks, now book the hotel", "why?", "no", "ok thanks ok thanks ok thanks ok"} {
		if isAcknowledgement(s) {
			t.Errorf("%q is not just an acknowledgement", s)
		}
	}
}
