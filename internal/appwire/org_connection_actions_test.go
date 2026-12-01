package appwire

import (
	"reflect"
	"slices"
	"testing"
)

func TestOrgConnectionActionsUseScopedRoutes(t *testing.T) {
	e := &suggestTeamEngine{}
	features := helloFeatures(t, e)
	for _, flag := range []string{FeatureOrgInviteCopy, FeatureOrgPersonSessions} {
		if !slices.Contains(features, flag) {
			t.Fatalf("missing feature %q", flag)
		}
	}
	for _, call := range []struct {
		method, params string
	}{
		{"factory.org_invite_copy", `{"connection":"c1","id":"invite1"}`},
		{"factory.org_person_sessions", `{"connection":"c1","person":"raj","limit":1,"cursor":"session1"}`},
		{"factory.org_person_session_revoke", `{"connection":"c1","person":"raj","id":"session1"}`},
	} {
		if _, err := methods[call.method].call(e, []byte(call.params)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"GET /v1/invites/invite1/copy", "GET /v1/people/raj/sessions?cursor=session1&limit=1", "DELETE /v1/people/raj/sessions/session1"}
	if !reflect.DeepEqual(e.routes, want) {
		t.Fatalf("routes = %v, want %v", e.routes, want)
	}
}
