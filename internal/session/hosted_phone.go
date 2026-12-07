package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// The session's ordinary presence beat already knows which question the
// conversation is waiting on, including when every window is closed. Mirror
// just its heading and identity for the host. The full card stays on the wire.
func (d *presenceDesk) writeHostedQuestion(snapshot SessionPresence) {
	if d.hostedPhoneDir == "" {
		return
	}
	path := filepath.Join(d.hostedPhoneDir, "question.json")
	q := snapshot.Question
	if !snapshot.NeedsPerson() || q.Kind != QuestionAsk || q.ID == 0 || q.Text == "" {
		if d.hostedQuestionPresent {
			err := os.Remove(path)
			d.hostedQuestionPresent = err != nil && !errors.Is(err, os.ErrNotExist)
		}
		return
	}
	title := []rune(q.Text)
	raw, err := json.Marshal(struct {
		ID        uint64    `json:"id"`
		Title     string    `json:"title"`
		At        time.Time `json:"at"`
		PID       int       `json:"pid"`
		UpdatedAt time.Time `json:"updated_at"`
	}{q.ID, string(title[:min(len(title), 240)]), q.Asked, snapshot.PID, snapshot.UpdatedAt})
	// The host owns the enclosing directory. Its group is this chat's isolated
	// UID, so only this chat and its supervisor can reach the file.
	if err == nil && writePresenceFile(path, raw, 0o644) {
		d.hostedQuestionPresent = true
	}
}

// The chat may finish naming itself after its last wire disconnects. Keep the
// latest title in the same private directory so a suspended chat can list it.
func (d *presenceDesk) writeHostedTitle() {
	title := []rune(d.agent.Title())
	name := string(title[:min(len(title), 200)])
	if name != "" && name != d.hostedTitle &&
		writePresenceFile(filepath.Join(d.hostedPhoneDir, "title"), []byte(name), 0o644) {
		d.hostedTitle = name
	}
}
