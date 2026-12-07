package appwire

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type claimFileEngine struct {
	factoryEngine
	got []FactoryClaimFileParams
}

func (c *claimFileEngine) FactoryClaimFile(_ context.Context, p FactoryClaimFileParams) (FactoryClaimFile, error) {
	c.got = append(c.got, p)
	if p.File != strings.Repeat("ab", 32) {
		return FactoryClaimFile{}, Errorf(CodeNotFound, "this job's claims name no such file")
	}
	return FactoryClaimFile{Name: "proof-live.png", Media: "image/png", Size: 3, Data: []byte{1, 2, 3}}, nil
}

// A CLAIM'S FILE IS ON THE APP WIRE: factory.claim_file names a job and a
// file id and answers the bytes in base64; an unknown id is not_found; an
// engine that does not serve it neither registers it as served nor
// announces factory.claim_files.
func TestClaimFileIsRegisteredAnnouncedAndChecked(t *testing.T) {
	const name = "factory.claim_file"
	m, ok := methods[name]
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	id := strings.Repeat("ab", 32)
	params := `{"factory":"f","job":2,"file":" ` + id + ` "}`
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		if _, err := m.call(e, json.RawMessage(params)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T: %v", e, err)
		}
		if h := withFactoryClaimFileFeature(Hello{}, e); len(h.Features) != 0 {
			t.Errorf("%T announced %v", e, h.Features)
		}
	}
	e := &claimFileEngine{}
	for _, bad := range []string{
		`{"factory":"f","job":2}`,
		`{"factory":"f","job":0,"file":"` + id + `"}`,
		`{"factory":"f","job":2,"file":"../etc/passwd"}`,
		`{"factory":"f","job":2,"file":"` + id + `","extra":1}`,
	} {
		if _, err := m.call(e, json.RawMessage(bad)); wireCode(t, err) != CodeBadParams || len(e.got) != 0 {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	out, err := m.call(e, json.RawMessage(params))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"name":"proof-live.png","media":"image/png","size":3,"data":"AQID"}` {
		t.Fatalf("answered %s", raw)
	}
	if len(e.got) != 1 || e.got[0].File != id || e.got[0].Job != 2 {
		t.Fatalf("handed %+v", e.got)
	}
	if _, err := m.call(e, json.RawMessage(`{"factory":"f","job":2,"file":"`+strings.Repeat("0", 64)+`"}`)); wireCode(t, err) != CodeNotFound {
		t.Fatalf("an unknown file: %v", err)
	}
	if h := withFactoryClaimFileFeature(Hello{}, e); len(h.Features) != 1 || h.Features[0] != FeatureFactoryClaimFiles {
		t.Fatalf("announced %v", h.Features)
	}
}
