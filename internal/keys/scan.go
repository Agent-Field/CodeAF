package keys

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Finding names a file that must not be sealed into a tree and the rule that
// flagged it. It never carries a value.
type Finding struct {
	Path string // slash-separated, relative to the scanned root
	Rule string
}

// RuleDotenv names the finding for an environment file: its variables belong
// in the vault, and the file itself stays out of a tree.
const RuleDotenv = "dotenv-file"

// RuleUnreadable names the finding for a path this machine may not read: a file
// that cannot be opened, or a folder whose listing is refused. Nothing can be
// judged or captured there, so it is set apart, never called clean.
const RuleUnreadable = "unreadable"

type rule struct {
	name string
	hit  func(rel string, content []byte) bool
	// pattern and leads are what a content rule searches for: the regular
	// expression, and the literals of which every match holds one, searched
	// first so a clean chunk never pays for the expression. A name rule has
	// neither.
	pattern string
	leads   []string
	// reaches says whether a chunk is one the expression must be run on: it
	// holds a lead, and, when the expression opens with \b, a lead that the
	// expression's own word boundary lets begin a match. hit is "reaches, then
	// the expression"; a name rule has no reaches.
	reaches func(content []byte) bool
}

func nameRule(name string, globs ...string) rule {
	return rule{name: name, hit: func(rel string, _ []byte) bool {
		base := path.Base(rel)
		// K3: Windows names are case-insensitive, including secret-bearing suffixes.
		if runtime.GOOS == "windows" {
			base = strings.ToLower(base)
		}
		for _, g := range globs {
			if ok, _ := path.Match(g, base); ok {
				return true
			}
		}
		return false
	}}
}

// contentRule matches a pattern in file content. Every match of the pattern
// contains at least one of the leads, so a chunk that [rule.reaches] rejects is
// rejected by a byte search before the regular expression runs, which keeps a
// scan of many clean files cheap.
//
// A LEAD MUST BE A LITERAL THAT ORDINARY TEXT RARELY HOLDS. The github-token
// rule's lead was once the two letters "gh", which sit in "high", "right" and
// "through", so nearly every chunk of prose and source passed the byte search
// and paid for the regular expression: 10.3 of the 12 seconds that a first
// scan of a 1.1 GB folder took, and that scan is what a quit waits for when a
// chat's first save is still screening the folder. The four-byte prefixes
// every such token begins with reject the same chunks and leave the answer
// exactly as it was.
//
// A LEAD THAT ORDINARY WORDS HOLD MUST ALSO BE AT A WORD BOUNDARY. "sk-" sits
// inside "task-specific" and "risk-free", and the expression that wants it
// opens with \b: a match cannot begin in the middle of a word, so an
// occurrence preceded by a letter, a digit or an underscore (the bytes Go's \b
// calls a word, ASCII only) is not one a match can start at, and a chunk whose
// only occurrences are of that kind is rejected without the expression.
// Leads that share a prefix of three bytes or more ("xoxb-" and "xoxp-" share
// "xox", which "xoxo" has too) are searched for in one pass for that prefix,
// and each occurrence is then held against the whole leads, so that a second
// lead costs a comparison and not a second read of the chunk. Both are exact:
// the expression still runs, unchanged, on every chunk they let through.
func contentRule(name, pattern string, leads ...string) rule {
	re := regexp.MustCompile(pattern)
	leadB := make([][]byte, len(leads))
	// The boundary test below is only the expression's own \b when the lead
	// opens with a word byte, because \b between a non-word byte and a
	// non-word byte is not a boundary at all.
	bounded := strings.HasPrefix(pattern, `\b`)
	for i, lead := range leads {
		leadB[i] = []byte(lead)
		if lead == "" {
			panic("keys: rule " + name + " has an empty lead, which every chunk holds")
		}
		if bounded && !isWordByte(lead[0]) {
			panic("keys: lead " + lead + " of rule " + name + " does not open with a word byte, so the expression's \\b cannot be used to reject it")
		}
	}
	var passes [][]byte // what one read of a chunk searches for
	if shared := commonPrefix(leadB); len(shared) >= 3 {
		passes = [][]byte{shared}
	} else {
		passes = leadB
	}
	reaches := func(content []byte) bool {
		for _, search := range passes {
			if leadAt(content, search, leadB, bounded) {
				return true
			}
		}
		return false
	}
	return rule{name, func(_ string, content []byte) bool {
		return reaches(content) && re.Match(content)
	}, pattern, leads, reaches}
}

// commonPrefix is the longest byte string every one of leads begins with.
func commonPrefix(leads [][]byte) []byte {
	if len(leads) == 0 {
		return nil
	}
	prefix := leads[0]
	for _, lead := range leads[1:] {
		n := 0
		for n < len(prefix) && n < len(lead) && prefix[n] == lead[n] {
			n++
		}
		prefix = prefix[:n]
	}
	return prefix
}

// isWordByte is what Go's \b calls a word character: ASCII letters, digits and
// underscore. Every other byte, a UTF-8 lead or continuation byte and a byte
// that is no UTF-8 at all included, is not one.
func isWordByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

// leadAt reports whether content holds search at a place where one of leads
// begins and, when atBoundary, where a \b before it holds: at the start of
// content, or after a byte that is not a word byte.
func leadAt(content, search []byte, leads [][]byte, atBoundary bool) bool {
	for from := 0; from <= len(content)-len(search); {
		i := bytes.Index(content[from:], search)
		if i < 0 {
			return false
		}
		at := from + i
		if !atBoundary || at == 0 || !isWordByte(content[at-1]) {
			for _, lead := range leads {
				if bytes.HasPrefix(content[at:], lead) {
					return true
				}
			}
		}
		from = at + 1
	}
	return false
}

// nameRules judge a path alone; contentRules read the file.
var nameRules = []rule{
	nameRule(RuleDotenv, ".env", ".env.*", "*.env"),
	nameRule("credentials-file", "*credentials*"),
	// PKCS#12 containers may encrypt their private-key material, so their
	// opaque contents cannot be cleared by a search for a PEM header.
	nameRule("private-key-file", "*.p12", "*.pfx"),
}

var contentRules = []rule{
	contentRule("api-key-sk", `\bsk-[A-Za-z0-9_-]{16,}`, "sk-"),
	contentRule("github-token", `\bgh[pousr]_[A-Za-z0-9]{30,}`, "ghp_", "gho_", "ghu_", "ghs_", "ghr_"),
	contentRule("slack-token", `\bxox[bp]-[A-Za-z0-9-]{10,}`, "xoxb-", "xoxp-"),
	contentRule("aws-access-key", `\bAKIA[0-9A-Z]{16}\b`, "AKIA"),
	contentRule("private-key-file", `-----BEGIN [A-Z ]*PRIVATE KEY-----`, "-----BEGIN"),
	contentRule("private-key-file", `(?m)^PuTTY-User-Key-File-[23]:`, "PuTTY-User-Key-File-"),
}

// ScanTree walks root and reports every file matching a secret rule, one
// finding per file (first rule wins). A path it may not read is a finding of
// [RuleUnreadable].
func ScanTree(root string) []Finding { return Scanner{}.Walk(root) }

// Scanner scans with two optional aids. Skip names paths left out (a directory
// it names is not entered); paths are slash-separated and relative to the root.
// Ledger remembers the files found clean, so a file that has not changed since
// is not read again.
type Scanner struct {
	readerBuffer []byte

	Skip   func(rel string) bool
	Ledger *Ledger
	// Visit observes screened entries so a caller can reuse this metadata walk.
	Visit func(string, fs.DirEntry)
}

// Walk scans every file under root.
func (s Scanner) Walk(root string) []Finding { return s.from(root, ".") }

// Paths scans the named files, and every file under a named directory.
func (s Scanner) Paths(root string, rels []string) []Finding {
	var out []Finding
	for _, rel := range rels {
		out = append(out, s.from(root, rel)...)
	}
	return out
}

// Candidates screens exactly the listed entries without descending into a
// directory. A capture-plan caller has already enumerated its read scope; a
// second walk could screen different content and waste its metadata reading.
func (s Scanner) Candidates(root string, rels []string) []Finding {
	var out []Finding
	for _, rel := range rels {
		rel = filepath.ToSlash(rel)
		if s.Skip != nil && s.Skip(rel) {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(abs)
		if err != nil {
			if f, ok := refused(rel, err); ok {
				out = append(out, f)
			}
			continue
		}
		entry := fs.FileInfoToDirEntry(info)
		if s.Visit != nil {
			s.Visit(rel, entry)
		}
		if info.Mode().IsRegular() {
			if f, ok := s.file(rel, abs, entry); ok {
				out = append(out, f)
			}
		}
	}
	return out
}

func (s Scanner) from(root, start string) []Finding {
	var out []Finding
	filepath.WalkDir(filepath.Join(root, start), func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if err != nil {
			if f, ok := refused(rel, err); ok {
				out = append(out, f)
			}
			return nil
		}
		if rel != "." && s.Skip != nil && s.Skip(rel) {
			return skipEntry(d)
		}
		if s.Visit != nil {
			d = &screenEntry{DirEntry: d}
			s.Visit(rel, d)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if f, ok := s.file(rel, p, d); ok {
			out = append(out, f)
		}
		return nil
	})
	return out
}

// refused is the finding for a path the walk could not enter because the system
// said no. The root itself is never named (a finding for "." would set apart the
// whole tree), and any other failure, such as a file that vanished, is no finding.
func refused(rel string, err error) (Finding, bool) {
	if rel == "." || !errors.Is(err, fs.ErrPermission) {
		return Finding{}, false
	}
	return Finding{Path: rel, Rule: RuleUnreadable}, true
}

// file judges one file, reading it only when the ledger has not seen it clean.
func (s Scanner) file(rel, abs string, d fs.DirEntry) (Finding, bool) {
	st, known := s.Ledger.known(abs, d)
	if known {
		return Finding{}, false
	}
	rule, hit := firstHit(rel, abs)
	if !hit {
		s.Ledger.note(abs, st)
	}
	return Finding{Path: rel, Rule: rule}, hit
}

func skipEntry(d fs.DirEntry) error {
	if d.IsDir() {
		return fs.SkipDir
	}
	return nil
}

// firstHit judges the path first, and reads the file only when its name is
// unremarkable. A file whose name is unremarkable and that may not be opened is
// unreadable: its name cannot clear it, and it is not noted clean.
func firstHit(rel, abs string) (string, bool) {
	if !isTemplate(rel) {
		if name, ok := firstRule(nameRules, rel, nil); ok {
			return name, true
		}
	}
	name, err := contentInFile(abs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return RuleUnreadable, true
	}
	return name, name != ""
}

// isTemplate is a committed placeholder (.env.example): its name says nothing
// about secrets, so only its content is judged.
func isTemplate(rel string) bool {
	base := path.Base(rel)
	// K3: Windows names are case-insensitive, including secret-bearing suffixes.
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
	}
	for _, suffix := range []string{".example", ".sample", ".template"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func firstRule(list []rule, rel string, content []byte) (string, bool) {
	for _, r := range list {
		if r.hit(rel, content) {
			return r.name, true
		}
	}
	return "", false
}

// contentInFile screens the whole file with bounded memory. A source file can
// acquire a key at its end, so limiting the read to its first MiB would let that
// key enter a seal. The overlap keeps every recognised key prefix and minimum
// match together when a value crosses a read boundary.
func contentInFile(abs string) (string, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return contentInReader(f, make([]byte, scanBufferSize))
}

const scanOverlap, scanReadSize = 128, 64 << 10
const scanBufferSize = scanReadSize + scanOverlap

// Reader screens a named byte stream without a filesystem walk or clean-file
// ledger. It reads the entire stream unless it finds a rule or a read error.
// A framing caller must verify its object length independently. Reader reuses
// bounded scratch memory; use a separate Scanner for concurrent streams.
func (s *Scanner) Reader(rel string, input io.Reader) (Finding, error) {
	if !isTemplate(rel) {
		if rule, hit := firstRule(nameRules, rel, nil); hit {
			return Finding{Path: rel, Rule: rule}, nil
		}
	}
	if len(s.readerBuffer) != scanBufferSize {
		s.readerBuffer = make([]byte, scanBufferSize)
	}
	rule, err := contentInReader(input, s.readerBuffer)
	return Finding{Path: rel, Rule: rule}, err
}

func contentInReader(input io.Reader, buf []byte) (string, error) {
	kept, emptyReads := 0, 0
	for {
		n, err := input.Read(buf[kept : kept+scanReadSize])
		end := kept + n
		if name, hit := firstRule(contentRules, "", buf[:end]); hit {
			return name, nil
		}
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if n == 0 {
			emptyReads++
		} else {
			emptyReads = 0
		}
		if emptyReads >= 100 {
			return "", io.ErrNoProgress
		}
		kept = copy(buf, buf[max(0, end-scanOverlap):end])
	}
}

// screenEntry shares one lstat between the metadata observer and the clean-file
// ledger. A full screen must not double its filesystem calls to build a hint.
type screenEntry struct {
	fs.DirEntry
	info fs.FileInfo
	err  error
	read bool
}

func (d *screenEntry) Info() (fs.FileInfo, error) {
	if !d.read {
		d.info, d.err = d.DirEntry.Info()
		d.read = true
	}
	return d.info, d.err
}
