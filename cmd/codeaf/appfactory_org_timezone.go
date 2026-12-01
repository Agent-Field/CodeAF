package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/factory"
)

type briefZoneOrdering struct {
	owner  string
	epoch  uint64
	latest map[string]factory.PersonTimeZone
}

func briefZoneOwner(id, token string) string {
	return fmt.Sprintf("credential:%x", bearerDigest(id+"\x00"+token))
}

func (h *appFactoryHub) beginBriefZone(id, token string) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tokenLocked(id) != token {
		return 0
	}
	owner := briefZoneOwner(id, token)
	if h.briefZone.owner != owner {
		h.briefZone.owner = owner
		h.briefZone.epoch++
	}
	return h.briefZone.epoch
}

func (h *appFactoryHub) confirmBriefZone(row appFactoryRow, token string, epoch uint64, data []byte, pref *factory.PersonTimeZone, read bool) {
	owner := briefZoneOwner(row.ID, token)
	key := briefZoneProfileKey(row.URL, owner, data)
	h.mu.Lock()
	defer h.mu.Unlock()
	z := &h.briefZone
	if epoch == 0 || z.epoch != epoch || z.owner != owner || h.tokenLocked(row.ID) != token {
		return
	}
	current := *pref
	if saved, ok := z.latest[key]; ok && saved.Rev >= current.Rev {
		current = saved
	}
	if _, err := time.LoadLocation(current.TimeZone); err != nil {
		return
	}
	if z.latest == nil {
		z.latest = make(map[string]factory.PersonTimeZone)
	}
	z.latest[key] = current
	_ = automation.SaveBriefZone(automationsRoot(), automation.BriefZone{Owner: owner, Zone: current.TimeZone})
	if read {
		*pref = current
	}
}

func briefZoneProfileKey(origin, owner string, data []byte) string {
	var member struct{ Handle string }
	if json.Unmarshal(data, &member) == nil && member.Handle != "" {
		return origin + "\x00" + member.Handle
	}
	return owner
}

// SR4 writes set an absolute preference. A definite 412 permits one refetch
// and retry with the confirmed revision and the same requested preference.
func (h *appFactoryHub) retryBriefZone(r *http.Request, row appFactoryRow, token string, epoch *uint64) (*http.Request, bool) {
	reply, err := h.send(r.Context(), row.URL, token, http.MethodGet, "/v1/me/time-zone", nil, appFactorySmall, nil)
	var fresh struct{ Rev *int }
	if err != nil || reply.status != http.StatusOK || json.Unmarshal(reply.body, &fresh) != nil || fresh.Rev == nil || *fresh.Rev < 0 || r.GetBody == nil {
		return nil, false
	}
	body, err := r.GetBody()
	if err != nil {
		return nil, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	z := &h.briefZone
	owner := briefZoneOwner(row.ID, token)
	if *epoch == 0 || z.epoch != *epoch || z.owner != owner || h.tokenLocked(row.ID) != token {
		body.Close()
		return nil, false
	}
	key := briefZoneProfileKey(row.URL, owner, reply.body)
	if z.latest[key].Rev > *fresh.Rev {
		delete(z.latest, key)
		z.epoch++
		*epoch = z.epoch
	}
	retry := r.Clone(r.Context())
	retry.Body = body
	retry.Header.Set("If-Match", strconv.Itoa(*fresh.Rev))
	return retry, true
}

// The hub lock also guards credential removal, so an old response cannot
// restore the dropped selection.
func (h *appFactoryHub) dropBriefZoneLocked(id, token string) {
	if token == "" {
		return
	}
	owner := briefZoneOwner(id, token)
	if h.briefZone.owner == owner {
		h.briefZone.owner = ""
		h.briefZone.epoch++
	}
	if automation.ReadBriefZone(automationsRoot()).Owner == owner {
		_ = automation.SaveBriefZone(automationsRoot(), automation.BriefZone{})
	}
}
