package factory

import (
	"errors"
	"strings"
	"time"
)

// ScheduledStart is a person's start of a Backlog job made in advance: at At
// the factory starts the job as By would have ([intake.Intake.GoAheads]),
// once, and the schedule is spent. Label is the person's own words for it
// ("weekly tidy"); the factory repeats nothing by it.
type ScheduledStart struct {
	At    time.Time `json:"at"`
	Label string    `json:"label,omitempty"`
	By    string    `json:"by"`
	SetAt time.Time `json:"set_at"`
}

// The bounds of a scheduled start.
const (
	ScheduledStartLabelMost = 80
	ScheduledStartFarthest  = 366 * 24 * time.Hour
)

// CheckScheduledStart refuses a start time that is not ahead of now, or
// further than [ScheduledStartFarthest], and a label that is not one line of
// at most [ScheduledStartLabelMost] bytes. It answers the label trimmed.
func CheckScheduledStart(at time.Time, label string, now time.Time) (string, error) {
	if !at.After(now) {
		return "", errors.New("at must be later than now")
	}
	if at.Sub(now) > ScheduledStartFarthest {
		return "", errors.New("at must be within a year")
	}
	label = strings.TrimSpace(label)
	if len(label) > ScheduledStartLabelMost || strings.ContainsAny(label, "\r\n") {
		return "", errors.New("label is one line of at most 80 bytes")
	}
	return label, nil
}
