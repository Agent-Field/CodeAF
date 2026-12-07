package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestChatMessageCountCountsOnlyMessages(t *testing.T) {
	entries := []api.AgentEntry{
		{Kind: api.AgentEntryPerson}, {Kind: api.AgentEntryStep}, {Kind: api.AgentEntryAgent},
		{Kind: api.AgentEntryNote}, {Kind: api.AgentEntryCards}, {Kind: api.AgentEntryPerson},
	}
	if got := chatMessageCount(entries); got != 3 {
		t.Fatalf("chatMessageCount = %d, want 3", got)
	}
}
