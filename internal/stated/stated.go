// Package stated marks the errors whose words were written for a person: a
// refusal codeaf states itself, such as the day's crew cap. Only those words
// are persisted where a person reads a failure (a job's log, its brief, a
// handoff); any other error is said there by its typed generic reason, and
// its own text goes to the logs only, because an upstream error can carry a
// provider's raw body, a path or a token.
package stated

import "errors"

// Reason is an error with words written for a person.
type Reason interface {
	error
	Stated() string
}

// Words is the first stated reason in err's chain, and whether there is one.
func Words(err error) (string, bool) {
	var r Reason
	if err == nil || !errors.As(err, &r) {
		return "", false
	}
	return r.Stated(), true
}

// New is a stated reason with words and no cause.
func New(words string) error { return said{words: words} }

// Wrap is a stated reason with words over cause: errors.Is still finds cause.
func Wrap(words string, cause error) error { return said{words: words, cause: cause} }

type said struct {
	words string
	cause error
}

func (s said) Error() string  { return s.words }
func (s said) Stated() string { return s.words }
func (s said) Unwrap() error  { return s.cause }
