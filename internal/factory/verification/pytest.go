package verification

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/approval"
)

// Only literal pytest checks in the checkout qualify. Preserve the exact
// interpreter, test path, selector and options. Never execute a saved command.
func matchesPytest(command, cwd string, pass Check) bool {
	if len(pass.Args) == 0 {
		return false
	}
	switch filepath.Base(pass.Args[0]) {
	case "pytest":
	case "python", "python3":
		if len(pass.Args) < 3 || pass.Args[2] != "pytest" {
			return false
		}
	default:
		return false
	}
	return matchesLiteral(command, cwd, pass)
}

func matchesLiteral(command, cwd string, pass Check) bool {
	if cwd == "" || len(pass.Args) == 0 || !checkWords(pass.Args) || strings.ContainsAny(command, "\r\n") {
		return false
	}
	root := realPath(cwd)
	dir := root
	parts := approval.SplitBashCommand(command)
	if len(parts) == 2 && parts[0].Separator == "&&" {
		words := baselineShellWords(parts[0].Command)
		if len(words) != 2 || words[0] != "cd" || !filepath.IsAbs(words[1]) {
			return false
		}
		dir = realPath(words[1])
		if !within(dir, root) {
			return false
		}
		parts = parts[1:]
	}
	if pass.Cwd != dir || len(parts) != 1 || parts[0].Separator != "" || !slices.Equal(baselineShellWords(parts[0].Command), pass.Args) {
		return false
	}
	ctx := CheckContext()
	if len(ctx) != len(pass.Context) {
		return false
	}
	for i, name := range checkContextNames {
		// The runner fence adds this Go cache permission to every command.
		if name == "GOFLAGS" && pass.Context[i] == strings.TrimSpace(ctx[i]+" -modcacherw") {
			continue
		}
		if ctx[i] != pass.Context[i] {
			return false
		}
	}
	return true
}

// MatchesRecheck matches the attempt only. The caller still verifies the
// checkout and judges every result, including failed and incomplete checks.
func MatchesRecheck(command, cwd string, check Check) bool {
	if check.Diagnostic || check.Problem != "" || check.SupersededBy != "" {
		return false
	}
	return matchesLiteral(command, cwd, check) || CoversUnrun(command, cwd, check)
}
