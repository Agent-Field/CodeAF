package session

import (
	"sync"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// WHEN A MESSAGE WAS WRITTEN IS A FACT OF ITS LINE.
//
// Every journal line carries the instant it was written, and a page that reads
// a conversation back wants that instant on each row: a reply that came an hour
// after the question should not claim the question's minute. The message itself
// has no clock, so the instant is kept beside it, keyed the way the
// presentation marks are, by the message's own first part.
//
// A message the file never stamped, and a message a compaction pass rebuilt,
// answers the zero time, which a surface reads as "not known".

// stampIndex is when each message's line was written.
type stampIndex struct {
	mu sync.Mutex
	at map[any]time.Time
	// thought is how long the model thought before each assistant message, in
	// milliseconds, off the same line ([provider.MessageReasoning.ThinkingMS]).
	thought map[any]int64
}

// stampKey is the message's identity for the index: its first part, or its
// first call when it carries no words, and nil when it carries neither.
func stampKey(message ai.Message) any {
	switch {
	case len(message.Content) > 0:
		return &message.Content[0]
	case len(message.ToolCalls) > 0:
		return &message.ToolCalls[0]
	}
	return nil
}

// remember records when the message was written. A zero instant is not kept.
func (s *stampIndex) remember(message ai.Message, at time.Time) {
	key := stampKey(message)
	if s == nil || key == nil || at.IsZero() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at == nil {
		s.at = make(map[any]time.Time)
	}
	s.at[key] = at
}

// rememberThought records how long the model thought before the message. No
// thinking is not kept.
func (s *stampIndex) rememberThought(message ai.Message, ms int64) {
	key := stampKey(message)
	if s == nil || key == nil || ms <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.thought == nil {
		s.thought = make(map[any]int64)
	}
	s.thought[key] = ms
}

// thoughtOf answers how long the model thought before the message, or zero.
func (s *stampIndex) thoughtOf(message ai.Message) int64 {
	key := stampKey(message)
	if s == nil || key == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.thought[key]
}

// of answers when the message was written, or the zero time.
func (s *stampIndex) of(message ai.Message) time.Time {
	key := stampKey(message)
	if s == nil || key == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.at[key]
}

// retain keeps only the instants of messages something still holds. Like a
// presentation mark, a stamp's key holds the message's whole part array alive;
// keeping stamps for folded or rewound messages would keep their words too.
func (s *stampIndex) retain(live ...[]ai.Message) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.at) == 0 && len(s.thought) == 0 {
		return
	}
	kept := make(map[any]time.Time)
	var thought map[any]int64
	for _, messages := range live {
		for index := range messages {
			if key := stampKey(messages[index]); key != nil {
				if at, ok := s.at[key]; ok {
					kept[key] = at
				}
				if ms, ok := s.thought[key]; ok {
					if thought == nil {
						thought = make(map[any]int64)
					}
					thought[key] = ms
				}
			}
		}
	}
	s.at, s.thought = kept, thought
}

// retainStamps follows the live transcript and its queues at the same boundaries
// as the presentation index, after any departing region has been shaped.
func (s *sessionFile) retainStamps(live ...[]ai.Message) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stamps.retain(live...)
}

// rememberStamp puts back the instant a message was written, for a message a
// boundary let go of and an undo is handing back ([Agent.UndoRewind]): the
// stamps field is read under the file's lock everywhere else.
func (s *sessionFile) rememberStamp(message ai.Message, at time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stamps == nil {
		s.stamps = &stampIndex{}
	}
	stamps := s.stamps
	s.mu.Unlock()
	stamps.remember(message, at)
}

// shareStamp gives `to` the instant `from`'s line was written, for the two
// copies one person's message can have: the journal stamps the copy it wrote,
// and the transcript holds the copy the model reads, which is a different
// message whenever the session wrote beside the words ([userMessage.journaled]:
// a skills block, a plan digest, a mention's digest). Without it the
// transcript's row answers the zero time until the next resume replays the
// journal's copy. A `from` the file never stamped leaves `to` as it was, and a
// message that is its own journaled copy has nothing to share.
func (s *sessionFile) shareStamp(from, to ai.Message) {
	if s == nil || stampKey(from) == stampKey(to) {
		return
	}
	if at := s.written(from); !at.IsZero() {
		s.rememberStamp(to, at)
	}
}

// rememberThought puts back how long the model thought before a message an
// undo is handing back, beside its instant ([sessionFile.rememberStamp]).
func (s *sessionFile) rememberThought(message ai.Message, ms int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.stamps == nil {
		s.stamps = &stampIndex{}
	}
	stamps := s.stamps
	s.mu.Unlock()
	stamps.rememberThought(message, ms)
}

// lineInstant reads a journal line's own timestamp, and the zero time for a
// line that has none or one this build cannot read.
func lineInstant(text string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return at
}

// written is when the message's line was written, through a journal that may
// be nil.
func (s *sessionFile) written(message ai.Message) time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	stamps := s.stamps
	s.mu.Unlock()
	return stamps.of(message)
}

// thought is how long the model thought before the message, through a
// journal that may be nil.
func (s *sessionFile) thought(message ai.Message) int64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	stamps := s.stamps
	s.mu.Unlock()
	return stamps.thoughtOf(message)
}
