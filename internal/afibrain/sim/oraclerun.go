package sim

import (
	"sort"
	"strings"

	"github.com/Agent-Field/codeaf/internal/afibrain/eval"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// OracleModel is the model id an OracleRun records.
const OracleModel = "oracle"

// OracleRun is the run a perfect engine would produce: at each oracle it
// shows exactly the oracle's rows, threads, channels and pings, with every
// signal in its true thread. The eval scorer must give it full marks; the
// integrator can use it to check the wiring before a real replay.
func OracleRun(sc *eval.Scenario) eval.Run {
	r := eval.Run{Scenario: sc, ScenarioName: sc.Name, Model: OracleModel, SignalThread: map[string]string{}, ThreadIDs: map[string]string{}}
	for k := range sc.Keys() {
		r.ThreadIDs["key:"+k] = "id:" + k
	}
	for _, s := range sc.Signals {
		if s.Label.ThreadTruth != nil && *s.Label.ThreadTruth != "" {
			r.SignalThread[s.ID()] = "key:" + *s.Label.ThreadTruth
		}
	}
	placed := map[string]string{}
	for _, o := range sc.Oracles {
		for k, ch := range o.Placement {
			placed[k] = ch
		}
		cp := eval.Checkpoint{Name: o.Name, At: o.At, Threads: map[string]eval.ThreadSnap{}}
		row := func(k, state string) wire.ThreadRow {
			rw := wire.ThreadRow{ID: "id:" + k, Title: k, State: state, Dot: o.Dots[k], ChangedAt: o.At}
			if ch := placed[k]; ch != "" {
				rw.Channel = &wire.Ref{ID: "ch:" + ch, Name: ch}
			}
			return rw
		}
		for _, k := range o.NeedsYou {
			cp.Today.NeedsYou = append(cp.Today.NeedsYou, row(k, "waiting_you"))
		}
		for _, k := range o.Moving {
			cp.Today.Moving = append(cp.Today.Moving, row(k, firstState(o.Threads[k].State)))
		}
		for _, k := range o.StillOpen {
			cp.Today.StillOpen = append(cp.Today.StillOpen, row(k, "waiting_you"))
		}
		for k, th := range o.Threads {
			snap := eval.ThreadSnap{ID: "id:" + k, Key: "key:" + k, State: firstState(th.State), Slots: map[string]string{},
				Superseded: map[string][]string{}, Channel: placed[k]}
			for slot, v := range th.Slots {
				snap.Slots[slot] = v
			}
			for slot, vs := range th.Superseded {
				snap.Superseded[slot] = append([]string(nil), vs...)
			}
			if th.Follows != "" {
				snap.Follows = "id:" + th.Follows
			}
			cp.Threads[snap.ID] = snap
		}
		// A placed thread the oracle names no state for (quiet, not
		// recent) still sits in its channel.
		for k := range o.Placement {
			if _, ok := cp.Threads["id:"+k]; !ok {
				cp.Threads["id:"+k] = eval.ThreadSnap{ID: "id:" + k, Key: "key:" + k, Channel: placed[k]}
			}
		}
		for _, c := range o.Channels {
			cp.Channels = append(cp.Channels, wire.ChannelRow{ID: "ch:" + c, Name: c, Origin: "auto"})
		}
		r.Checkpoints = append(r.Checkpoints, cp)
	}
	var pings []string
	for id := range sc.PingOK() {
		pings = append(pings, id)
	}
	sort.Strings(pings)
	for _, id := range pings {
		s, _ := sc.SignalByID(id)
		r.Pings = append(r.Pings, eval.Ping{At: s.At, SignalID: id, ThreadID: "id:" + sc.Truth(id)})
	}
	return r
}

func firstState(s string) string {
	if s == "" || s == "open" {
		return "active"
	}
	st, _, _ := strings.Cut(s, "|")
	return st
}
