package appwire

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestAfiMailTriageSettingsAreAbsentFromAnEngineWithoutTheFeature(t *testing.T) {
	fake := &fakeEngine{}
	w := startWire(t, fake)
	if slices.Contains(features(w.next()), any("settings.afi_mail_triage")) {
		t.Fatal("an engine without the switch advertised it")
	}
	_, err := methods["settings.set"].call(fake, json.RawMessage(`{"afi_mail_triage":false}`))
	if codeOf(err) != CodeBadParams || !strings.Contains(err.Error(), "settings has no field afi_mail_triage") {
		t.Fatalf("an engine without the switch answered %v", err)
	}
	if fake.patch.AfiMailTriage != nil {
		t.Fatal("the unsupported switch reached the engine")
	}
}
