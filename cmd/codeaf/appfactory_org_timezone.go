package main

import (
	"fmt"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
)

type briefZoneOrdering struct {
	owner                                   string
	epoch, sequence, writeBarrier, lastRead uint64
}

type briefZoneRequest struct {
	epoch, sequence uint64
}

func briefZoneOwner(id, token string) string {
	return fmt.Sprintf("credential:%x", bearerDigest(id+"\x00"+token))
}

func (h *appFactoryHub) beginBriefZone(id, token string, write bool) briefZoneRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	z := &h.briefZone
	if h.tokenLocked(id) != token {
		return briefZoneRequest{}
	}
	if owner := briefZoneOwner(id, token); z.owner != owner {
		z.owner = owner
		z.epoch++
	}
	z.sequence++
	if write {
		z.writeBarrier = z.sequence
	}
	return briefZoneRequest{epoch: z.epoch, sequence: z.sequence}
}

// Order replies by their local request sequence, within the selected
// credential's epoch. Factory revisions belong to the Factory.
func (h *appFactoryHub) confirmBriefZone(id, token string, request briefZoneRequest, zone string, write bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	z := &h.briefZone
	owner := briefZoneOwner(id, token)
	if request.epoch != z.epoch || owner != z.owner || h.tokenLocked(id) != token ||
		request.sequence < z.writeBarrier || (!write && request.sequence <= z.lastRead) {
		return false
	}
	if write {
		// Fence out a GET that was issued while this PUT was in flight.
		z.sequence++
		z.writeBarrier = z.sequence
	} else {
		z.lastRead = request.sequence
	}
	if _, err := time.LoadLocation(zone); err == nil {
		_ = automation.SaveBriefZone(automationsRoot(), automation.BriefZone{Owner: owner, Zone: zone})
	}
	return true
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
