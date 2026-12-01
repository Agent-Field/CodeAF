package serve

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

func (h *Handler) personTimeZone(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	v, err := h.wsViewer(r)
	if h.failed(w, err) {
		return
	}
	viewer := v.Handle
	if !h.signedInMember(r, viewer) {
		h.fail(w, http.StatusForbidden, "sign in to edit your own profile")

		return
	}
	if r.Method == http.MethodGet {
		zones, err := h.config.Store.PersonTimeZones()
		if !h.failed(w, err) {
			h.writePersonTimeZone(w, viewer, zones[viewer])
		}
		return
	}
	rev, err := strconv.Atoi(r.Header.Get("If-Match"))
	if err != nil || rev < 0 {
		h.fail(w, http.StatusUnprocessableEntity, "the current profile revision is required")
		return
	}
	var body struct {
		TimeZone *string `json:"time_zone"`
	}
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.TimeZone == nil || len(*body.TimeZone) > 128 || *body.TimeZone == "Local" {
		h.fail(w, http.StatusUnprocessableEntity, "choose an IANA time zone or clear it")
		return
	}
	zone := *body.TimeZone
	if zone != "" {
		if _, err := time.LoadLocation(zone); err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "choose an IANA time zone or clear it")
			return
		}
	}
	saved, err := h.config.Store.SetPersonTimeZone(viewer, zone, rev)
	if errors.Is(err, store.ErrPersonTimeZoneStale) {
		h.fail(w, http.StatusPreconditionFailed, err.Error())
		return
	}
	if !h.failed(w, err) {
		h.writePersonTimeZone(w, viewer, saved)
	}
}

func (h *Handler) writePersonTimeZone(w http.ResponseWriter, handle string, pref factory.PersonTimeZone) {
	h.write(w, http.StatusOK, struct {
		factory.PersonTimeZone
		Handle string `json:"handle"`
	}{pref, handle})
}

func (h *Handler) addPersonLocalTime(p *api.Person, zone string, now time.Time) {
	if strings.TrimSpace(zone) == "" {
		return
	}
	location, err := time.LoadLocation(zone)
	if err == nil {
		p.TimeZone = &zone
		local := now.In(location).Format(time.RFC3339)
		p.LocalTime = &local
	}
}
