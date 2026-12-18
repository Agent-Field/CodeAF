package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Agent-Field/codeaf/internal/delegate/builtin"
	"github.com/Agent-Field/codeaf/internal/devbox"
)

// This file is the ONE SEAM every subcommand's flags are built and parsed at.
//
// It exists because the same three lines were copied into eight doors and left
// out of seven others, and the two halves disagreed about the one gesture every
// developer makes first. `codeaf doctor --help` printed Go's internal string
// `flag: help requested` and nothing else; `codeaf do --help` printed a usage
// block and then the same internal string under `error:` and left with 1. A
// Makefile that runs `codeaf do --help` to see whether the binary is healthy
// read a failing command, and a person read the word "error" under text that
// was not one.

// usageOut and usageErr are where help is written. They are variables rather
// than os.Stdout and os.Stderr spelled inline so a test can read back what was
// on the screen, which is the only way to check a claim about printed text.
var (
	usageOut io.Writer = os.Stdout
	usageErr io.Writer = os.Stderr
)

// exitHelped is what a door leaves with when the only thing it was asked for
// was its own usage.
//
// ASKING FOR HELP IS NOT A FAILURE. The text has already gone to stdout, the
// process has done exactly what it was told to, and the code is zero. It is an
// error value at all only because that is how a door hands the dispatch an exit
// code without printing an `error:` line over the top of its own output (see
// [exitStatus] and the switch in [execute]).
const exitHelped exitStatus = 0

// wrongCall is a door refusing a command line that did not name what it needs:
// ONE SENTENCE on stderr saying what was missing, and exit 2 — the same shape
// `codeaf update` gives a call it cannot carry out. The sentence comes from the
// door that knows its own grammar; nothing else is printed, so a person who
// typed too little reads one line rather than Go's flag dump or the whole usage
// table.
//
// IT IS exitStatus(2) AND NOT A PLAIN error: a plain error reaches the dispatch
// and leaves with 1 after an `error:` line, which is the rung for a machine that
// never started, not for a command line that was typed a word short.
func wrongCall(sentence string) error {
	fmt.Fprintln(usageErr, sentence)
	return exitStatus(2)
}

// commandFlags builds a subcommand's flag set.
//
// The flag package's own output is discarded HERE, once, rather than at eight
// call sites and nowhere else: on a bad flag the package printed its message
// and the whole flag list, and then the dispatch printed the same message a
// second time under `error:`, leaving the reader to work out that the two were
// one fact.
func commandFlags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

// parseCommandFlags is the other half of the seam, and the only place in this
// binary that decides what asking for help costs.
//
// Three outcomes and three exits: a clean parse returns nil and the command
// runs; `--help` prints the command's usage on STDOUT and leaves with 0; a real
// flag error prints one sentence and the same usage on STDERR and leaves with
// 1. Callers pass the arguments already reordered where they take positionals
// ([reorder]), because that reading belongs to the door's own grammar and not
// to this seam.
func parseCommandFlags(flags *flag.FlagSet, args []string) error {
	err := flags.Parse(args)
	switch {
	case err == nil:
		if parseWatcher != nil {
			parseWatcher(flags)
		}
		return nil
	case errors.Is(err, flag.ErrHelp):
		writeCommandUsage(usageOut, flags)
		return exitHelped
	default:
		// One sentence, and then the command's own text — never the flag
		// package's dump of the same list under a different spelling.
		fmt.Fprintln(usageErr, "error:", flagRefusal(flags.Name(), err))
		writeCommandUsage(usageErr, flags)
		// A flag that could not be read is the first rung of the one ladder:
		// nothing was attempted, so nothing ran (envelope.go).
		return exitCannotRun
	}
}

// flagRefusal is what a person reads when a flag was refused, and it is the
// flag package's fact said in this surface's own words.
//
// TWO DASHES, BECAUSE THAT IS WHAT THEY TYPED. Go writes `flag provided but not
// defined: -nosuchflag` and `invalid value "x" for flag -turns`, with one dash,
// on a surface where every other door — the usage table, the per-command page,
// this file's own [flagRows] — spells a word-length flag with two. Somebody
// scanning a screenful for their own typo is searching for `--nosuchflag`, and
// it is not there.
//
// AND A NEAR MISS IS NAMED. `do` has no `--yolo`, so a developer arriving from
// the conversation — where `--yolo` IS the word for this posture — met `error:
// flag provided but not defined: -yolo` and exit 1, with nothing on the screen
// connecting the word they knew to the thing they wanted. The refusal answers
// with the flag that does the job, or with why there is nothing to do.
//
// Anything this does not recognise is handed back unchanged: a sentence a
// flag's own [flag.Value] wrote is already in a person's words (count.go,
// wall.go), and rephrasing it here would be this seam talking over the door.
func flagRefusal(command string, err error) string {
	text := err.Error()
	if name, found := strings.CutPrefix(text, undefinedFlagPrefix); found {
		name = strings.TrimLeft(strings.TrimSpace(name), "-")
		refusal := "codeaf " + command + " has no --" + name + " flag"
		if instead := flagInstead(command, name); instead != "" {
			return refusal + " — " + instead
		}
		return refusal
	}
	// `invalid value "notanumber" for flag -turns: <what the flag takes>`. The
	// half after the colon belongs to the flag and is left exactly as written.
	if head, tail, found := strings.Cut(text, " for flag -"); found {
		if name, said, split := strings.Cut(tail, ": "); split {
			return head + " for flag --" + strings.TrimLeft(name, "-") + ": " + said
		}
	}
	return text
}

// undefinedFlagPrefix is the flag package's own opening for a flag it has never
// heard of. It is matched rather than re-implemented because it is the only
// thing that distinguishes that case from a value it could not read.
const undefinedFlagPrefix = "flag provided but not defined: "

// flagInstead is the second half of a near miss: what to do instead of the flag
// that was refused, on the door that refused it. Empty for a flag nobody has a
// better answer for, where the command's own usage under the refusal is the
// answer.
//
// `--yolo` IS THE ONE ENTRY, and it earns a table rather than an `if` because
// the vocabulary a person carries between the two surfaces is exactly what this
// is for: the conversation has `--yolo`, `do` and `exec` and `run` do not, and
// a word taught on one surface and refused on another with no explanation is
// the surface teaching a wrong thing.
func flagInstead(command, flag string) string {
	if flag != "yolo" {
		return ""
	}
	switch command {
	case "do", "run":
		// The one thing these two still stop for is money, and that flag is
		// named rather than described: it is the equivalent a person came here
		// looking for.
		return "nothing here stops to ask, and --yes-spend answers the one question a run can still stop on"
	case "exec":
		// `exec` has no --yes-spend and no plan to price: what bounds it is
		// --token-budget and --timeout, so promising a spend flag here would
		// send somebody looking for a flag this door does not have.
		return "nothing here stops to ask, and --token-budget and --timeout are what bound one pass"
	}
	return ""
}

// parseWatcher is told, once per door, what a clean parse actually produced.
//
// IT IS A TEST SEAM, and it is here for the same reason [renameNotice] is a
// variable rather than os.Stderr spelled inline: a claim about a rename — that
// the old spelling reaches the SAME DOOR and lands the SAME VALUE as the new
// one — cannot be checked from outside, because every door builds its flag set
// privately and then goes looking for a provider key. A test that could only
// watch stderr could check that a notice was printed and nothing else, which is
// the whole of what the rename tests used to check.
//
// It is nil in the shipped binary and this is the only line that reads it.
var parseWatcher func(*flag.FlagSet)

// writeCommandUsage is one command's whole account of itself: the shape it is
// called with, lifted out of [usageText] so the two can never disagree, then
// its flags, then the one line that says where the rest is.
func writeCommandUsage(w io.Writer, flags *flag.FlagSet) {
	shape := usageForCommand(flags.Name())
	if shape == "" {
		// A door with no line in the table — `codeaf engine`, which is
		// machinery a surface dials rather than a thing a person runs — still
		// says what it is called and what it takes.
		shape = "  codeaf " + flags.Name()
	}
	fmt.Fprintln(w, shape)
	if flags.Name() == "pair" {
		fmt.Fprint(w, pairNumericHelp)
	}
	if rows := flagRows(flags); rows != "" {
		fmt.Fprint(w, rows)
	}
	fmt.Fprintln(w)
	// EIGHTY CELLS, like every other line of help this binary prints. The
	// longer spelling of this sentence — "…for the environment table." — drew
	// eighty-three, so the one line under every per-command page was the one
	// line on it that wrapped.
	fmt.Fprintln(w, "run `codeaf --help` for every command, `codeaf help env` for the variables.")
}

// flagRows writes a flag set the way the usage table spells flags — two dashes
// for a word, one for a single letter. The flag package writes one dash for
// everything, so `codeaf --help` and `codeaf do --help` showed two conventions
// for the same flag and left a reader guessing whether both worked. They do;
// only one of them is written down.
func flagRows(flags *flag.FlagSet) string {
	var rows strings.Builder
	flags.VisitAll(func(f *flag.Flag) {
		// A HIDDEN FLAG IS NOT PRINTED. An old spelling kept working for one
		// release, and a single letter kept working forever, are both flags a
		// door answers to and neither is a flag a person should be taught to
		// type — printing them would make `--budget` and `--token-budget` read
		// as two knobs (rename.go).
		if _, _, hidden := hiddenFlag(f); hidden {
			return
		}
		placeholder, usage := flag.UnquoteUsage(f)
		// Two dashes for a word and one for a letter, which is exactly how the
		// table spells them: `--json`, `--timeout`, `-w`.
		head := "  --" + f.Name
		if len(f.Name) == 1 {
			head = "  -" + f.Name
		}
		if placeholder != "" {
			head += " " + placeholder
		}
		if shown := shownDefault(f); shown != "" {
			usage = strings.TrimSpace(usage) + " (default " + shown + ")"
		}
		rows.WriteString(head + "\n")
		for _, line := range wrapAt(usage, 74) {
			rows.WriteString("      " + line + "\n")
		}
	})
	if rows.Len() == 0 {
		return ""
	}
	return "\nflags:\n" + rows.String()
}

// shownDefault is the emptiness law on a usage page: a default of zero, empty
// or false is not a fact worth a parenthesis, and printing `(default 0)` beside
// half the flags in the binary buried the three defaults that matter.
func shownDefault(f *flag.Flag) string {
	switch strings.TrimSpace(f.DefValue) {
	case "", "0", "false", "0s":
		return ""
	}
	return f.DefValue
}

// wrapAt folds one flag's sentence to a width that fits an eighty-column
// terminal under the six-space indent the rows are written at.
//
// IT MEASURES DISPLAY CELLS, NOT BYTES. `len` was the measure, which is the
// number a terminal is not laid out in: a flag sentence carrying a `·`, an
// em dash or a quoted CJK model name counted two or three cells for every one
// it draws, so the rows wrapped short and ragged — and the one case that goes
// the other way, a combining accent, counts one byte too many for a mark that
// takes no cell at all. [ansi.StringWidth] is what the rest of this binary
// measures a row with.
func wrapAt(text string, width int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	lines := breakLong(words[0], width)
	for _, word := range words[1:] {
		last := len(lines) - 1
		if ansi.StringWidth(lines[last])+1+ansi.StringWidth(word) > width {
			lines = append(lines, breakLong(word, width)...)
			continue
		}
		lines[last] += " " + word
	}
	return lines
}

// breakLong cuts a single word that is WIDER THAN THE WHOLE COLUMN into pieces
// that fit it.
//
// A wrapper that only breaks at spaces cannot help here, and this page has a
// word no wrapper could have anticipated: several flags interpolate a DEFAULT
// PATH, and a path is one word of whatever length the machine makes it. Under a
// deep home directory `--db` and `--debug` drew a hundred and sixty-six cells
// into an eighty-column terminal, and the terminal folded them mid-word — the
// exact defect this function was written to prevent, arriving through the one
// door it could not see.
//
// It is the rule a sibling lane settled for prose, applied here: a token is left
// whole while it fits, and broken AT THE COLUMN when it cannot, because there is
// no horizontal scroll anywhere in this product and an over-wide line is not a
// line a reader can recover.
func breakLong(word string, width int) []string {
	if width < 1 || ansi.StringWidth(word) <= width {
		return []string{word}
	}
	var pieces []string
	for ansi.StringWidth(word) > width {
		head := ansi.Truncate(word, width, "")
		if head == "" {
			break
		}
		pieces = append(pieces, head)
		word = word[len(head):]
	}
	if word != "" {
		pieces = append(pieces, word)
	}
	return pieces
}

// longerCommands are the spellings that begin with another command's whole name
// and are dispatched somewhere else entirely. They are the only reason
// [commandLine] has to look past the words it was asked about.
//
// `run subharness` WAS THE FIRST ENTRY AND IS GONE, because the thing it was
// working around is gone. Its whole job was to stop `codeaf run --help`
// printing the saved-program runner's line as though it were the graph
// runner's, and a verb whose help needs a special case to say which of two
// commands it is, is a verb wearing two meanings: `run` now means one thing —
// run a saved program — and the static pipeline is `codeaf plan new|show|
// revise|run`, four lines that all begin `codeaf plan` and therefore cannot be
// mistaken for `codeaf run`'s.
//
// `cache clean` STAYS, and it is a different shape: `codeaf cache` and `codeaf
// cache clean` are one noun with two verbs on it, not one word meaning two
// things, and without this entry `codeaf cache --help` would print the
// destructive command's line under the harmless one's name.
var longerCommands = []string{"cache clean"}

// pageOnlyRows is the synopsis slots of flags that appear on a command's own
// help page and not in the front page's table: where the row to extend ends,
// and the same row with the flag in it. `--blinders` is the one today, on the two
// commands that take it (blinders.go).
var pageOnlyRows = map[string][2]string{
	"chat": {"[--debug] [--max-cost dollars]", "[--blinders] [--debug] [--max-cost dollars]"},
	"exec": {"[--out file] [--debug]", "[--out file] [--blinders] [--debug]"},
}

// usageForCommand lifts one command's lines out of [usageText].
//
// ONE SOURCE OF TRUTH: the shape of a command — what it is called, what it
// takes, what its exit codes mean — is written once, in the table `codeaf
// --help` prints, and every per-command usage is a reading of that table. A
// synopsis typed out a second time beside the flags would be stale by the next
// flag anybody added, which is the same defect the environment table's
// interpolated dollar figures were fixed for.
func usageForCommand(name string) string {
	if name == "devbox" {
		return devboxUsage
	}
	if name == "phone" || name == "phone serve" {
		return phoneUsage
	}
	// Collection editing has its own short reference page so the front page
	// can introduce organization without listing every membership operation.
	if name == "collections" {
		return collectionsUsage
	}
	lines := strings.Split(usageText, "\n")
	if strings.HasPrefix(name, "devbox ") {
		lines = strings.Split(devboxUsage, "\n")
	}
	var blocks []string
	for index := 0; index < len(lines); index++ {
		if !strings.HasPrefix(lines[index], "  codeaf ") {
			continue
		}
		block := []string{lines[index]}
		for next := index + 1; next < len(lines); next++ {
			following := lines[next]
			// A continuation is indented under the command it belongs to. A
			// blank line, the environment table, or the next command ends it.
			if strings.TrimSpace(following) == "" ||
				strings.HasPrefix(following, "  codeaf ") ||
				!strings.HasPrefix(following, "   ") {
				break
			}
			block = append(block, following)
			index = next
		}
		// The front page shares a row to stay inside its line cap, but each
		// command's own help needs its own shape. Only an explicit codeaf
		// prefix starts another command; pipes inside arguments or alternate
		// forms of the same command remain part of its synopsis.
		for at, shape := range strings.Split(block[0], " | codeaf ") {
			if at > 0 {
				shape = "  codeaf " + shape
			}
			if commandLine(shape, name) {
				own := append([]string{shape}, block[1:]...)
				blocks = append(blocks, strings.Join(own, "\n"))
			}
		}
	}
	// A FLAG THAT BELONGS ON ONE COMMAND'S OWN PAGE AND NOT ON THE FRONT ONE gets
	// its synopsis slot here, in the reading of the table rather than in the
	// table: the front page is the short list of what most people reach for.
	if swap, ok := pageOnlyRows[name]; ok {
		for at := range blocks {
			blocks[at] = strings.Replace(blocks[at], swap[0], swap[1], 1)
		}
	}
	// AND WHAT THE GROUP SAYS ONCE, EACH OF ITS PAGES SAYS TOO. The exit ladder
	// lives under the `hand it work` group rather than inside all three of its
	// verbs, which saved the reader of `codeaf --help` from being told the same
	// thing three times — and took it off `codeaf exec --help`, which is where
	// somebody writing a script goes to find out what a number means. It is read
	// from the same constant the group prints, so the two cannot disagree.
	if len(blocks) > 0 && handsWork(name) {
		blocks = append(blocks, handWorkFooter)
	}
	return strings.Join(blocks, "\n")
}

// handsWork reports whether this command is one of the three that hand work off
// and report an exit code for how it went.
func handsWork(name string) bool {
	switch name {
	case "do", "exec", "scout", "run":
		return true
	}
	return false
}

// commandLine reports whether one line of the table is this command's own.
func commandLine(line, name string) bool {
	fields := strings.Fields(strings.TrimSpace(line))
	wanted := strings.Fields(name)
	if len(wanted) == 0 || len(fields) < 1+len(wanted) || fields[0] != "codeaf" {
		return false
	}
	for index, word := range wanted {
		if fields[1+index] != word {
			return false
		}
	}
	for _, longer := range longerCommands {
		if strings.HasPrefix(longer, name+" ") && commandLine(line, longer) {
			return false
		}
	}
	return true
}

// askedForHelp is the same gesture read by a door that parses NO flags at all.
//
// `show` and `manual` take a positional and nothing else, so `codeaf show
// --help` answered `open --help: no such file or directory` — a filesystem
// error about a flag — and `codeaf models --help`, before `--refresh` gave it a
// flag set of its own, ran the command with the flag silently ignored. A person
// probing an unfamiliar command types this first and is owed the usage, not a
// stat error.
func askedForHelp(args []string) bool {
	for _, argument := range args {
		switch argument {
		case "-h", "-help", "--help":
			return true
		}
	}
	return false
}

// commandHelp answers that gesture for a door with no flag set of its own.
func commandHelp(name string) error {
	if name == "devbox" {
		writeCommandUsage(usageOut, devboxFlags("devbox", true, &devbox.Options{}))
		return exitHelped
	}
	if name == "cluster" {
		fmt.Fprint(usageOut, clusterHelp)
		return exitHelped
	}
	writeCommandUsage(usageOut, commandFlags(name))
	return exitHelped
}

// unknownCommand is what a typo is answered with.
//
// It used to be `unknown command "lgos"` followed by the entire usage text —
// every command and the whole environment table — so the one line that mattered
// scrolled off the top of the terminal and the obvious next step was never
// named. Now it is the miss, the nearest thing to it, and where the rest is.
func unknownCommand(typed string) error {
	if typed == "telemetry" {
		return fmt.Errorf("there is no `codeaf %s`.\n"+
			"turn counts off with CODEAF_TELEMETRY=off, DO_NOT_TRACK=1, or the telemetry switch in /settings.\n"+
			"docs/TELEMETRY.md lists what is sent.\nrun `codeaf --help` for every command", typed)
	}
	if nearest := nearestCommand(typed); nearest != "" {
		return fmt.Errorf("there is no `codeaf %s`. did you mean `codeaf %s`?\n"+
			"run `codeaf --help` for every command", typed, nearest)
	}
	return fmt.Errorf("there is no `codeaf %s`.\nrun `codeaf --help` for every command", typed)
}

// nearestCommand is the one thing a person wants after a typo: the command they
// meant. It answers only when the miss is close enough to be a slip of the
// fingers — one or two edits — because a confident wrong suggestion is worse
// than none.
func nearestCommand(typed string) string {
	typed = strings.ToLower(strings.TrimSpace(typed))
	if typed == "" {
		return ""
	}
	// TWO EDITS AND NO MORE. A slip of the fingers is one or two characters —
	// `lgos`, `doo`, `doctro` — and past that the nearest word in the list is
	// not what anybody meant: `quux` is three edits from `run`, and answering
	// with it would send somebody confidently to the wrong command.
	best, distance := "", 3
	for _, candidate := range commandWords() {
		if measured := editDistance(typed, candidate); measured < distance {
			best, distance = candidate, measured
		}
	}
	return best
}

// commandWords is every word the dispatch answers to: codeaf's own
// ([knownCommands]) and then the name of every program this build carries,
// which is a verb of its own (carried.go) and a typo of which deserves the same
// answer as a typo of `logs`.
//
// THE PROGRAMS ARE READ FROM THE BUILD'S LIST AT THE MOMENT OF ASKING, NOT
// WRITTEN INTO THE LITERAL BELOW. The literal is codeaf's own vocabulary and is
// read as source by internal/manual's terminal-verb gate; a program is on the
// list only in a build that carries it — none on Windows — so its name belongs
// to the list, and a literal naming it would be a verb this build may not have.
func commandWords() []string {
	words := append([]string(nil), knownCommands...)
	for _, program := range builtin.All() {
		words = append(words, program.Name)
	}
	return words
}

// knownCommands is every word the dispatch answers to, in the order the table
// introduces them. `engine`, `tick` and `wake` are deliberately absent for the
// same reason they are absent from the usage text: nothing types them. The
// programs this build carries are joined to it where it is read
// ([commandWords]).
var knownCommands = []string{
	"chat", "resume", "pair", "serve", "devbox", "devices", "cluster", "org", "task", "do", "plan", "revise", "run", "exec", "scout",
	"show", "models", "pool", "notebook", "collections", "competence", "services", "browser", "patch",
	"doc", "web", "image",
	"doctor",
	"logs", "cache", "rebuild", "why", "manual", "version", "help",
}

// editDistance is the ordinary Levenshtein distance, one row at a time.
func editDistance(from, to string) int {
	previous := make([]int, len(to)+1)
	current := make([]int, len(to)+1)
	for index := range previous {
		previous[index] = index
	}
	for row := 1; row <= len(from); row++ {
		current[0] = row
		for column := 1; column <= len(to); column++ {
			cost := 1
			if from[row-1] == to[column-1] {
				cost = 0
			}
			current[column] = min(previous[column]+1, min(current[column-1]+1, previous[column-1]+cost))
		}
		previous, current = current, previous
	}
	return previous[len(to)]
}
