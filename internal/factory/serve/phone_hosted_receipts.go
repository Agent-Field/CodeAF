package serve

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"github.com/Agent-Field/codeaf/internal/remote"
)

// The host emits this result only for a call that settled the question. An
// empty acknowledgement also covers no-op answers and must not write history.
func hostedAskReceipt(journal phoneops.Journal, scope, chat string) func([]byte) {
	return func(line []byte) {
		if !bytes.Contains(line, []byte(remote.MethodQuestionResolve)) {
			return
		}
		var frame remote.Frame
		if json.Unmarshal(line, &frame) != nil || frame.Kind != "result" || frame.Method != remote.MethodQuestionResolve || frame.Error != "" {
			return
		}
		var ask remote.AnsweredAsk
		if json.Unmarshal(frame.Payload, &ask) != nil || ask.ID == 0 {
			return
		}
		subject := phonefeed.DisplayText(ask.Subject, 240)
		if subject == "" {
			subject = "Chat question"
		}
		id := fmt.Sprintf("%s/team-ask-%d", chat, ask.ID)
		// The ask counter belongs to a running agent and can restart. Include
		// the question's creation time so a new ask gets a new receipt.
		key := fmt.Sprintf("hosted-ask:%x", sha256.Sum256(fmt.Appendf(nil, "%s/%d", id, ask.Asked.UnixNano())))
		item := phoneops.Result{ID: id, Kind: "ask", Subject: subject, State: "accepted"}
		_, err := journal.ApplyTracked(scope, key, "phone.decide", frame.Payload, func() (phoneops.Result, error) {
			return phoneops.Result{Kind: item.Kind, Subject: item.Subject, State: item.State, Items: []phoneops.Result{item}}, nil
		})
		if err != nil {
			slog.Error("could not record hosted chat answer receipt", "chat", chat, "error", err)
		}
	}
}
