package main

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// A role keeps the newest started chats, oldest dropped first.
func TestARoleKeepsItsNewestStartedChats(t *testing.T) {
	var list []appwire.RoleChat
	for i := 0; i < appwire.RoleChatsMost+3; i++ {
		list = appendRoleChat(list, appwire.RoleChat{Agent: string(rune('a' + i%26)), At: time.Unix(int64(i), 0)})
	}
	if len(list) != appwire.RoleChatsMost || list[0].At.Unix() != 3 || list[len(list)-1].At.Unix() != int64(appwire.RoleChatsMost+2) {
		t.Fatalf("kept %d, first %v, last %v", len(list), list[0].At, list[len(list)-1].At)
	}
}
