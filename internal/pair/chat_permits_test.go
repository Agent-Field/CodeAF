package pair

import (
	"path/filepath"
	"testing"
)

func TestChatShareAdmitsOneChatOnlyAndTypingImpliesWatching(t *testing.T) {
	book := PermitsAt(filepath.Join(t.TempDir(), "permits.json"))
	yes, no := true, false
	if err := book.SetChat("me", "laptop", "chat-a", nil, &yes); err != nil {
		t.Fatal(err)
	}
	if p := book.ChatFor("me", "laptop", "chat-a"); !p.Watch || !p.Drive {
		t.Fatalf("chat-a = %+v", p)
	}
	if p := book.ChatFor("me", "laptop", "chat-b"); p.Watch || p.Drive {
		t.Fatalf("chat-b leaked: %+v", p)
	}
	if p := book.ChatFor("someone-else", "laptop", "chat-a"); p.Watch {
		t.Fatal("a foreign identity read the share")
	}
	if !book.ChatShared("me", "laptop") || !book.ChatTypes("me", "laptop") {
		t.Fatal("share not seen")
	}
	if err := book.SetChat("me", "laptop", "chat-a", &no, nil); err != nil {
		t.Fatal(err)
	}
	if book.ChatShared("me", "laptop") {
		t.Fatal("watch off kept the share")
	}
	_ = book.SetChat("me", "laptop", "chat-a", &yes, nil)
	if err := book.Forget("laptop"); err != nil {
		t.Fatal(err)
	}
	if len(book.ChatShares("me", "chat-a")) != 0 {
		t.Fatal("forgetting the device kept its shares")
	}
}
