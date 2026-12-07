package factory

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// PathTouches reports whether path matches pattern. A pattern is a path glob:
// * is one segment, ** is any number of them. Without a leading slash the
// pattern may sit anywhere in the path, so auth/** matches internal/auth/keys.go.
// It is the one matcher every path rule uses: a start's and a plan's
// protected paths (pipeline) and an approval's per-path approver.
func PathTouches(pattern, path string) bool {
	pattern = strings.TrimSpace(pattern)
	path = strings.TrimSpace(path)
	if pattern == "" || path == "" {
		return false
	}
	anchored := strings.HasPrefix(pattern, "/")
	pat := splitGlobPath(pattern)
	segs := splitGlobPath(path)
	if len(pat) == 0 || len(segs) == 0 {
		return false
	}
	if anchored {
		return matchGlobSegs(pat, segs)
	}
	for i := range segs {
		if matchGlobSegs(pat, segs[i:]) {
			return true
		}
	}
	return false
}

// PathCovers reports whether a path rule covers file: the rule as a glob, a
// rule ending in / as everything under that folder, and a bare name (no
// wildcard, no trailing /) as that file or that folder and everything under
// it, as a never line reads.
func PathCovers(rule, file string) bool {
	rule = strings.TrimSpace(rule)
	if rule == "" {
		return false
	}
	if strings.HasSuffix(rule, "/") {
		return PathTouches(rule+"**", file)
	}
	if PathTouches(rule, file) {
		return true
	}
	return !strings.ContainsAny(rule, "*?[") && PathTouches(rule+"/**", file)
}

func splitGlobPath(p string) []string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			out = append(out, s)
		}
	}
	return out
}

func matchGlobSegs(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchGlobSegs(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 || !matchGlobSeg(pat[0], segs[0]) {
		return false
	}
	return matchGlobSegs(pat[1:], segs[1:])
}

func matchGlobSeg(pat, seg string) bool {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pat); {
		r, size := utf8.DecodeRuneInString(pat[i:])
		i += size
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteByte('.')
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteByte('$')
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(seg)
}
