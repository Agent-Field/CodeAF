package main

import (
	"flag"
	"fmt"
	"os/exec"
	"strings"
)

func check(args []string) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	pr := flags.Int("pr", 0, "pull request number for added entries")
	base := flags.String("base", "", "base ref for the pull request")
	allowEmpty := flags.Bool("allow-empty", false, "allow a pull request with no added entries")
	if err := flags.Parse(args); err != nil {
		return err
	}
	dir := defaultDir
	if flags.NArg() > 1 {
		return fmt.Errorf("check takes at most one directory")
	}
	if flags.NArg() == 1 {
		dir = flags.Arg(0)
	}

	var expected map[string]int
	if flags.NFlag() > 0 {
		if *pr <= 0 || *base == "" {
			return fmt.Errorf("pull request checks require --pr <positive number> and --base <ref>")
		}
		var err error
		expected, err = addedEntries(dir, *base, *pr)
		if err != nil {
			return err
		}
	}
	entries, errs := loadDir(dir, expected)
	if *pr > 0 && len(expected) == 0 && !*allowEmpty {
		errs = append(errs, fmt.Errorf("this pull request adds no entry in %s/.\n"+
			"    Run `make changelog-new PR=%d KIND=changed SLUG=short-slug`.\n"+
			"    For a comment typo, you can use the `no-changelog` label.", dir, *pr))
	}
	if len(errs) > 0 {
		return entryErrors(errs)
	}
	fmt.Printf("%s: %d entr%s, all well formed.\n", dir, len(entries), plural(len(entries)))
	return nil
}

func entryErrors(errs []error) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%d problem(s) in the change entries:\n", len(errs))
	for _, e := range errs {
		fmt.Fprintf(&b, "  · %v\n", e)
	}
	fmt.Fprintf(&b, "\ndocs/rules/changelog.md says what an entry has to carry.")
	return fmt.Errorf("%s", b.String())
}

// Compare paths from the branch point. A new name still counts as an addition
// when Git would otherwise pair it with a deleted file as a rename.
func addedEntries(dir, base string, pr int) (map[string]int, error) {
	cmd := exec.Command("git", "diff", "--relative", "--name-only", "-z", "--no-renames",
		"--diff-filter=A", "--end-of-options", base+"...HEAD", "--", ":(glob)*.md")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot list change entries added since %s: %w", base, err)
	}
	expected := make(map[string]int)
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" && !strings.EqualFold(name, "README.md") {
			expected[name] = pr
		}
	}
	return expected, nil
}
