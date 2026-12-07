// Package afibrain is Afi's proactive brain: Signals → Topics → Asks/Results.
//
// Afi talks to you like a chief of staff: a morning brief, short timely
// updates, answers when you ask. Behind every message is a Topic that holds
// the current truth, so Afi never repeats a stale fact, never re-asks, and can
// always say where things stand. A Signal (mail, calendar change, chat, job
// event) updates a Topic in place: a new value in one of the Topic's slots
// supersedes the old one, which moves to the Topic's history. A deterministic
// policy (package policy) decides whether Afi acts, asks, tells, skips or
// pings, under an attention budget; package voice keeps prose human and brief
// and typed rows terse, and both free of superseded facts.
//
// The same runtime serves personal Afi, org Afi, project agents, Factory job
// updates and the notifications center. New sources and new topic kinds plug
// in through Register* without touching the core.
//
// Design: AFI-ARCHITECTURE.md (design2). The model proposes; the policy disposes.
package afibrain
