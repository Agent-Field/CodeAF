// Package brain is the Afi brain's read and act facade: the code behind
// every afi.* app method (wire.Brain) and the home chat writer
// (wire.HomeWriter). It builds rows only from the pure packages (home,
// channels, voice) over the brain store and the Topic service, and it never
// loosens an engine rule: every act takes the expected revision, every read
// stays inside the caller's scope, and model spend goes only through the
// quoted Completer.
//
// Design: AFI-ARCHITECTURE.md §1 "Channels and threads (option C)", "The
// right-hand desk hosts threads", "The home chat", §7 and §11; the wire
// contract is AFI-BRAIN-WIRE.md.
package brain
