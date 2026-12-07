package main

import (
	"os/user"
	"testing"
)

func TestSettingsYouNamesTheComputerAccount(t *testing.T) {
	for _, tc := range []struct {
		account    user.User
		name, from string
	}{
		{user.User{Name: "Santosh Kumar,,,", Username: "santosh"}, "Santosh Kumar", "account_name"},
		{user.User{Username: `ACME\maya`}, "maya", "login"},
	} {
		got := settingsYou(&tc.account)
		if got == nil || got.Name != tc.name || got.Source != tc.from {
			t.Fatalf("settingsYou(%+v) = %+v", tc.account, got)
		}
	}
	if settingsYou(&user.User{}) != nil {
		t.Fatal("an account with no name or login named someone")
	}
}
