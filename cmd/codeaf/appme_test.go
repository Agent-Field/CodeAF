package main

import (
	"context"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestPersonalKnowsItsGitHubHandle(t *testing.T) {
	was := appGitHubLink
	t.Cleanup(func() { appGitHubLink = was })
	appGitHubLink = func(context.Context, string) (factory.GitHubLink, error) {
		return factory.GitHubLink{Login: "Santosh", Via: factory.ViaGH}, nil
	}
	me, err := (&appBackend{profileDir: t.TempDir()}).Me()
	if err != nil || me.Handle != "santosh" || me.Via != factory.ViaGH {
		t.Fatalf("me: %+v %v", me, err)
	}
}

func TestPersonalWithoutGitHubHasNoHandle(t *testing.T) {
	was := appGitHubLink
	t.Cleanup(func() { appGitHubLink = was })
	appGitHubLink = func(context.Context, string) (factory.GitHubLink, error) { return factory.GitHubLink{}, nil }
	me, err := (&appBackend{profileDir: t.TempDir()}).Me()
	if err != nil || me.Handle != "" || me.Via != "" {
		t.Fatalf("me: %+v %v", me, err)
	}
}
