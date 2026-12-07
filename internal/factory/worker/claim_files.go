package worker

import (
	"context"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A CLAIM'S FILES TRAVEL BEFORE THE REPORT THAT NAMES THEM ───────────────
//
// A step's door keeps the bytes of the files its claims name in the runner's
// own store ([factory.ClaimFile]), on this machine. The factory keeps a
// report's file only when it holds the bytes, and a report is bounded to
// 1 MiB, so each file is handed over on its own, under the lease, before the
// report that names it is prepared. The report then names only files the
// factory holds: one whose bytes are gone here, or that the factory refused,
// or that could not be sent in [handOverTriesMost] tries, is left off the
// claim rather than named with nothing behind it.

// handOverTriesMost bounds the flushes a file that cannot be sent holds its
// report back, so a factory that will not take it never stops delivery.
const handOverTriesMost = 3

// handOverTimeout bounds one file's hand-over. A file is up to 8 MB, far
// more than a report, and the lease's heartbeat goes on beside it.
const handOverTimeout = 30 * time.Second

// handOverClaimFiles hands the factory every file report's claims name that
// this lease has not handed over, then leaves on report only the files the
// factory holds. lost says the lease is gone; later says a file could not be
// sent this time, and the report waits for the next flush.
func (j *job) handOverClaimFiles(ctx context.Context, report *factory.RunReport) (lost, later bool) {
	if j.handedOver == nil {
		j.handedOver, j.handOverTries = map[string]bool{}, map[string]int{}
	}
	for _, id := range factory.ClaimFileIDs(*report) {
		if j.handedOver[id] || j.handOverTries[id] >= handOverTriesMost || !factory.ValidClaimFileID(id) {
			continue
		}
		data, found, err := j.o.Mirror.ClaimFileData(j.id, id)
		if err != nil || !found {
			j.handOverTries[id] = handOverTriesMost
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, handOverTimeout)
		err = j.w.PutClaimFile(sendCtx, j.lease, id, data)
		cancel()
		switch {
		case err == nil:
			j.handedOver[id] = true
		case j.lostLease(err):
			return true, false
		case reportRetryable(err):
			j.handOverTries[id]++
			if j.handOverTries[id] < handOverTriesMost {
				later = true
			}
		default:
			j.handOverTries[id] = handOverTriesMost
		}
	}
	if later {
		return false, true
	}
	factory.KeepHeldClaimFiles(report, func(id string) bool { return j.handedOver[id] })
	return false, false
}
