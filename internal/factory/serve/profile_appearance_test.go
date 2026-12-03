package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func TestProfileAppearanceOwnWriteAndDirectoryRead(t *testing.T) {
	org := newWSOrg(t)
	path := "/v1/profile/appearance"
	var profile profileAppearanceReply
	org.do(t, "mia", http.MethodGet, path, -1, nil, 200, &profile)
	if profile.Handle != "mia" || profile.Name == "" || profile.BadgeHue != nil || profile.ScreenName != "" {
		t.Fatalf("new profile: %+v", profile)
	}
	hue := 240
	update := factory.ProfileAppearance{ScreenName: "@MiaChen", BadgeHue: &hue}
	org.do(t, "mia", http.MethodPut, path, -1, update, 200, &profile)
	if profile.Handle != "mia" || profile.ScreenName != "MiaChen" || profile.BadgeHue == nil || *profile.BadgeHue != hue {
		t.Fatalf("saved profile: %+v", profile)
	}

	var directory api.People
	org.do(t, "abir", http.MethodGet, "/v1/people", -1, nil, 200, &directory)
	found := false
	for _, p := range directory.People {
		if p.Handle == "mia" {
			found = p.ScreenName == "MiaChen" && p.BadgeHue != nil && *p.BadgeHue == hue
		}
		if p.Handle == "abir" && p.ScreenName != "" {
			t.Fatalf("appearance leaked across people: %+v", p)
		}
	}
	if !found {
		t.Fatal("directory did not include the saved appearance")
	}
	other, invalid := 265, 359
	for _, name := range []string{"MIACHEN", "owner"} {
		org.do(t, "abir", http.MethodPut, path, -1, factory.ProfileAppearance{ScreenName: name, BadgeHue: &other}, 409, nil)
	}
	org.do(t, "abir", http.MethodPut, path, -1, factory.ProfileAppearance{ScreenName: "invalid name", BadgeHue: &other}, 422, nil)
	org.do(t, "abir", http.MethodPut, path, -1, factory.ProfileAppearance{ScreenName: "abir", BadgeHue: &invalid}, 422, nil)
	org.request(t, http.MethodPut, path, "operator-secret", update, 403, nil)

	reopened, err := store.Open(org.st.Root())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := reopened.ProfileAppearances()
	if err != nil || len(rows) != 1 || rows["mia"].ScreenName != "MiaChen" {
		t.Fatalf("persisted appearances: %v, %v", rows, err)
	}
}
