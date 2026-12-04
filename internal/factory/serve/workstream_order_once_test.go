package serve

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// "REMIND ME IN ONE MINUTE" IS ONE MOMENT, NEVER A DAILY REPEAT. The desk's
// Afi drafts an organization's reminder switched off ("in 1m") and the person
// switches it on from the card in the chat. Switched on within its minute it
// keeps that one moment (no "every"), even on a server that cannot run Afi; it
// fires once and is then off. Switched on after its moment, it is refused in
// plain words instead of being moved to the same time tomorrow.
func TestAReminderDraftedOffIsOneMomentWhenSwitchedOn(t *testing.T) {
	o, path := taskOrg(t, "edit")
	now := time.Now().UTC().Truncate(time.Second)
	o.h.config.Now = func() time.Time { return now }
	off, on := false, true
	var made api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindReminder, When: "in 1m",
		Says: "Make tea.", On: &off}, 201, &made)
	if made.On || made.Kind != factory.OrderKindReminder || made.At == "" || made.Every != "" || made.Next != "" {
		t.Fatalf("the drafted reminder = %+v", made)
	}
	if strings.Contains(strings.ToLower(made.When), "every") {
		t.Fatalf("a one-minute reminder reads %q", made.When)
	}
	var switched api.WorkstreamOrder
	o.do(t, "santosh", "PATCH", path+"/orders/"+made.ID, made.Rev, factory.WorkstreamOrderPatch{On: &on}, 200, &switched)
	if !switched.On || switched.Next == "" || switched.Every != "" || switched.At != made.At {
		t.Fatalf("the reminder switched on = %+v", switched)
	}
	if next, err := time.Parse(time.RFC3339, switched.Next); err != nil || !next.Equal(now.Add(time.Minute)) {
		t.Fatalf("it next says at %q, not within its minute", switched.Next)
	}
	now = now.Add(2 * time.Minute)
	o.h.runDueOrders(now)
	var list api.WorkstreamOrders
	o.do(t, "santosh", "GET", path+"/orders", -1, nil, 200, &list)
	if len(list.Orders) != 1 || list.Orders[0].On || list.Orders[0].Runs != 1 || list.Orders[0].Next != "" {
		t.Fatalf("a fired one-minute reminder = %+v", list.Orders)
	}

	// A second draft whose minute is gone by the time it is switched on.
	var late api.WorkstreamOrder
	o.do(t, "santosh", "POST", path+"/orders", -1, api.WorkstreamOrderNew{Kind: factory.OrderKindReminder,
		When: "in 1m", Says: "Make tea.", On: &off}, 201, &late)
	now = now.Add(2 * time.Minute)
	var refused struct {
		Error string `json:"error"`
	}
	o.do(t, "santosh", "PATCH", path+"/orders/"+late.ID, late.Rev, factory.WorkstreamOrderPatch{On: &on}, 422, &refused)
	if !strings.Contains(refused.Error, "moment has passed") {
		t.Fatalf("a passed moment was switched on, or refused with %q", refused.Error)
	}
}
