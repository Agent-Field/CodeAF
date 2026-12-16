package remote

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Agent-Field/codeaf/internal/session"
)

// ── THE CONVERSATION'S POSTURE ON THE TOOL GATE, ACROSS THE WIRE ────────────
//
// internal/session holds the posture and its door (approvalposture.go), and
// this file is effort.go's shape one dial over: a hosted conversation gets the
// approvals chip, the chord and the command, on the machine the conversation
// runs on — which is the only machine whose gate they could honestly move.
//
// THE READ A FRAME TAKES IS NOT A CALL. The posture is drawn on the seam beside
// the rung on every repaint, so it rides the fact set the engine states unasked
// ([session.Facts.Approval], replica.go) and this end answers from memory. The
// two calls below happen on a KEYSTROKE and never on a frame.
//
// AND THE CAPABILITY IS THE WELCOME'S TO ANSWER, for [Welcome.Effort]'s reason:
// every connection has these methods on it, and "" is what a far engine with no
// posture door answers as well as what a session with no gate answers. So
// [Welcome.Approval] says whether the far engine has the door, and a surface
// reads it before it offers to move anything ([Agent.ApprovalDial]). An engine
// too old to have it leaves the chip a reading of [Welcome.ApprovalMode] — the
// far machine's row, carried once — and the surface's doors say so.

// approvalDoor is the posture as an engine must have it to serve one: the
// slice of *session.Agent this file speaks to.
type approvalDoor interface {
	ApprovalDial() bool
	ResolvedApprovalPosture() string
	SetApprovalPosture(posture string) error
}

// approvalKnown is whether this engine has the whole door AND a gate behind
// it: an agent with the methods and no gate (a worker, a headless run) has no
// dial, exactly as it has none locally.
func approvalKnown(agent any) bool {
	door, ok := agent.(approvalDoor)
	return ok && door.ApprovalDial()
}

// standingApproval is what an untouched conversation on the far install opens
// at, read once at the door for [Welcome.StandingApproval]; "" where the
// engine has no gate.
func standingApproval(agent any) string {
	door, ok := agent.(interface{ StandingApprovalPosture() string })
	if !ok {
		return ""
	}
	return door.StandingApprovalPosture()
}

// standingApprovalResolution is the far install's standing posture and source,
// read once at the door for [Welcome.StandingApproval] and its origin fields.
func standingApprovalResolution(agent any) session.ApprovalResolution {
	if door, ok := agent.(interface {
		StandingApproval() session.ApprovalResolution
	}); ok {
		return door.StandingApproval()
	}
	return session.ApprovalResolution{Posture: standingApproval(agent)}
}

// ApprovalDial answers for THE MACHINE AT THE OTHER END, off what it said at
// the door.
func (a *Agent) ApprovalDial() bool { return a.c.Welcome().Approval }

// StandingApproval is the far install's standing posture and origin as the
// welcome carried them — a memory read, on [Agent.DefaultEffort]'s terms.
func (a *Agent) StandingApproval() session.ApprovalResolution {
	w := a.c.Welcome()
	return session.ApprovalResolution{
		Posture: w.StandingApproval,
		Source:  w.StandingApprovalSource,
		File:    w.StandingApprovalFile,
	}
}

// StandingApprovalPosture is the far install's standing word as the welcome
// carried it — a memory read, on [Agent.DefaultEffort]'s terms.
func (a *Agent) StandingApprovalPosture() string { return a.c.Welcome().StandingApproval }

// ResolvedApproval is the posture and source the far gate is standing at.
// IT IS A MEMORY READ, for [Agent.ResolvedApprovalPosture]'s reason.
func (a *Agent) ResolvedApproval() session.ApprovalResolution {
	f := a.c.facts.read()
	return session.ApprovalResolution{
		Posture: f.Approval,
		Source:  f.ApprovalSource,
		File:    f.ApprovalFile,
	}
}

// ResolvedApprovalPosture is the posture the far gate is standing at. IT IS A
// MEMORY READ, for [Agent.ResolvedEffort]'s reason: the seam draws it on every
// frame, and a View over --host issues zero far calls.
func (a *Agent) ResolvedApprovalPosture() string { return a.c.facts.read().Approval }

// SetApprovalPosture moves the far conversation's posture and says why not —
// the local door's contract exactly (internal/session's
// [session.Agent.SetApprovalPosture]), so the surface's one path from the
// chord, the press and the command cannot mean two things depending on which
// machine the conversation is on.
//
// IT READS THE RESOLVED POSTURE BACK BEFORE IT RETURNS, on
// [Agent.SetConversationEffort]'s terms: the caller says the new word in the
// very next statement, and the engine's own push is still on the wire.
func (a *Agent) SetApprovalPosture(posture string) error {
	if !a.ApprovalDial() {
		return errors.New("the engine this conversation runs on has no dial onto what runs without asking; update it and reconnect")
	}
	revBefore := a.c.facts.revision()
	payload, err := a.c.call(nil, MethodSetApproval, posture)
	if err != nil {
		return err
	}
	var refusal string
	_ = json.Unmarshal(payload, &refusal)
	if refusal != "" {
		return errors.New(refusal)
	}
	resolved := a.farResolvedApproval()
	res := session.ApprovalResolution{Posture: resolved}
	if strings.ToLower(strings.TrimSpace(posture)) == session.PostureAuto {
		w := a.c.Welcome()
		res.Source = w.StandingApprovalSource
		res.File = w.StandingApprovalFile
	} else {
		res.Source = session.ApprovalSourceConversation
	}
	a.c.facts.setApproval(revBefore, res)
	return nil
}

// farResolvedApproval asks the engine what the posture resolved to, once, on
// the keystroke that moved it — [Agent.farResolvedEffort]'s bargain.
func (a *Agent) farResolvedApproval() string {
	payload, err := a.c.call(nil, MethodResolvedApproval, nil)
	if err != nil {
		return ""
	}
	var posture string
	_ = json.Unmarshal(payload, &posture)
	return posture
}
