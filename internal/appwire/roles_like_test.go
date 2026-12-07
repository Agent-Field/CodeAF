package appwire

import "testing"

// "USED 4 TIMES LIKE THIS" counts the person's own chats set up like the
// given one: the same model in the same folder. Chats an agent, an app or the
// factory started are not the person's use, and a chat with no model yet is
// like nothing.
func TestChatsLikeAChatCountTheSamePersonsSameSetup(t *testing.T) {
	given := Agent{ID: "c1", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/api"}
	all := []Agent{
		given,
		{ID: "c2", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/api/", CreatedBy: "person"},
		{ID: "c3", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/api", State: StateArchived},
		{ID: "c4", Model: "other/model", Workspace: "/w/api"},
		{ID: "c5", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/web"},
		{ID: "c6", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/api", CreatedBy: "agent_x"},
		{ID: "c7", Model: "deepseek/deepseek-v4.1-flash", Workspace: "/w/api", FactoryOwned: true},
	}
	got, ok := CountChatsLike("c1", all)
	if !ok || got.Count != 3 || got.Model != given.Model || got.Workspace != "/w/api" {
		t.Fatalf("chats like c1 = %+v, %v; want 3 (c1, c2, c3)", got, ok)
	}
	if _, ok := CountChatsLike("nope", all); ok {
		t.Fatal("an unknown chat was counted")
	}
	if got, _ := CountChatsLike("x", []Agent{{ID: "x", Workspace: "/w/api"}, {ID: "y", Workspace: "/w/api"}}); got.Count != 0 {
		t.Fatalf("a chat with no model is like %d chats", got.Count)
	}
}
