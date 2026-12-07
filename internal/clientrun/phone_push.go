package clientrun

import (
	"context"
	"time"

	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/phonepush"
)

func (r *Runner) phonePushRequest(c Client, request clientproto.LiveRequest, watch bool) (any, string) {
	if r.phonePush == nil {
		return nil, "unavailable"
	}
	var err error
	switch request.Method {
	case "phone.push.revoke":
		if strictJSON(request.Params, &struct{}{}) != nil {
			return nil, "bad_call"
		}
		err = r.phonePush.Revoke(c.ID)
	case "phone.push.register":
		if !watch {
			return nil, "watch_denied"
		}
		if !allowsLiveRead(c, "phone.changes") {
			return nil, "method_denied"
		}
		var registration phonepush.Registration
		if strictJSON(request.Params, &registration) != nil || !registration.Valid() || registration.QuietUntil.After(r.cfg.Now().Add(30*24*time.Hour)) {
			return nil, "bad_call"
		}
		err = r.phonePush.Register(c.ID, registration)
		r.Changed()
	}
	if err != nil {
		return nil, "failed"
	}
	return map[string]int{"v": phonepush.Version}, ""
}

func (r *Runner) pushPhoneRound(ctx context.Context, c Client, listing directory.Listing) {
	if r.phonePush == nil || r.cfg.Engine == nil || !r.phonePush.Registered(c.ID) {
		return
	}
	watch, _ := r.permits(c.ID)
	if !watch || !allowsLiveRead(c, "phone.changes") {
		return
	}
	rows, reason := r.personalPhoneRows(c, listing)
	if reason != "" {
		return
	}
	pushCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := r.phonePush.Reconcile(pushCtx, c.ID, rows, r.cfg.Now()); err != nil {
		r.logf("phone push: %v", err)
	}
}
