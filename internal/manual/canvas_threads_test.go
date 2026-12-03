package manual

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// WHO MAY RESOLVE A CANVAS COMMENT THREAD IS IN THE MANUAL, IN THE WORDS A
// PERSON IS REFUSED WITH. An organization's canvas refuses someone who holds
// only Comment when they resolve another person's thread, and refuses a reply
// to a resolved thread. Only Afi's side of that was written down, so a person
// who pasted either sentence found nothing. Each question reaches the section
// that answers it, and the section quotes both sentences as the server sends
// them.
func TestCanvasCommentThreadRulesReachTheirSection(t *testing.T) {
	const page, heading = "workstream-files", "comment on an organization canvas"
	for _, ask := range []struct {
		question string
		says     []string
	}{
		{"who can resolve a comment thread on an organization canvas", []string{"Anyone who can change the canvas (edit or full) can resolve any thread", "only Comment can resolve a thread they started"}},
		{"Only whoever started this thread, or someone who can change the canvas, can resolve it.", []string{"`Only whoever started this thread, or someone who can change the canvas, can resolve it.`"}},
		{"This comment thread is resolved.", []string{"`This comment thread is resolved.`", "A resolved thread takes no more replies"}},
		{"can I reply to a resolved comment thread on a canvas", []string{"A resolved thread takes no more replies", "pin a new comment"}},
	} {
		var body string
		for _, section := range Chat().Search(ask.question, DefaultResults) {
			if section.Page == page && strings.HasPrefix(section.Title, heading) {
				body = section.Body
			}
		}
		if body == "" {
			t.Errorf("%q does not reach the section on canvas comment threads", ask.question)
			continue
		}
		for _, needle := range ask.says {
			if !strings.Contains(body, needle) {
				t.Errorf("%q reached the section, which does not say %q", ask.question, needle)
			}
		}
	}
	// The section stands alone in one read.
	for _, section := range Chat().Sections() {
		if section.Page == page && strings.HasPrefix(section.Title, heading) {
			if size := utf8.RuneCountInString(section.Title) + utf8.RuneCountInString(section.Body); size > 2000 {
				t.Errorf("the section has %d characters, want at most 2000", size)
			}
			return
		}
	}
	t.Error("the manual has no section on canvas comment threads")
}
