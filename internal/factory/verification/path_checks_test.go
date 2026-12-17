package verification

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPathQualifiedCheckReceipts(t *testing.T) {
	root, _ := fakeChecks(t)
	venv := filepath.Join(root, ".venv")
	if err := os.Mkdir(venv, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "bin"), filepath.Join(venv, "bin")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(venv, "bin")+":"+os.Getenv("PATH"))
	cwd, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{"python", ".venv/bin/python", filepath.Join(venv, "bin", "python3")} {
		for _, sel := range []string{"choice_argument_metavar", "metavar"} {
			for _, exit := range []int{0, 7} {
				t.Run(fmt.Sprintf("%s/%s/exit_%d", bin, sel, exit), func(t *testing.T) {
					transcript := filepath.Join(t.TempDir(), "t.jsonl")
					command := "cd " + quote(root) + " && CHECK_EXIT=" + fmt.Sprint(exit) + " " + bin + " -m pytest -q tests/test_basic.py -k \"" + sel + "\""
					if !CheckCommand(command) {
						t.Fatal("not classified")
					}
					if got := runOwned(t, transcript, root, root, command); got != exit {
						t.Fatalf("exit %v, want %v", got, exit)
					}
					checks, err := ReadIn(transcript, root)
					if err != nil || len(checks) != 1 {
						t.Fatalf("checks %#v, err %v", checks, err)
					}
					c := checks[0]
					want := []string{bin, "-m", "pytest", "-q", "tests/test_basic.py", "-k", sel}
					if !slices.Equal(c.Args, want) || c.Cwd != cwd || c.Command != command || c.Diagnostic || c.Exit == nil || *c.Exit != exit {
						t.Fatalf("receipt mismatch: %+v", c)
					}
				})
			}
		}
	}
}

func TestPathObserverKeepsSelectionAndInvocationSeparate(t *testing.T) {
	root, _ := fakeChecks(t)
	transcript := filepath.Join(t.TempDir(), "t.jsonl")
	// A different interpreter on PATH must not take the place of the selected one.
	bin := filepath.Join(root, "bin", "python")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "python"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", other+":"+os.Getenv("PATH"))
	cmd := "CHECK_EXIT=7 " + quote(bin) + " -m pytest -k 'first or second' 2>&1 | cat; python -m pytest -k 'first or second'"
	if out, exit := runObserved(t, transcript, root, cmd); exit != 0 {
		t.Fatalf("exit %d: %s", exit, out)
	}
	checks, err := Read(transcript)
	if err != nil || len(checks) != 2 {
		t.Fatalf("checks %+v, %v", checks, err)
	}
	if checks[0].Args[0] != bin || checks[0].Args[4] != "first or second" || checks[0].Exit == nil || *checks[0].Exit != 7 || checks[1].Exit == nil || *checks[1].Exit != 0 || checks[0].Key() == checks[1].Key() {
		t.Fatalf("merged different Python invocations: %+v", checks)
	}
	files, err := filepath.Glob(transcript + ".checks/call-*/check-*.exit")
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	if err = os.Remove(filepath.Join(ReceiptRoot(transcript), checks[0].ID) + ".exit"); err != nil {
		t.Fatal(err)
	}
	checks, err = Read(transcript)
	if err != nil || checks[0].Exit != nil {
		t.Fatalf("invented missing exit: %+v", checks)
	}
}

func TestPytestScopeIsLiteralAndBoundToCheckout(t *testing.T) {
	root := realPath(t.TempDir())
	args := []string{".venv/bin/python", "-m", "pytest", "-k", "alpha or beta"}
	zero := 0
	state := Snapshot{Head: "reviewed", Fingerprint: "contents"}
	check := Check{Args: args, Cwd: root, Context: CheckContext(), Exit: &zero, Before: state, After: state}
	cmd := ".venv/bin/python -m pytest -k 'alpha or beta'"
	if !CoversUnrun(cmd, root, check) {
		t.Fatal("exact scope rejected")
	}
	for _, other := range []string{
		"python -m pytest -k 'alpha or beta'",
		".another/bin/python -m pytest -k 'alpha or beta'",
		".venv/bin/python -m pytest -k alpha",
		".venv/bin/python -m pytest -k \"$WHICH\"",
		"cd " + quote(t.TempDir()) + " && " + cmd,
		cmd + " || true",
	} {
		if CoversUnrun(other, root, check) || MatchesRecheck(other, root, check) {
			t.Fatalf("covered an unrelated command %q", other)
		}
	}
	check.Context[0] += "different"
	if CoversUnrun(cmd, root, check) || MatchesRecheck(cmd, root, check) {
		t.Fatal("different execution context cleared a check")
	}
}

func TestPathObserverDoesNotEvaluateArgumentsOrQuotedMentions(t *testing.T) {
	root, _ := fakeChecks(t)
	file := filepath.Join(root, "t.jsonl")
	literal := "$(touch unexpected)/python"
	command := "printf '%s' " + quote("bin/python -m pytest") + "; " + quote(literal) + " -m pytest || true; bin/python -c 'print(1)'"
	out, exit := runObserved(t, file, root, command)
	if exit != 0 || !strings.Contains(out, "bin/python -m pytest") {
		t.Fatal(out, exit)
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("program name executed an expansion")
	}
	if checks, err := Read(file); err != nil || len(checks) != 0 {
		t.Fatal(checks, err)
	}
}
