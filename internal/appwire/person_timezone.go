package appwire

import (
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgPersonTimeZone = "org.people.time_zone"

func init() {
	const read = "org.people.time_zone_get"
	methods[read] = orgMethod[OrgConn, factory.PersonTimeZone](read, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/me/time-zone"}, nil
	})
	const set = "org.people.time_zone_set"
	methods[set] = orgMethod[struct {
		OrgConn
		Rev      *int    `json:"rev"`
		TimeZone *string `json:"time_zone"`
	}, factory.PersonTimeZone](set, func(p struct {
		OrgConn
		Rev      *int    `json:"rev"`
		TimeZone *string `json:"time_zone"`
	}) (OrgRequest, error) {
		if p.Rev == nil || *p.Rev < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "the current profile revision is required")
		}
		if p.TimeZone == nil {
			return OrgRequest{}, Errorf(CodeBadParams, "a time zone or empty string is required")
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/me/time-zone", IfMatch: strconv.Itoa(*p.Rev), Body: map[string]string{"time_zone": *p.TimeZone}}, nil
	})
}
