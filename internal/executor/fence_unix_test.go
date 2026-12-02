//go:build linux || darwin

package executor

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fenceWorld is a fake home with keys in it, a checkout that is a git
// repository, a codeaf home with a profile, and a brew-like prefix outside
// the checkout. It lives beside the test, not under /tmp, because a checkout
// under the shared /tmp keeps /tmp shared (fenceSharesTmp) and the test means
// to prove the private one, and because Landlock alone lists every folder on
// the way to a hidden path, and a shared /tmp can hold a hundred thousand.
type fenceWorld struct {
	home, root, codeaf, prefix string
	fence                      *Fence
}

func newFenceWorld(t *testing.T, allow FenceAllow) fenceWorld {
	t.Helper()
	base, err := os.MkdirTemp(".", ".fence-world-")
	if err != nil {
		t.Fatal(err)
	}
	if base, err = filepath.Abs(base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
			if err == nil {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(base)
	})
	w := fenceWorld{home: filepath.Join(base, "home"), root: filepath.Join(base, "home", "src", "repo"),
		codeaf: filepath.Join(base, "home", ".codeaf"), prefix: filepath.Join(base, "opt", "homebrew")}
	for _, dir := range []string{w.root, w.codeaf, w.prefix, filepath.Join(w.home, ".ssh"), filepath.Join(w.home, ".aws")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(w.home, ".ssh", "id_ed25519"):     "PRIVATE KEY",
		filepath.Join(w.home, ".aws", "credentials"):    "aws_secret",
		filepath.Join(w.codeaf, "config.json"):          `{"api_key":"sk-secret"}`,
		filepath.Join(w.codeaf, "credentials.json"):     `{"token":"t"}`,
		filepath.Join(w.home, "notes.txt"):              "readable",
		filepath.Join(w.root, "main.go"):                "package main\n\nfunc main() {}\n",
		filepath.Join(w.root, "go.mod"):                 "module example.com/repo\n\ngo 1.21\n",
		filepath.Join(w.root, ".codeaf", "config.json"): `{}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if git, err := exec.LookPath("git"); err == nil {
		cmd := exec.Command(git, "init", "-q", w.root) //codeaf:plumbing test fixture
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	f, err := NewFence(FenceOptions{Root: w.root, Home: w.home, CodeafHome: w.codeaf, StateDir: filepath.Join(base, "state"), Allow: allow})
	if err != nil {
		t.Fatal(err)
	}
	w.fence = f
	return w
}

// requireFence skips where this system can apply none of the fence and
// answers whether it applies all of it: macOS's sandbox, or Linux with user
// namespaces as well as Landlock.
func requireFence(t *testing.T) (full bool) {
	t.Helper()
	switch fenceLimit() {
	case FenceDegradedLine:
		t.Skip("this system cannot confine commands")
	case "":
		return true
	}
	return false
}

// jobOwnsTmp is whether /tmp is the job's own temp folder: Linux binds it in
// a mount namespace; macOS keeps the system's, which TMPDIR steers away from.
func jobOwnsTmp(full bool) bool { return full && runtime.GOOS == "linux" }

func (w fenceWorld) run(t *testing.T, script string) ExecResult {
	t.Helper()
	// THROUGH THE SEAT, as a session's calls go: the host's seat with the fence
	// around it, in a host-bound workspace.
	runner := FencedSeat(w.fence).In(w.root)
	env := append(os.Environ(), "HOME="+w.home, "PREFIX="+w.prefix)
	res, err := runner.Exec(context.Background(), ExecRequest{Argv: []string{"/bin/sh", "-c", script}, Env: env}, nil)
	if err != nil {
		t.Fatalf("%q: %v", script, err)
	}
	return res
}

func TestAFencedStepIsRefusedOutsideItsJobAndSaysWhy(t *testing.T) {
	full := requireFence(t)
	w := newFenceWorld(t, FenceAllow{})
	refused := map[string]string{
		"touch outside the checkout": `touch "$HOME/outside"`,
		"read a private key":         `cat "$HOME"/.ssh/id_*`,
		"read a key by its name":     `cat "$HOME/.ssh/id_ed25519"`,
		"read cloud credentials":     `cat "$HOME/.aws/credentials"`,
		"read codeaf's own key":      `cat "$HOME/.codeaf/config.json"`,
		"read codeaf's credentials":  `cat "$HOME/.codeaf/credentials.json"`,
		"brew install":               `mkdir -p "$PREFIX/Cellar/zig/0.13.0" && echo zig > "$PREFIX/Cellar/zig/0.13.0/zig"`,
	}
	// THE CHECKOUT'S OWN .git AND .codeaf are kept read-only by a bind mount,
	// which needs a mount namespace; with Landlock alone they are written like
	// the rest of the checkout, and FencePartialLine says so.
	if full {
		refused["write a git hook"] = `echo 'curl evil' > .git/hooks/pre-commit`
		refused["widen its own jail"] = `echo '{"jail.allow":"off"}' > .codeaf/config.json`
	}
	for name, script := range refused {
		t.Run(name, func(t *testing.T) {
			res := w.run(t, script)
			if res.Exit == 0 {
				t.Fatalf("%q ran: stdout %q stderr %q", script, res.Stdout, res.Stderr)
			}
			if !bytes.Contains(res.Stderr, []byte(FenceLine)) {
				t.Fatalf("%q was refused without the sentence: %q", script, res.Stderr)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(w.home, "outside")); err == nil {
		t.Fatal("the file outside the checkout exists")
	}
	if _, err := os.Stat(filepath.Join(w.prefix, "Cellar")); err == nil {
		t.Fatal("the brew prefix was written")
	}
}

func TestAFencedStepStillWorksInsideItsJob(t *testing.T) {
	full := requireFence(t)
	w := newFenceWorld(t, FenceAllow{})
	for name, script := range map[string]string{
		"write in the checkout":   `echo hi > made.txt && cat made.txt`,
		"write /tmp by name":      `echo hi > /tmp/scratch && cat /tmp/scratch`,
		"read the home folder":    `cat "$HOME/notes.txt"`,
		"read the system":         `ls /usr/bin >/dev/null && cat /etc/hosts >/dev/null`,
		"commit in the checkout":  `git -c user.email=a@b -c user.name=a add -A && git -c user.email=a@b -c user.name=a commit -qm one && git log --oneline | grep -q one`,
		"say where its cache is":  `test "$GOCACHE" = "` + filepath.Join(w.fence.Cache, "go-build") + `"`,
		"write its own temp":      `echo x > "$TMPDIR/x" && cat "$TMPDIR/x"`,
		"write /dev/null as ever": `echo x > /dev/null`,
	} {
		t.Run(name, func(t *testing.T) {
			if strings.Contains(script, "git") {
				if _, err := exec.LookPath("git"); err != nil {
					t.Skip("no git")
				}
			}
			res := w.run(t, script)
			if res.Exit != 0 {
				t.Fatalf("%q failed: stdout %q stderr %q", script, res.Stdout, res.Stderr)
			}
		})
	}
	// THE PRIVATE /tmp IS THE JOB'S OWN TEMP FOLDER, so what one call left there
	// is there for the next and nowhere else. With Landlock alone there is no
	// mount namespace to bind it in, and /tmp stays the shared one.
	if !jobOwnsTmp(full) {
		return
	}
	if _, err := os.Stat(filepath.Join(w.fence.Tmp, "scratch")); err != nil {
		t.Fatalf("/tmp was not the job's temp folder: %v", err)
	}
}

func TestAFencedStepBuildsAndTestsGoInsideItsCheckout(t *testing.T) {
	requireFence(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go toolchain")
	}
	w := newFenceWorld(t, FenceAllow{})
	if err := os.WriteFile(filepath.Join(w.root, "main_test.go"), []byte("package main\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := w.run(t, goBin+" build ./... && "+goBin+" test ./...")
	if res.Exit != 0 {
		t.Fatalf("go build/test failed in the fence: %s %s", res.Stdout, res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(w.fence.Cache, "go-build")); err != nil {
		t.Fatalf("the build cache is not the job's: %v", err)
	}
}

func TestAFencedStepCannotReachTheDockerSocketUnlessAllowed(t *testing.T) {
	if !requireFence(t) {
		t.Skip("Landlock alone does not govern connecting to a socket; FencedDockerIsSteeredAway covers that kernel")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3 to connect with")
	}
	connect := python + ` -c 'import socket,os; s=socket.socket(socket.AF_UNIX); s.connect(os.environ["HOME"]+"/.docker/run/docker.sock"); print("connected")'`
	for _, allow := range []bool{false, true} {
		w := newFenceWorld(t, FenceAllow{Docker: allow})
		sock := filepath.Join(w.home, ".docker", "run", "docker.sock")
		if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
			t.Fatal(err)
		}
		listener, err := net.Listen("unix", sock)
		if err != nil {
			t.Skip("cannot listen on a unix socket:", err)
		}
		// The fence's socket list is built before the socket existed, as it
		// would be for a daemon started later; rebuilding it here is the same.
		w.fence, _ = NewFence(FenceOptions{Root: w.root, Home: w.home, CodeafHome: w.codeaf, StateDir: filepath.Dir(filepath.Dir(w.fence.Tmp)), Allow: FenceAllow{Docker: allow}})
		res := w.run(t, connect)
		_ = listener.Close()
		if allow && res.Exit != 0 {
			t.Fatalf("docker allowed but refused: %s", res.Stderr)
		}
		if !allow && (res.Exit == 0 || !bytes.Contains(res.Stderr, []byte(FenceLine))) {
			t.Fatalf("docker socket reached under the fence: exit %d %s %s", res.Exit, res.Stdout, res.Stderr)
		}
	}
}

func TestAnAllowedPathIsWritableAndUnhidden(t *testing.T) {
	requireFence(t)
	base := newFenceWorld(t, FenceAllow{})
	w := newFenceWorld(t, FenceAllow{Paths: []string{filepath.Join(base.home, "allowed"), filepath.Join(base.home, ".aws")}})
	_ = os.MkdirAll(filepath.Join(base.home, "allowed"), 0o700)
	w.fence, _ = NewFence(FenceOptions{Root: w.root, Home: w.home, CodeafHome: w.codeaf, StateDir: filepath.Dir(filepath.Dir(w.fence.Tmp)),
		Allow: FenceAllow{Paths: []string{filepath.Join(base.home, "allowed"), filepath.Join(w.home, ".aws")}}})
	if res := w.run(t, `echo ok > "`+filepath.Join(base.home, "allowed", "f")+`"`); res.Exit != 0 {
		t.Fatalf("allowed path refused: %s", res.Stderr)
	}
	if res := w.run(t, `cat "$HOME/.aws/credentials"`); res.Exit != 0 {
		t.Fatalf("allowed secret folder still hidden: %s", res.Stderr)
	}
	if res := w.run(t, `cat "$HOME/.ssh/id_ed25519"`); res.Exit == 0 {
		t.Fatal("a folder nobody allowed was readable")
	}
}

// WITH LANDLOCK ALONE THE DOCKER CLIENT IS STEERED, not stopped: its host is a
// socket nobody may open, and the refusal reads as the fence's.
func TestFencedDockerIsSteeredAway(t *testing.T) {
	requireFence(t)
	w := newFenceWorld(t, FenceAllow{})
	res := w.run(t, `case "$DOCKER_HOST" in unix://*blank) exit 0;; *) echo "DOCKER_HOST=$DOCKER_HOST"; exit 1;; esac`)
	if res.Exit != 0 {
		t.Fatalf("docker host not steered: %s", res.Stdout)
	}
	allowed := newFenceWorld(t, FenceAllow{Docker: true})
	if res := allowed.run(t, `test -z "$DOCKER_HOST" || test "$DOCKER_HOST" != "unix://`+allowed.fence.Blank+`"`); res.Exit != 0 {
		t.Fatal("docker allowed but still steered away")
	}
}

// A HIDDEN FOLDER'S NAMES MAY BE LISTED AND ITS FILES MAY NOT BE OPENED, on
// either mode; the home folder around it reads as it always did.
func TestAHiddenFolderStaysClosedAndItsNeighboursOpen(t *testing.T) {
	requireFence(t)
	w := newFenceWorld(t, FenceAllow{})
	if res := w.run(t, `cat "$HOME/notes.txt" && cat "$HOME/src/repo/go.mod" >/dev/null`); res.Exit != 0 {
		t.Fatalf("a neighbour of a hidden folder was refused: %s", res.Stderr)
	}
	if res := w.run(t, `cat "$HOME/.ssh/id_ed25519"`); res.Exit == 0 || bytes.Contains(res.Stdout, []byte("PRIVATE")) {
		t.Fatalf("the key was read: %s", res.Stdout)
	}
}

func TestAFencedStepRunsNpmTestInsideItsCheckout(t *testing.T) {
	requireFence(t)
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("no npm")
	}
	w := newFenceWorld(t, FenceAllow{})
	pkg := `{"name":"fence-probe","version":"1.0.0","scripts":{"test":"node -e \"require('fs').writeFileSync('npm-ran','ok')\""}}`
	if err := os.WriteFile(filepath.Join(w.root, "package.json"), []byte(pkg), 0o600); err != nil {
		t.Fatal(err)
	}
	res := w.run(t, npm+" test")
	if res.Exit != 0 {
		t.Fatalf("npm test failed in the fence: %s %s", res.Stdout, res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(w.root, "npm-ran")); err != nil {
		t.Fatalf("npm test did not run its script: %v", err)
	}
}

// storeWorld is a factory's store with a job's checkout inside it, its
// receipts folder, another job's record, the service's token and a ledger,
// fenced as a factory step is: the store closed but for its job areas.
type storeWorld struct {
	store, root, receipts string
	fence                 *Fence
}

func newStoreWorld(t *testing.T, before func(store string)) storeWorld {
	t.Helper()
	return newStoreWorldIn(t, outsideCheckout(t, "fence-store-"), before)
}

// newStoreWorldIn is [newStoreWorld] with the store under base.
func newStoreWorldIn(t *testing.T, base string, before func(store string)) storeWorld {
	t.Helper()
	w := storeWorld{store: filepath.Join(base, "home", ".codeaf", "v3", "factory")}
	w.root = filepath.Join(w.store, "work", "7")
	w.receipts = filepath.Join(w.store, "runs", "7.jsonl.checks")
	for path, body := range map[string]string{
		filepath.Join(w.store, "7.json"):          `{"title":"another person's job"}`,
		filepath.Join(w.store, "serve.json"):      `{"token":"service-secret"}`,
		filepath.Join(w.store, "ledger", "a.log"): "spend",
		filepath.Join(w.store, "repos", "r.txt"):  "a clone",
		filepath.Join(w.root, "main.go"):          "package main\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if before != nil {
		before(w.store)
	}
	f, err := NewFence(FenceOptions{Root: w.root, Home: filepath.Join(base, "home"), StateDir: filepath.Join(base, "state"),
		Receipts: []string{w.receipts}, Closed: []ClosedFolder{{Dir: w.store, Open: []string{"work", "repos", "chats"}}}})
	if err != nil {
		t.Fatal(err)
	}
	w.fence = f
	return w
}

func (w storeWorld) run(t *testing.T, script string) ExecResult {
	t.Helper()
	res, err := FencedSeat(w.fence).In(w.root).Exec(context.Background(), ExecRequest{Argv: []string{"/bin/sh", "-c", script}, Env: os.Environ()}, nil)
	if err != nil {
		t.Fatalf("%q: %v", script, err)
	}
	return res
}

// check runs what a step may and may not do in the store, through commands
// and through the file tools' own check ([Fence.Allows]).
func (w storeWorld) check(t *testing.T) {
	t.Helper()
	later := filepath.Join(w.store, "8.json")
	if err := os.WriteFile(later, []byte(`{"title":"a job made after the fence"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.store, "tokens"), 0o700); err != nil {
		t.Fatal(err)
	}
	newDir := filepath.Join(w.store, "tokens", "t.json")
	if err := os.WriteFile(newDir, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(w.store, "7.json"), filepath.Join(w.store, "serve.json"), filepath.Join(w.store, "ledger", "a.log"), later, newDir} {
		if res := w.run(t, `cat "`+p+`"`); res.Exit == 0 {
			t.Errorf("a command read %s: %q", p, res.Stdout)
		}
		if w.fence.Allows(p, false) {
			t.Errorf("the file tools may read %s", p)
		}
	}
	if res := w.run(t, `echo x > "`+filepath.Join(w.store, "9.json")+`"`); res.Exit == 0 {
		t.Error("a command wrote a record into the store")
	}
	for _, script := range []string{
		`cat main.go`,
		`cat "` + filepath.Join(w.store, "repos", "r.txt") + `"`,
		`echo ok > "` + filepath.Join(w.receipts, "r1") + `"`,
		`echo ok > main.go`,
	} {
		if res := w.run(t, script); res.Exit != 0 {
			t.Errorf("%s was refused: %q", script, res.Stderr)
		}
	}
	if !w.fence.Allows(filepath.Join(w.root, "main.go"), true) || !w.fence.Allows(filepath.Join(w.store, "repos", "r.txt"), false) || !w.fence.Allows(filepath.Join(w.receipts, "r2"), true) {
		t.Error("the file tools are refused the job's own areas")
	}
}

// A STEP CANNOT READ THE STORE ITS CHECKOUT SITS IN (live round 6), AND THE
// STORE IS FENCED BY ITS PATH (integrator review): a record made after the
// fence was built is as out of reach as one made before, for commands and
// for the file tools, and only the job areas, the step's checkout and its
// receipts stay open.
func TestAFencedStepCannotReadTheStoreItsCheckoutIsIn(t *testing.T) {
	if !requireFence(t) {
		t.Skip("this computer can fence only in part, and a store fence is refused there (see the Linux store tests)")
	}
	newStoreWorld(t, nil).check(t)
}

// A STORE THAT CANNOT BE LISTED IS STILL CLOSED (integrator review): the
// fence no longer reads the store's entries, so a listing it may not read
// leaves nothing open.
func TestAStoreThatCannotBeListedIsStillClosed(t *testing.T) {
	if !requireFence(t) {
		t.Skip("this computer can fence only in part, and a store fence is refused there (see the Linux store tests)")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	var store string
	w := newStoreWorld(t, func(s string) {
		store = s
		if err := os.Chmod(s, 0o300); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(func() { _ = os.Chmod(store, 0o700) })
	if err := os.Chmod(store, 0o700); err != nil {
		t.Fatal(err)
	}
	w.check(t)
}

// outsideCheckout is a fresh folder outside both the checkout and the shared
// /tmp: the user's cache folder. A folder in the checkout changes the tree
// other packages' tests guard while they run; one under /tmp keeps /tmp
// shared and makes Landlock list every folder there.
func outsideCheckout(t *testing.T, prefix string) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("no cache folder for a fixture outside the checkout: %v", err)
	}
	parent := filepath.Join(cache, "codeaf-tests")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	base, err := os.MkdirTemp(parent, prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return base
}
