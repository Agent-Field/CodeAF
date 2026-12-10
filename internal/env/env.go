// Package env is the one door for environment variables owned by codeaf.
//
// Get and Lookup are the STATIC door: their names are constants known by the
// caller and a foreign name is a programming error. Value and LookupValue are
// the DYNAMIC door: settings tables and key references may contain either a
// codeaf name or a provider/system name, so foreign names pass through exactly
// as os records them. Both doors give a CODEAF_ name the one-release fallback
// to its AFORGE_ spelling when the new spelling is unset or empty. // legacy-name
//
// [LoadDotEnv] is the `.env` door: it reads a project's or profile's `.env`
// file into the process environment at startup, under the one rule that a
// variable the operating system already provided is never overwritten. It
// changes nothing else: every read below still goes through the doors above.
package env

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	prefix       = "CODEAF_"
	legacyPrefix = "AFORGE_" // legacy-name
)

// ConsumeExact reads and removes a canonical owned arrangement marker. It never
// accepts the legacy spelling: launch provenance must be explicitly supplied by
// the current launcher. Both spellings are removed so tools cannot inherit it.
// Unlike configuration reads, a missing or empty canonical marker stays empty.
func ConsumeExact(name string) string {
	requireOwned(name)
	value := os.Getenv(name)
	_ = os.Unsetenv(name)
	_ = os.Unsetenv(Legacy(name))
	return value
}

// Get reads a statically known codeaf variable with its legacy fallback.
func Get(name string) string {
	value, _ := Lookup(name)
	return value
}

// LoadDotEnv reads one `.env` file into the process environment, once per file
// per process, and reports the names it set — never their values.
//
// THE OPERATING SYSTEM WINS. A name already present in the environment — set
// by the shell, the harness, or, on a second call, by an earlier file — is
// left exactly as it stands; the file only fills names nobody has answered
// for. That is the whole of the contract in one rule: a person who exports
// KENARI_API_KEY in their shell and keeps a different one in a project
// `.env` gets the exported one, because the shell is the closer, more
// deliberate act. `os.Setenv` is never called for a name that is already
// present, present-and-empty included: an empty export is still an answer
// ("this variable is deliberately unset"), and overwriting it would turn a
// decision into an accident.
//
// THE FILE IS DATA, READ ONCE, NEVER RE-READ. [main] calls this at startup
// for the current directory's `.env` and the profile's `.env`; a running
// engine does not watch either file, so editing one mid-session takes effect
// on the next launch — the same rule every other variable here already
// lives by ("variables are read when a process starts").
//
// WHAT A FILE THAT DOES NOT ANSWER COSTS. A file that is simply ABSENT —
// the ordinary case in a folder that keeps no `.env` — sets nothing and
// reports nothing: skipped comes back empty, because "there is no file" is
// not a failure and must never become launch noise in every folder a person
// opens. A file that EXISTS but cannot be read — a directory in its place,
// unreadable permissions — reports its path in skipped, so the caller can
// say why the file that is there did not answer. A single malformed LINE
// costs that line only: [parseDotEnvLine] answers "" for it and the rest of
// the file still loads. No value, and no other part of any line, is ever
// returned, logged, or included in an error: a secret in a malformed line
// must not become more visible for being malformed.
var dotEnvLoaded sync.Map // path -> struct{}{}

func LoadDotEnv(path string) (set []string, skipped string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, path
	}
	absolute, err := filepath.Abs(path)
	if err == nil {
		path = absolute
	}
	if _, done := dotEnvLoaded.LoadOrStore(path, struct{}{}); done {
		return nil, ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ""
		}
		return nil, path
	}
	for _, line := range strings.Split(string(raw), "\n") {
		name, value, ok := parseDotEnvLine(line)
		if !ok || name == "" {
			continue
		}
		if _, present := os.LookupEnv(name); present {
			continue
		}
		if err := os.Setenv(name, value); err != nil {
			continue
		}
		set = append(set, name)
	}
	return set, ""
}

// parseDotEnvLine reads one `NAME=value` line: an optional `export ` prefix,
// a name of letters, digits and underscores (a leading digit is allowed —
// some tools write one, and refusing it would cost the line for a spelling
// nobody needs), `=` with optional surrounding space, and a value that may
// be bare, single-quoted (verbatim) or double-quoted (with the escapes \n,
// \r, \t, \" and \\ read). A `#` comment after a bare value ends it; inside
// quotes it is literal. Anything else — no `=`, a name with other characters,
// an unterminated quote — answers ok=false and the line is skipped whole.
// The value is never returned anywhere but to the caller that set it.
func parseDotEnvLine(line string) (name, value string, ok bool) {
	text := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if text == "" || strings.HasPrefix(text, "#") {
		return "", "", false
	}
	text = strings.TrimPrefix(text, "export ")
	text = strings.TrimSpace(text)
	equals := strings.IndexByte(text, '=')
	if equals < 0 {
		return "", "", false
	}
	name = strings.TrimSpace(text[:equals])
	if name == "" {
		return "", "", false
	}
	for _, r := range name {
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		return "", "", false
	}
	rest := strings.TrimSpace(text[equals+1:])
	if rest == "" {
		return name, "", true
	}
	switch rest[0] {
	case '\'':
		end := strings.IndexByte(rest[1:], '\'')
		if end < 0 {
			return "", "", false
		}
		return name, rest[1 : 1+end], true
	case '"':
		varbuilder := strings.Builder{}
		for i := 1; i < len(rest); i++ {
			switch rest[i] {
			case '\\':
				if i+1 >= len(rest) {
					return "", "", false
				}
				i++
				switch rest[i] {
				case 'n':
					varbuilder.WriteByte('\n')
				case 'r':
					varbuilder.WriteByte('\r')
				case 't':
					varbuilder.WriteByte('\t')
				case '"':
					varbuilder.WriteByte('"')
				case '\\':
					varbuilder.WriteByte('\\')
				default:
					varbuilder.WriteByte('\\')
					varbuilder.WriteByte(rest[i])
				}
			case '"':
				return name, varbuilder.String(), true
			default:
				varbuilder.WriteByte(rest[i])
			}
		}
		return "", "", false
	default:
		if at := strings.IndexByte(rest, '#'); at >= 0 {
			rest = strings.TrimSpace(rest[:at])
		}
		return name, rest, true
	}
}

// Lookup is Get with the presence bit of the spelling that supplied the value.
func Lookup(name string) (string, bool) {
	requireOwned(name)
	return lookupOwned(name)
}

// Value reads a runtime-supplied name. Foreign variables are read plainly.
func Value(name string) string {
	value, _ := LookupValue(name)
	return value
}

// LookupValue is Value with os.LookupEnv's presence bit.
func LookupValue(name string) (string, bool) {
	if !strings.HasPrefix(name, prefix) {
		return os.LookupEnv(name)
	}
	return lookupOwned(name)
}

// EnvironWithout returns the process environment without the named variables.
// Owned names remove both spellings; foreign names remove only themselves.
//
// WHAT IT IS FOR: a child that is not part of some arrangement must not inherit
// the arrangement's NAMES. A descriptor handed to a child at least shows up in
// lsof; an inherited variable is invisible, and it travels to every grandchild
// for the life of the tree.
//
// The worked case is the heavy-suite lock (cmd/codeaf-suite-lock's
// suiteEnviron). Exporting the lock's path so the wrapper could read it handed
// it to the SUITE as well, so every process the suite started tried to take a
// lock the suite itself was already holding, and refused itself. It made the
// package untestable from inside a locked box, which is a locking scheme
// nobody can gate.
func EnvironWithout(names ...string) []string {
	removed := make(map[string]bool, len(names)*2)
	for _, name := range names {
		removed[name] = true
		if strings.HasPrefix(name, prefix) {
			removed[Legacy(name)] = true
		}
	}
	kept := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !removed[name] {
			kept = append(kept, entry)
		}
	}
	return kept
}

// Spelling names the spelling that supplied an owned variable's value: the
// current one when it is set and non-empty, the former one when only it is
// set. A receipt that says which variable answered has to say the one the
// person actually wrote, or it points them at a row they never set. When
// neither answers it is the current name, unset.
func Spelling(name string) (string, bool) {
	requireOwned(name)
	if value, set := os.LookupEnv(name); set && value != "" {
		return name, true
	}
	if _, set := os.LookupEnv(Legacy(name)); set {
		return Legacy(name), true
	}
	return name, false
}

// Legacy returns the former spelling of an owned variable.
func Legacy(name string) string {
	requireOwned(name)
	return legacyPrefix + strings.TrimPrefix(name, prefix)
}

func lookupOwned(name string) (string, bool) {
	value, newSet := os.LookupEnv(name)
	if newSet && value != "" {
		return value, true
	}
	if legacy, legacySet := os.LookupEnv(Legacy(name)); legacySet {
		return legacy, true
	}
	return "", newSet
}

func requireOwned(name string) {
	if !strings.HasPrefix(name, prefix) {
		panic("env: static name must start with " + prefix + ": " + name)
	}
}
