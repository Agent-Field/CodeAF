package teams

// IsMessage says whether an entry is something one party said to another (a
// note, a directive, the person speaking, a question or its answer), as
// opposed to an event, a start or stop, or the crew's own bookkeeping.
func IsMessage(kind string) bool {
	switch kind {
	case KindNote, KindDirective, KindYou, KindQuestion, KindAnswer:
		return true
	}
	return false
}

// CountMessages is how many messages the crew's retained log holds. A log
// that has rotated past its oldest lines counts only what it still keeps.
func CountMessages(profileDir, teamID string) (int, error) {
	all, err := ReadTraffic(profileDir, teamID, "", 0)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range all {
		if IsMessage(e.Kind) {
			n++
		}
	}
	return n, nil
}
