// Package afibrain is Afi's proactive brain: Signals → Topics → Asks/Results.
//
// Afi's output is a small set of stateful Topics, never an append-only log of
// messages. A Signal (mail, calendar change, chat, job event) updates a Topic
// in place: a new value in one of the Topic's slots supersedes the old one,
// which moves to the Topic's history and is never repeated. A deterministic
// policy (package policy) decides whether Afi acts, asks, tells, skips or
// pings, under an attention budget; a composer contract (package voice) keeps
// every line short, a delta, and free of superseded facts.
//
// The same runtime serves personal Afi, org Afi, project agents, Factory job
// updates and the notifications center. New sources and new topic kinds plug
// in through Register* without touching the core.
//
// Design: AFI-ARCHITECTURE.md (design2). The model proposes; the policy disposes.
package afibrain
