package serve

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestMemberTimeZoneIsRevisionedAndShowsTheirLocalTime(t *testing.T) {
	o := newWSOrg(t)
	const route = "/v1/me/time-zone"
	var profile struct {
		Rev int
	}
	o.do(t, "santosh", "GET", route, -1, nil, 200, &profile)
	o.do(t, "santosh", "PUT", route, -1, map[string]string{"time_zone": "Asia/Kolkata"}, 422, nil)
	o.do(t, "santosh", "PUT", route, profile.Rev, map[string]string{"time_zone": "Local"}, 422, nil)
	o.do(t, "santosh", "PUT", route, profile.Rev, map[string]string{"time_zone": "Asia/Kolkata"}, 200, nil)
	o.do(t, "santosh", "PUT", route, profile.Rev, map[string]string{"time_zone": "UTC"}, 412, nil)
	o.do(t, "abir", "PUT", route, 0, map[string]string{"time_zone": "UTC"}, 200, nil)
	var people api.People
	o.do(t, "abir", "GET", "/v1/people?query=santosh", -1, nil, 200, &people)
	if len(people.People) != 1 || people.People[0].TimeZone == nil || *people.People[0].TimeZone != "Asia/Kolkata" {
		t.Fatalf("other viewer saw the wrong profile: %+v", people.People)
	}
	location, _ := time.LoadLocation("Asia/Kolkata")
	if people.People[0].LocalTime == nil || *people.People[0].LocalTime != o.h.now().In(location).Format(time.RFC3339) {
		t.Fatalf("local time = %+v", people.People[0].LocalTime)
	}
}
