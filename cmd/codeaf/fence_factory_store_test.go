package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/stated"
)

// A FACTORY STEP'S FENCE CLOSES THE FACTORY'S STORE (live round 6): its
// worktree sits inside the store, and the store's records and the service's
// token beside it are not the step's to read. Its own worktree and the job
// areas stay open.
func TestAFactoryStepsFenceClosesTheFactoryStore(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	store := v3FactoryRoot()
	where := filepath.Join(store, "work", "7")
	if err := os.MkdirAll(where, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"7.json", "serve.json"} {
		if err := os.WriteFile(filepath.Join(store, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fence, err := factoryStepFence(where, home.Dir())
	if err != nil || fence == nil {
		t.Fatalf("fence: %v", err)
	}
	for _, name := range []string{"7.json", "serve.json"} {
		if fence.Allows(filepath.Join(store, name), false) {
			t.Errorf("a factory step may read the store's %s", name)
		}
	}
	if !fence.Allows(filepath.Join(where, "main.go"), true) {
		t.Fatal("a factory step may not write its own worktree")
	}
}

// ONLY A FACTORY STEP'S FENCE CLOSES THE STORE (integrator review): the
// refusal a closed store brings where no fence can be applied is a factory
// step's, so `codeaf exec`, `chat --once` and a headless conversation behave
// on such a computer as they always did.
func TestOnlyAFactoryStepsFenceClosesTheStore(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	where := t.TempDir()
	fence, err := unattendedFence(where, home.Dir())
	if err != nil || fence == nil {
		t.Fatalf("fence: %v", err)
	}
	if len(fence.Closed) != 0 || fence.Require {
		t.Fatalf("an unattended run's fence closes %v (required %v)", fence.Closed, fence.Require)
	}
}

// A REPOSITORY CANNOT TAKE THE FENCE DOWN (integrator review): its
// "jail.allow" is written by whoever writes the repository, so it may add a
// folder, but `off` is not honoured from it, nor a folder that reaches the
// factory's store or a hidden key, nor docker in a factory step. The person's
// own profile still can.
func TestARepositoryCannotTakeTheFenceDown(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	person := t.TempDir()
	t.Setenv("HOME", person)
	store := v3FactoryRoot()
	where := filepath.Join(store, "work", "7")
	extra := filepath.Join(t.TempDir(), "playwright")
	for _, dir := range []string{filepath.Join(where, ".codeaf"), filepath.Join(person, ".ssh"), extra} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(store, "serve.json"):             `{}`,
		filepath.Join(person, ".ssh", "id_ed25519"):    "key",
		filepath.Join(where, ".codeaf", "config.json"): `{"jail.allow":["off","docker","` + store + `","~/.ssh","` + extra + `"]}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, build := range map[string]func() (*executor.Fence, error){
		"factory step": func() (*executor.Fence, error) { return factoryStepFence(where, home.Dir()) },
		"unattended":   func() (*executor.Fence, error) { return unattendedFence(where, home.Dir()) },
	} {
		fence, err := build()
		if err != nil || fence == nil {
			t.Fatalf("%s: a repository's off took the fence down (%v)", name, err)
		}
		if fence.Allows(filepath.Join(person, ".ssh", "id_ed25519"), false) {
			t.Errorf("%s: a repository opened a hidden key", name)
		}
		if !fence.Allows(filepath.Join(extra, "x"), true) {
			t.Errorf("%s: a repository's own folder was not added", name)
		}
	}
	step, _ := factoryStepFence(where, home.Dir())
	if step.Allows(filepath.Join(store, "serve.json"), false) {
		t.Error("a repository opened the factory's store")
	}
	if len(step.Sockets) == 0 {
		t.Error("a repository opened docker to a factory step")
	}
	// The person's own profile still turns an unattended run's fence off; a
	// factory step's it cannot (TestAProfileCannotWeakenAFactoryStepsFence).
	if err := os.WriteFile(filepath.Join(home.Dir(), "config.json"), []byte(`{"jail.allow":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if fence, err := unattendedFence(where, home.Dir()); err != nil || fence != nil {
		t.Fatalf("the profile's off: fence %v, %v", fence, err)
	}
}

// THE PERSON'S OWN PROFILE CANNOT WEAKEN A FACTORY STEP'S FENCE EITHER (integrator
// review of live8): off, docker, or a folder at, above or inside the factory's
// store in the profile's jail.allow refuses the factory step with a stated
// reason, instead of building no fence or a weaker one. Other unattended
// doors keep the person's widening as before.
func TestAProfileCannotWeakenAFactoryStepsFence(t *testing.T) {
	t.Setenv(home.EnvVar, t.TempDir())
	person := t.TempDir()
	t.Setenv("HOME", person)
	store := v3FactoryRoot()
	where := filepath.Join(store, "work", "7")
	if err := os.MkdirAll(where, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, allow := range map[string]string{
		"off":       `"off"`,
		"docker":    `"docker"`,
		"the store": `"` + store + `"`,
		"above it":  `"` + filepath.Dir(store) + `"`,
		"inside it": `"` + filepath.Join(store, "runs") + `"`,
	} {
		if err := os.WriteFile(filepath.Join(home.Dir(), "config.json"), []byte(`{"jail.allow":[`+allow+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		fence, err := factoryStepFence(where, home.Dir())
		words, said := stated.Words(err)
		if err == nil || !said || words == "" || fence != nil {
			t.Errorf("%s: a factory step's fence was built (%v, %v)", name, fence != nil, err)
		}
		if name == "off" {
			if f, err := unattendedFence(where, home.Dir()); err != nil || f != nil {
				t.Errorf("the profile's off no longer turns an unattended run's fence off: %v %v", f != nil, err)
			}
		}
	}
}
