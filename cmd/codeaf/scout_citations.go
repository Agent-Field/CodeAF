package main

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/approval"
)

type scoutCitation struct {
	Path          string `json:"path"`
	Line          int    `json:"line"`
	OK            bool   `json:"ok"`
	CorrectedFrom int    `json:"corrected_from"`
	ResolvedFrom  string `json:"resolved_from,omitempty"`
}

var (
	scoutLocation = regexp.MustCompile(`(?:[a-zA-Z]:)?[\pL\pN_./\\@+-]+:([0-9]+)(?:-([0-9]+))?`)
	scoutBefore   = regexp.MustCompile("`([a-zA-Z_][a-zA-Z_0-9]*)`[ \t,:(—-]*(?:(?:at|in|on|see) +)?[\\[(]?`?$")
	scoutAfter    = regexp.MustCompile("^`?[ \t,:)—-]*`([a-zA-Z_][a-zA-Z_0-9]*)`")
)

func scoutCitations(ctx context.Context, dir, answer string) (string, []scoutCitation) {
	var out strings.Builder
	last := 0
	cites := []scoutCitation{}
	var names map[string][]string
	named := scoutNamedPaths(dir, answer)
	for _, m := range scoutLocation.FindAllStringSubmatchIndex(answer, -1) {
		line, _ := strconv.Atoi(answer[m[2]:m[3]])
		end := line
		if m[4] >= 0 {
			end, _ = strconv.Atoi(answer[m[4]:m[5]])
		}
		c := scoutCitation{Path: answer[m[0] : m[2]-1], Line: line}
		id := ""
		if match := scoutBefore.FindStringSubmatch(answer[:m[0]]); match != nil {
			id = match[1]
		} else if match := scoutAfter.FindStringSubmatch(answer[m[1]:]); match != nil {
			id = match[1]
		}
		if scoutBareMissing(dir, c.Path) {
			if full := named[c.Path]; full != "" {
				c.ResolvedFrom, c.Path = c.Path, full
			} else {
				if names == nil {
					names = scoutFileNames(ctx, dir)
				}
				if len(names[c.Path]) == 1 {
					c.ResolvedFrom, c.Path = c.Path, names[c.Path][0]
				}
			}
		}
		c.check(ctx, dir, end, id)
		if c.CorrectedFrom != 0 || c.ResolvedFrom != "" {
			out.WriteString(answer[last:m[0]])
			fmt.Fprintf(&out, "%s:%d", c.Path, c.Line)
			if m[4] >= 0 {
				fmt.Fprintf(&out, "-%d", c.Line+end-line)
			}
			last = m[1]
		}
		cites = append(cites, c)
	}
	out.WriteString(answer[last:])
	return out.String(), cites
}

// Models often cite a bare file name (homes.rs:19). When exactly one file in
// the workspace has that name, the citation takes its full path; with none or
// several it stays unverified rather than guessed.
func scoutBareMissing(dir, path string) bool {
	if strings.ContainsAny(path, `/\:`) || !filepath.IsLocal(path) {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, path))
	return err != nil
}

// A bare name usually repeats a file the answer already named with its folders
// ("crates/core/src/launch.rs ... launch.rs:275"), so that path wins over a
// workspace-wide lookup. Names given with two different paths are ambiguous.
func scoutNamedPaths(dir, answer string) map[string]string {
	named := map[string]string{}
	for _, path := range scoutPathToken.FindAllString(answer, -1) {
		path = strings.Trim(filepath.ToSlash(path), "./")
		if !filepath.IsLocal(path) {
			continue
		}
		if info, err := os.Lstat(filepath.Join(dir, path)); err != nil || !info.Mode().IsRegular() {
			continue
		}
		base := filepath.Base(path)
		if prev, ok := named[base]; ok && prev != path {
			named[base] = ""
			continue
		}
		named[base] = path
	}
	return named
}

var scoutPathToken = regexp.MustCompile(`[\pL\pN_.@+-]+(?:[/\\][\pL\pN_.@+-]+)+`)

// Walk once per answer, skipping dependency and build folders. WalkDir does not
// follow links, and Windows junctions do not report as directories.
func scoutFileNames(ctx context.Context, dir string) map[string][]string {
	names := map[string][]string{}
	seen := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if seen++; seen > 200000 {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || scoutSkipDirs[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if rel, err := filepath.Rel(dir, path); err == nil {
				names[d.Name()] = append(names[d.Name()], filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return names
}

var scoutSkipDirs = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true, "__pycache__": true, "venv": true}

// Both reading and verification use the same file boundary. A directory entry
// such as a pipe must never hold a lookup open waiting for a writer.
func scoutFile(dir, path string) (*os.File, error) {
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil, err
		}
		path = rel
	}
	if !filepath.IsLocal(path) {
		return nil, fmt.Errorf("use a path inside the workspace")
	}
	if _, hit := approval.DefaultCredentialScope(dir).File(path); hit {
		return nil, fmt.Errorf("credential file withheld")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file")
	}
	return root.Open(path)
}

func (c *scoutCitation) check(ctx context.Context, dir string, end int, id string) {
	if c.Line < 1 || end < c.Line {
		return
	}
	f, err := scoutFile(dir, c.Path)
	if err != nil {
		return
	}
	defer f.Close()
	var symbol *regexp.Regexp
	if id != "" {
		symbol = regexp.MustCompile(`\b` + regexp.QuoteMeta(id) + `\b`)
	}
	nearest, distance, n := 0, c.Line, 0
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, 4<<20)
	for ctx.Err() == nil && scan.Scan() {
		n++
		if symbol != nil && symbol.Match(scan.Bytes()) {
			delta := max(n-c.Line, c.Line-n)
			if nearest == 0 || delta < distance {
				nearest, distance = n, delta
			}
		}
		// Once past the mirror of the closest earlier match, no later
		// occurrence can be nearer. Check the shifted range fits too.
		if n < end {
			continue
		}
		if symbol == nil || nearest != 0 && distance <= 10 {
			break
		}
		if nearest != 0 && n-c.Line >= distance && n-nearest >= end-c.Line {
			break
		}
	}
	if n < end || symbol != nil && nearest == 0 || ctx.Err() != nil || scan.Err() != nil {
		return
	}
	if nearest != 0 && distance > 10 {
		if n-nearest < end-c.Line {
			return
		}
		c.CorrectedFrom, c.Line = c.Line, nearest
	}
	c.OK = true
}
