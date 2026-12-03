package brain

import (
	"context"
	"errors"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Discussed reports whether the thread was discussed in the home chat: the
// person quoted it there (its live card is marked) or wrote on it. The
// runner's home gate reads it (run.Discusser): a discussed thread's later
// changes keep coming back to the home chat.
func (b *Brain) Discussed(ctx context.Context, scope ab.Scope, threadID string) (bool, error) {
	t, err := b.thread(ctx, scope, threadID)
	if err != nil {
		return false, err
	}
	chat, err := b.st.HomeChat(ctx, scope)
	if err != nil {
		return false, err
	}
	card, err := b.st.LiveCard(ctx, scope, chat.ID, t.ID)
	switch {
	case err == nil && card.Discussed:
		return true, nil
	case err != nil && !errors.Is(err, store.ErrNotFound):
		return false, err
	}
	posts, err := b.st.Posts(ctx, scope, t.ID, 0, 0)
	if err != nil {
		return false, err
	}
	for _, p := range posts {
		if p.Author == ab.AuthorMe {
			return true, nil
		}
	}
	return false, nil
}
