package worker

import (
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorythread "github.com/Agent-Field/codeaf/internal/factory/thread"
)

// ── A STEP'S FINISHED ROUNDS, SENT TO THE FACTORY ─────────────────────────
//
// A step's chat is a file on this machine, so a factory elsewhere could show
// only the manager's thread. A factory that admits them
// (api.ReportAdmits.StepConversations) is sent each finished round's
// conversation once the round has a line on its step (a round has a line only
// after it ends), at most [factory.StepConversationsPerReport] a report; the
// rest ride the next. A round is marked sent only when the report carrying it
// is acknowledged, so an unanswered report sends it again and the factory
// keeps the round once.

func conversationKey(step string, round int) string {
	return step + "\x00" + strconv.Itoa(round)
}

// owedConversations reads the finished rounds of cur's steps that this lease
// has not yet had acknowledged, oldest step first, at most
// [factory.StepConversationsPerReport]. A round whose chat is not on this
// machine (it ran elsewhere before the job moved here) has nothing to send and
// is marked as such. more says rounds are still owed beyond the ones returned.
func (j *job) owedConversations(cur factory.Item) (out []factory.StepConversation, keys []string, more bool) {
	if !j.admits.StepConversations || j.threadOnly {
		return nil, nil, false
	}
	if j.conversed == nil {
		j.conversed = map[string]bool{}
	}
	for _, ph := range factory.AllPhases(cur) {
		for _, r := range ph.Rounds {
			chat := strings.TrimSpace(r.Chat)
			key := conversationKey(ph.Name, r.Round)
			if chat == "" || r.Round < 1 || j.conversed[key] {
				continue
			}
			if len(out) == factory.StepConversationsPerReport {
				return out, keys, true
			}
			c := factorythread.ReadStep(chat, ph.Name, r.Round)
			if len(c.Entries) == 0 {
				j.conversed[key] = true
				continue
			}
			out, keys = append(out, c), append(keys, key)
		}
	}
	return out, keys, false
}
