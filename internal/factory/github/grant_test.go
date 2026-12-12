package github

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadGrantIsPrivateAndNeverBecomesAWriteToken(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	profile := t.TempDir()
	path := GrantPath(filepath.Join(profile, "tokens.json"))
	grant := ReadGrant{Token: "app-read-token", Login: "owner", GrantedAt: time.Now().UTC()}
	if err := SaveReadGrant(path, grant); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadReadGrant(path); err != nil || got != grant {
		t.Fatalf("grant: %+v %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("private: %v %v", info, err)
	}
	if token, via, err := ReadTokenAt(context.Background(), profile, path); err != nil || token != grant.Token || via != "grant" {
		t.Fatalf("read: %q %q %v", token, via, err)
	}
	if token, _ := TokenAt(context.Background(), profile); token != "" {
		t.Fatal("read grant escaped to write resolver")
	}
	for _, variable := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		t.Setenv(variable, "host-override")
		if token, via, err := ReadTokenAt(context.Background(), profile, path); err != nil || token != "host-override" || via != "env" {
			t.Fatalf("override: %q %q %v", token, via, err)
		}
	}
}

func TestSharedGrantRefreshDeadline(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	path := GrantPath(filepath.Join(t.TempDir(), "tokens.json"))
	now := time.Now()
	grant := ReadGrant{Token: "fixture", Refresh: "fixture-refresh", ClientID: "client", SessionID: "session", Login: "owner", GrantedAt: now.Add(-time.Hour), Expires: now.Add(time.Minute), RefreshExpires: now.Add(-time.Second)}
	if err := SaveReadGrant(path, grant); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		token, via, err := ReadTokenAt(context.Background(), "", path)
		if err != ErrGrantExpired || token != "" || via != ViaSharedApp {
			t.Fatal("expired reader was not stopped")
		}
	}
	saved, err := LoadReadGrant(path)
	if err != nil || !saved.Expired || saved.Token != "" || saved.Refresh != "" || saved.Login != "owner" {
		t.Fatal("expiry receipt lost or credentials retained")
	}
}
