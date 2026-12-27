// Package bare — the four pi wire tools. See truncate.go and editdiff.go for
// the matching/truncation logic this file drives.
package bare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/localfile"
	"github.com/Agent-Field/codeaf/internal/processgroup"
	"github.com/Agent-Field/codeaf/internal/regularfile"
	"github.com/Agent-Field/codeaf/internal/shell"
	"github.com/Agent-Field/codeaf/internal/textfile"
)

// readFileCeiling bounds what read and edit pull into memory from one file. A
// path that is not an ordinary file is refused before this matters; the bound
// is for an ordinary file that is enormous or growing as it is read.
const readFileCeiling = 256 << 20

// Tool is the shape every tool in this package wears, and the shape a
// surface registers one under.
// Name, Description, and Schema are sent verbatim on the wire; Execute
// returns the model-visible text, an isError flag (for pi's thrown-error
// semantics), and a Go error for harness-level failures only.
type Tool struct {
	Name        string
	Description string
	Schema      json.RawMessage
	Execute     func(ctx context.Context, args json.RawMessage) (text string, isError bool, err error)
	// staged is set by [StagedTool] and by nothing else, and it is unexported
	// so that stays true: see stage.go for why being safe to start early is a
	// tool's shape and never a claim it makes about itself.
	staged bool
}

// AllTools returns all seven pi tools in registry order: read, bash, edit,
// write, grep, find, ls. The first four are active by default (Tools returns
// them); grep, find, and ls are registered but inactive unless activated.
//
// It cuts results at pi's own caps, which is what a caller that cannot say how
// much room the model has should get. A caller that CAN say builds the same
// seven through [AllToolsCapped].
func AllTools(cwd string) []Tool { return AllToolsCapped(cwd, DefaultCaps()) }

// AllToolsCapped is [AllTools] with the belt's own result caps, derived from
// the model's context window by [CapsFor]. The caps reach the descriptions as
// well as the truncation: every number these seven tools quote is rendered
// from the pair they are actually applying.
func AllToolsCapped(cwd string, caps Caps) []Tool {
	caps = caps.resolve()
	return availableTools([]Tool{
		newReadTool(cwd, caps),
		newBashTool(cwd, caps),
		newEditTool(cwd),
		newWriteTool(cwd),
		newGrepTool(cwd, caps),
		newFindTool(cwd, caps),
		newLsTool(cwd, caps),
	})
}

// Tools returns the four default active pi tools in registry order: read,
// bash, edit, write. The schemas are the exact verbatim pi strings and go on
// the wire, so those bytes are pinned to pi's source; the descriptions are
// this package's own where a cap or a contract had to move (see the block of
// them below).
func Tools(cwd string) []Tool { return ToolsCapped(cwd, DefaultCaps()) }

// ToolsCapped is [Tools] with the belt's own result caps. See [AllToolsCapped].
func ToolsCapped(cwd string, caps Caps) []Tool {
	caps = caps.resolve()
	return availableTools([]Tool{
		newReadTool(cwd, caps),
		newBashTool(cwd, caps),
		newEditTool(cwd),
		newWriteTool(cwd),
	})
}

// ── wire schemas (verbatim from pi) ────────────────────────────────────────

// The schemas are the exact JSON pi sends on the wire. They are raw bytes
// rather than constructed maps so the wire is byte-for-byte stable and a test
// can pin it without ordering ambiguity; bash interpolates its one shared
// timeout ceiling into those bytes.

// THE WHOLE-NUMBER ARGUMENTS BELOW ARE DECLARED "integer", NOT "number", AND
// THAT IS THE ONE THING THIS FILE DOES NOT TAKE VERBATIM. JSON has no integers,
// so `"type":"number"` on an argument decoded into a Go int invites the form
// encoding/json refuses — several providers render every whole number as a
// float, and one of them sent `{"limit":10.0}` to a tool eleven times in a
// single turn. `timeout` stays `"number"`: it is a float64 and seconds really
// can be fractional. (internal/session/toolargs.go carries the other half of
// that fix, for the tools codeaf adds itself.)
const readSchemaJSON = `{"type":"object","properties":{"path":{"type":"string","description":"Path to the file to read (relative or absolute)"},"offset":{"type":"integer","description":"Line number to start reading from (1-indexed)"},"limit":{"type":"integer","description":"Maximum number of lines to read"}},"required":["path"],"additionalProperties":false}`

var bashSchemaJSON = `{"type":"object","properties":{"command":{"type":"string","description":"Bash command to execute"},"timeout":{"type":"number","description":"Timeout in seconds (optional; ` + strconv.Itoa(BashCeilingSeconds) + ` when unset)"}},"required":["command"],"additionalProperties":false}`

// BashCeilingSeconds is the bound a foreground bash call runs under when the
// model named no usable timeout of its own — ONE NUMBER, typed once, read by
// this tool, by the session's own law (internal/session.BashCeilingSeconds)
// and by the surface that counts down against it.
//
// There used to be no default here at all — pi's choice for a bare loop, and
// the wrong one for a worker nobody is watching: a headless leaf that ran
// `find / -name "luhn*"` held its node for the whole of the task's deadline,
// two of seven workers at once, with the run's own log saying only that the
// last model call was minutes ago. Ten minutes is longer than almost every
// build, test suite and script a worker runs in one call; a call that is meant
// to outlive it is a background job, which is a decision the model makes
// rather than one the clock makes for it. With a promoter present the bound is
// a handoff (promote.go); with none, the process group is killed and the call
// says so.
const BashCeilingSeconds = 600

// bashDefaultTimeout is the ceiling as a duration, seamed so a test can prove
// the bound without waiting ten minutes for it.
var bashDefaultTimeout = time.Duration(BashCeilingSeconds) * time.Second

const editSchemaJSON = `{"type":"object","properties":{"path":{"type":"string","description":"Path to the file to edit (relative or absolute)"},"edits":{"type":"array","items":{"type":"object","properties":{"oldText":{"type":"string","description":"Exact text for one targeted replacement. It must be unique in the original file and must not overlap with any other edits[].oldText in the same call."},"newText":{"type":"string","description":"Replacement text for this targeted edit."}},"required":["oldText","newText"],"additionalProperties":false},"description":"One or more targeted replacements. Each edit is matched against the original file, not incrementally. Do not include overlapping or nested edits. If two changes touch the same block or nearby lines, merge them into one edit instead."}},"required":["path","edits"],"additionalProperties":false}`

const writeSchemaJSON = `{"type":"object","properties":{"path":{"type":"string","description":"Path to the file to write (relative or absolute)"},"content":{"type":"string","description":"Content to write to the file"}},"required":["path","content"],"additionalProperties":false}`

const grepSchemaJSON = `{"type":"object","properties":{"pattern":{"type":"string","description":"Search pattern (regex or literal string)"},"path":{"type":"string","description":"Directory or file to search (default: current directory)"},"glob":{"type":"string","description":"Filter files by glob pattern, e.g. '*.ts' or '**/*.spec.ts'"},"ignoreCase":{"type":"boolean","description":"Case-insensitive search (default: false)"},"literal":{"type":"boolean","description":"Treat pattern as literal string instead of regex (default: false)"},"context":{"type":"integer","description":"Number of lines to show before and after each match (default: 0)"},"limit":{"type":"integer","description":"Maximum number of matches to return (default: 100)"}},"required":["pattern"],"additionalProperties":false}`

const findSchemaJSON = `{"type":"object","properties":{"pattern":{"type":"string","description":"Glob pattern to match files, e.g. '*.ts', '**/*.json', or 'src/**/*.spec.ts'"},"path":{"type":"string","description":"Directory to search in (default: current directory)"},"limit":{"type":"integer","description":"Maximum number of results (default: 1000)"}},"required":["pattern"],"additionalProperties":false}`

const lsSchemaJSON = `{"type":"object","properties":{"path":{"type":"string","description":"Directory to list (default: current directory)"},"limit":{"type":"integer","description":"Maximum number of entries to return (default: 500)"}},"required":[],"additionalProperties":false}`

// EVERY NUMBER IN A DESCRIPTION IS RENDERED FROM THE CAP IN FORCE. The figures
// below are what the model plans its reading around — how much of a file it
// gets, when to page — and a belt that quotes 50KB while cutting at 6 is a belt
// that teaches the model a fact about the machine that is not true. So the five
// descriptions that carry a limit — read, bash, grep, find and ls — are built at
// belt time from [Caps], which is why they are functions and their two
// neighbours are still constants: edit and write quote no number at all.
//
// They are also the CONTRACT and nothing else. What a tool is for, and which
// road a piece of work belongs on, is the page's own table (beltfacts.go's
// `## Work or words`) stated once — not a policy paragraph repeated in front of
// every request on the belt.

func readDescription(caps Caps) string {
	return fmt.Sprintf("Read a file. Text, or an image (jpg, png, gif, webp, bmp) which comes back as an attachment. Text is cut at %d lines or %s, whichever comes first; page the rest with offset/limit. Each call is one round trip; an already-read range answers as a pointer.", caps.MaxLines, sizeWord(caps.MaxBytes))
}

// ── what a read result's text can conclude about the file ────────────────────

// ReadPagingFooter reports whether a read result's text carries either of the
// two paging footers [readTool] appends. The converse is the ONLY door the
// holder of those bytes learns the file ended inside what it got: the footers
// are the tool's own sentences, built here and matched here, so the session's
// ledger reads the format at its one seam instead of guessing at strings.
func ReadPagingFooter(text string) bool {
	return strings.Contains(text, "[Showing lines ") || strings.Contains(text, " more lines in file.")
}

// ReadContentless reports whether a successful read answer carried no file
// bytes at all. The ONE such answer is the exceeds-limit line diagnostic
// [readTool] emits instead of content, and the held-ranges ledger must never
// record it as bytes the conversation holds.
func ReadContentless(text string) bool {
	return strings.HasPrefix(text, "[Line ") && strings.Contains(text, " exceeds ")
}

func bashDescription(caps Caps) string {
	return fmt.Sprintf("Execute a bash command in the current working directory. Returns stdout and stderr, cut to the last %d lines or %s, whichever comes first; when it is cut the whole output is saved to a temp file the result names. Optionally provide a timeout in seconds.", caps.MaxLines, sizeWord(caps.MaxBytes))
}

// The merge sentence owns the whole of it; "do not include large unchanged
// regions to connect distant changes" said the same thing twice.
const editDescription = "Edit a single file using exact text replacement. Every edits[].oldText must match a unique, non-overlapping region of the original file. If two changes affect the same block or nearby lines, merge them into one edit instead of emitting overlapping edits."

const writeDescription = "Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories."

func grepDescription(caps Caps) string {
	return fmt.Sprintf("Search contents; returns path:line:match. Respects .gitignore. Default cap: 100 matches or %s; lines clipped to 500 chars.", sizeWord(caps.MaxBytes)) + grepSafetyDescription()
}

func findDescription(caps Caps) string {
	return fmt.Sprintf("Search file paths by glob. Respects .gitignore. Returns relative paths, capped at 1000 results or %s.", sizeWord(caps.MaxBytes))
}

func lsDescription(caps Caps) string {
	return fmt.Sprintf("List directory contents, sorted alphabetically, with '/' after directories and dotfiles included. Capped at 500 entries or %s.", sizeWord(caps.MaxBytes))
}

// ── path resolution ────────────────────────────────────────────────────────

// ResolvePath is [resolveToCwd] for the wrappers the session fits around
// these tools: write's append mode reads the file the inner write will land
// on, and resolving that path any other way would be a second, driftable copy
// of pi's normalization.
func ResolvePath(path, cwd string) string { return resolveToCwd(path, cwd) }

// resolveToCwd mirrors pi's path-utils.js:resolveToCwd. It expands ~, strips
// a leading @, normalizes unicode spaces, and resolves the path against cwd.
// On Unix the ~ expansion and unicode-space normalization are the only
// non-obvious parts.
func resolveToCwd(path, cwd string) string {
	normalized := normalizePath(path)
	if filepath.IsAbs(normalized) {
		return filepath.Clean(normalized)
	}
	return filepath.Clean(filepath.Join(cwd, normalized))
}

// normalizePath mirrors pi's normalizePath with normalizeUnicodeSpaces and
// stripAtPrefix options: unicode spaces → regular space, strip leading @,
// expand ~ — plus one rule of this program's own, [stripFileScheme].
func normalizePath(path string) string {
	normalized := stripFileScheme(unicodeSpaces.Replace(path))
	if strings.HasPrefix(normalized, "@") {
		normalized = normalized[1:]
	}
	home, err := os.UserHomeDir()
	if err == nil {
		if normalized == "~" {
			return home
		}
		if strings.HasPrefix(normalized, "~/") {
			return filepath.Join(home, normalized[2:])
		}
	}
	return normalized
}

// stripFileScheme turns a file:// URI back into the path inside it, and leaves
// everything else exactly as it was.
//
// THIS PROGRAM HANDS THE MODEL file:// URIs AND THEN TELLS IT TO READ THEM. A
// row of the project's task record carries its transcript and its artifact as
// URIs rather than bare paths, because one of the two is sometimes a branch and
// a reader should not have to guess which kind of thing it is holding
// (internal/session/task_index.go's taskURI); the "@" pointer block spells them
// the same way. So "read the transcript URI" — which is the whole of how a
// question about work that already ran gets answered — arrives here as
// `file:///…/tasks/20260819-120133_7.jsonl`, which is not an absolute path, gets
// joined to the working directory, and fails on a file nobody named. The scheme
// comes off at the one door every path tool already passes through, so the
// address this program PRINTS is the address its own tools ACCEPT.
//
// NOTHING IS PERCENT-DECODED. Those URIs are minted by concatenation and were
// never encoded, so a `%` in them is a `%` in the filename; decoding would
// corrupt exactly the paths this exists to open.
func stripFileScheme(path string) string {
	const scheme = "file://"
	if len(path) < len(scheme) || !strings.EqualFold(path[:len(scheme)], scheme) {
		return path
	}
	rest := path[len(scheme):]
	// file://localhost/… is the same file as file:///…; any other authority
	// names another machine, and this program has no hands there — so it is left
	// spelled as it was, to fail as the path it is rather than silently reading
	// something local.
	if trimmed := strings.TrimPrefix(rest, "localhost"); strings.HasPrefix(trimmed, "/") {
		rest = trimmed
	}
	if drive := localfile.DrivePath(rest); drive != "" {
		return drive
	}
	if !strings.HasPrefix(rest, "/") {
		return path
	}
	return rest
}

// unicodeSpaces replaces the same set pi's paths.js does: U+00A0,
// U+2000-U+200A, U+202F, U+205F, U+3000.
var unicodeSpaces = strings.NewReplacer(
	"\u00A0", " ",
	"\u2000", " ",
	"\u2001", " ",
	"\u2002", " ",
	"\u2003", " ",
	"\u2004", " ",
	"\u2005", " ",
	"\u2006", " ",
	"\u2007", " ",
	"\u2008", " ",
	"\u2009", " ",
	"\u200A", " ",
	"\u202F", " ",
	"\u205F", " ",
	"\u3000", " ",
)

// ── read tool ─────────────────────────────────────────────────────────────

func newReadTool(cwd string, caps Caps) Tool {
	return readTool(cwd, caps)
}

// ReadTool returns the ordinary read hand with a smaller content budget. Its
// paths, line offsets, errors and continuation footers are otherwise identical.
// This is for belts that reserve part of their total result bound for the
// footer; values outside the ordinary range use the ordinary 50KB ceiling.
func ReadTool(cwd string, maxBytes int) Tool {
	// ONLY THE BYTE BUDGET IS THE CALLER'S HERE. A composed belt is reserving
	// room for its own footer, which is a statement about bytes and about
	// nothing else — scaling the line cap down with it would cut a thin file
	// that fits the budget whole, which is a behaviour change no caller asked
	// for. A belt sizing itself to a model's window says so with [CapsFor].
	caps := DefaultCaps()
	if maxBytes > 0 && maxBytes < caps.MaxBytes {
		caps.MaxBytes = maxBytes
	}
	return readTool(cwd, caps)
}

func readTool(cwd string, caps Caps) Tool {
	caps = caps.resolve()
	maxBytes := caps.MaxBytes
	return Tool{
		Name:        "read",
		Description: readDescription(caps),
		Schema:      json.RawMessage(readSchemaJSON),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var p struct {
				Path   string `json:"path"`
				Offset *int   `json:"offset"`
				Limit  *int   `json:"limit"`
			}
			if err := json.Unmarshal(args, &p); err != nil {
				return RejectArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
			}
			absPath := resolveToCwd(p.Path, cwd)
			data, err := regularfile.ReadWhole(absPath, readFileCeiling)
			if refusal := regularfile.Refusal(p.Path, err); refusal != "" {
				return refusal, true, nil
			}
			if err != nil {
				return "Error reading file: " + err.Error(), true, nil
			}
			textContent, _, err := textfile.Decode(data)
			if err != nil {
				return "Error reading file: " + err.Error(), true, nil
			}
			allLines := strings.Split(textContent, "\n")
			totalFileLines := len(allLines)

			startLine := 0
			if p.Offset != nil {
				startLine = *p.Offset - 1
				if startLine < 0 {
					startLine = 0
				}
			}
			startLineDisplay := startLine + 1

			if startLine >= len(allLines) {
				offset := startLine + 1
				if p.Offset != nil {
					offset = *p.Offset
				}
				return fmt.Sprintf("Offset %d is beyond end of file (%d lines total)", offset, len(allLines)), true, nil
			}

			var selectedContent string
			userLimitedLines := -1
			if p.Limit != nil {
				endLine := startLine + *p.Limit
				if endLine > len(allLines) {
					endLine = len(allLines)
				}
				selectedContent = strings.Join(allLines[startLine:endLine], "\n")
				userLimitedLines = endLine - startLine
			} else {
				selectedContent = strings.Join(allLines[startLine:], "\n")
			}

			truncation := truncateHeadAt(selectedContent, caps.MaxLines, caps.MaxBytes)

			if truncation.firstLineExceedsLimit {
				firstLineSize := formatSize(byteLength(allLines[startLine]))
				return fmt.Sprintf("[Line %d is %s, exceeds %s limit. Use bash: sed -n '%dp' %s | head -c %d]", startLineDisplay, firstLineSize, formatSize(maxBytes), startLineDisplay, p.Path, maxBytes), false, nil
			}

			if truncation.truncated {
				endLineDisplay := startLineDisplay + truncation.outputLines - 1
				nextOffset := endLineDisplay + 1
				if truncation.truncatedBy == "lines" {
					return truncation.content + fmt.Sprintf("\n\n[Showing lines %d-%d of %d. Use offset=%d to continue.]", startLineDisplay, endLineDisplay, totalFileLines, nextOffset), false, nil
				}
				return truncation.content + fmt.Sprintf("\n\n[Showing lines %d-%d of %d (%s limit). Use offset=%d to continue.]", startLineDisplay, endLineDisplay, totalFileLines, formatSize(maxBytes), nextOffset), false, nil
			}

			if userLimitedLines >= 0 && startLine+userLimitedLines < len(allLines) {
				remaining := len(allLines) - (startLine + userLimitedLines)
				nextOffset := startLine + userLimitedLines + 1
				return truncation.content + fmt.Sprintf("\n\n[%d more lines in file. Use offset=%d to continue.]", remaining, nextOffset), false, nil
			}

			return truncation.content, false, nil
		},
	}
}

// ── bash tool ──────────────────────────────────────────────────────────────

const maxTimeoutMs = 2147483647

type bashOutputKey struct{}

type bashExitKey struct{}

// WithBashExit returns a context whose bash call reports the exit status of the
// process it ran, once, and only when the process ended on the ordinary path
// with a status somebody saw. It is the structured answer to "did the command
// actually run to its end in this call": it is NEVER called for rejected
// arguments, a failed start, a timeout, a cancellation, a call handed to the
// job registry, or a wait that produced no status, so a caller never has to
// read the result text to learn any of those.
//
// OBSERVERS CHAIN. A context that already carries one keeps it: the new
// observer is told first and the one it wraps after, so a caller that adds its
// own never takes the status from a caller further out.
func WithBashExit(ctx context.Context, observe func(code int)) context.Context {
	if observe == nil {
		return ctx
	}
	if outer, _ := ctx.Value(bashExitKey{}).(func(int)); outer != nil {
		inner := observe
		observe = func(code int) {
			inner(code)
			outer(code)
		}
	}
	return context.WithValue(ctx, bashExitKey{}, observe)
}

// WithBashOutput is a context whose shell calls mirror their raw output to
// output as it arrives, the way [RunBash] does for a command the person typed.
func WithBashOutput(ctx context.Context, output io.Writer) context.Context {
	if output == nil {
		return ctx
	}
	return context.WithValue(ctx, bashOutputKey{}, output)
}

// WithoutBashOutput is a context whose shell calls mirror nothing, whatever
// writer a caller further out set: a call nested in another must not write
// into the row of the call around it.
func WithoutBashOutput(ctx context.Context) context.Context {
	return context.WithValue(ctx, bashOutputKey{}, nil)
}

// RunBash runs the ordinary non-interactive shell and mirrors its raw output to
// a caller-owned writer as it arrives. The runner retains its normal bounds,
// cancellation, process isolation and spill handling.
func RunBash(ctx context.Context, cwd string, args json.RawMessage, caps Caps, output io.Writer) (string, bool, error) {
	return newBashTool(cwd, caps).Execute(WithBashOutput(ctx, output), args)
}

// BashToolCapped is bash alone, built as [AllToolsCapped] builds it, for a
// caller that needs only the shell; ok is false where bash is not available.
func BashToolCapped(cwd string, caps Caps) (tool Tool, ok bool) {
	tools := availableTools([]Tool{newBashTool(cwd, caps.resolve())})
	if len(tools) == 0 {
		return Tool{}, false
	}
	return tools[0], true
}

func newBashTool(cwd string, caps Caps) Tool {
	caps = caps.resolve()
	return Tool{
		Name:        "bash",
		Description: bashDescription(caps),
		Schema:      json.RawMessage(bashSchemaJSON),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			// When the call was asked for, so a cut can say how long it ran
			// rather than merely that it was cut. It is the only figure a leaf
			// ever learns about the pace of the machine it is on, and it is what
			// tells the model whether to scope the command or abandon it.
			began := time.Now()
			var p struct {
				Command string   `json:"command"`
				Timeout *float64 `json:"timeout"`
			}
			if err := json.Unmarshal(args, &p); err != nil {
				return RejectArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
			}

			// Validate timeout.
			var timeoutMs int
			timeoutSet := false
			if p.Timeout != nil {
				timeoutSet = true
				tv := *p.Timeout
				if !isFinite(tv) || tv <= 0 {
					return RejectArguments(ctx, "Invalid timeout: must be a finite number of seconds"), true, nil
				}
				ms := int(tv * 1000)
				if ms > maxTimeoutMs {
					return RejectArguments(ctx, fmt.Sprintf("Invalid timeout: maximum is %s seconds", trimFloat(float64(maxTimeoutMs)/1000))), true, nil
				}
				timeoutMs = ms
			}
			// A CALL THAT NAMED NO TIMEOUT IS BOUNDED, NOT UNBOUNDED — see
			// BashCeilingSeconds. A figure the model did set is honoured as it
			// always was, however large.
			if !timeoutSet {
				timeoutSet = true
				timeoutMs = int(bashDefaultTimeout / time.Millisecond)
			}

			// Check cwd exists.
			if _, err := os.Stat(cwd); os.IsNotExist(err) {
				return fmt.Sprintf("Working directory does not exist: %s\nCannot execute bash commands.", cwd), true, nil
			}

			// THE OUTPUT HAS TO EXIST BEFORE THE COMMAND ENDS, which is what
			// [StreamingShell] and [StreamingEnv] buy: a command whose output is
			// held in a 4KB buffer until it exits is a command that looks dead to
			// anybody reading its log, and a long one gets killed for it
			// (streaming.go states the whole case).
			shell, shellArgs, shellErr := StreamingShell(p.Command)
			if shellErr != nil {
				return shellErr.Error(), true, nil
			}

			// THE COMMAND IS NOT BOUND TO THE CONTEXT, and the watcher below
			// does the binding by hand. exec.CommandContext's own watcher kills
			// the group on cancel and then force-closes the output pipes after
			// WaitDelay — which is exactly right for a call that ends with its
			// turn, and fatal for one that has been PROMOTED into a job that is
			// supposed to outlive it (promote.go). The cancel semantics are
			// unchanged: SIGKILL to the whole group, the moment ctx is done.
			// Detached — a new session, not just a new group. The kill
			// semantics are identical (a session leader leads its own group),
			// and what the detachment buys is the terminal: a command that
			// opens /dev/tty — a CLI that is itself a screen — is refused
			// instead of drawing over the surface that ran it. Measured on two
			// review CLIs promoted to jobs, whose frames landed across the top
			// of a running conversation.
			// A COMMAND THAT LEAVES A BACKGROUND CHILD SHARING ITS STDOUT MUST
			// STILL COST ITS TIMEOUT AND NOTHING MORE. Killing the shell is not
			// enough on its own: Stdout and Stderr below are an in-process
			// writer, so Go hands the child a pipe, and Wait blocks until EVERY
			// holder of the write end is gone — a grandchild that escaped the
			// process group (its own setsid, a daemon that re-parented) holds it
			// open forever, and the caller waiting on this call waits with it.
			// The kill reaches the whole group rather than the shell alone, and
			// WaitDelay force-closes the pipes shortly after the shell itself is
			// gone for anything that survived. The defence is internal/exec's,
			// verbatim (tools.go, jobs.go), for a fault that was observed there
			// first.
			// A CALL UNDER A HARD LIMIT MARKS EVERY PROCESS IT STARTS, so the
			// limit can end a child that left the group (command_limit.go).
			env := StreamingEnv()
			limit, marker := commandLimitFrom(ctx), ""
			if limit > 0 {
				marker = processgroup.NewMarker()
				env = append(env, processgroup.CommandMarkerEnv+"="+marker)
			}
			cmd, err := executor.For(ctx).In(cwd).Command(context.WithoutCancel(ctx), executor.ExecRequest{
				Argv: append([]string{shell}, shellArgs...), Env: env,
				Group: executor.GroupSession, WaitDelay: 3 * time.Second,
			})
			if err != nil {
				return "Failed to start command: " + err.Error(), true, nil
			}

			// Interleave stdout+stderr in arrival order. Setting both
			// cmd.Stdout and cmd.Stderr to the same writer lets Go's exec
			// package copy both streams into one buffer, preserving the
			// arrival order the way pi does with a single onData callback
			// for both child.stdout and child.stderr. Using separate pipes
			// with goroutines raced: cmd.Wait closes the pipes before the
			// goroutines drain the last chunk.
			acc := newOutputAccumulator(caps)
			acc.observer, _ = ctx.Value(bashOutputKey{}).(io.Writer)
			cmd.Stdout = acc
			cmd.Stderr = acc

			if err := processgroup.Start(cmd); err != nil {
				return startFailedText(runtime.GOOS, err), true, nil
			}

			// THE SEAT IS TOLD WHICH GROUP THIS IS, so a record of the call can end
			// it if codeaf dies before the call does (executor.Spawned).
			executor.Spawned(ctx, cmd.Process.Pid)

			// The call is now a thing somebody else could take (promote.go).
			// Everything that can end it goes through this handle from here on,
			// so exactly one of the four racers wins.
			call := newBashCall(p.Command, cmd, acc, ctx)
			over := make(chan struct{})
			defer close(over)
			watchCancel(ctx, call, over)

			promoter := bashPromoterFrom(ctx)
			if promoter != nil {
				if finished := promoter.Started(call); finished != nil {
					defer finished()
				}
			}

			// ONE Wait, IN A GOROUTINE, because the call may be handed over
			// while the process is still running and Go permits exactly one
			// wait per command. The exit code goes to whoever adopts the call;
			// the error comes back here for the ordinary ending.
			waitCh := make(chan error, 1)
			guard.Go("exec/bare wait", func() {
				err := cmd.Wait()
				call.exit <- exitCodeFromWait(err)
				waitCh <- err
			})

			// THE TIMEOUT IS A HANDOFF WHERE SOMEBODY IS THERE TO TAKE IT.
			// With no promoter it is what it always was — the process group is
			// killed and the call says so.
			var timer *time.Timer
			if timeoutSet {
				timer = time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
					if promoter != nil && promoter.TimedOut(call) {
						return
					}
					if !call.closeTimedOut() {
						return
					}
					if limit > 0 {
						endLimited(cmd, marker)
						return
					}
					killProcessGroup(cmd)
				})
			}

			var waitErr error
			select {
			case waitErr = <-waitCh:
				// A call adopted in the same breath as its own exit keeps the
				// adoption: the process is the adopter's now, and the exit code
				// is already on its way to it.
				if answer, isError, adopted := call.close(); adopted {
					if timer != nil {
						timer.Stop()
					}
					return answer, isError, nil
				}
			case <-ctx.Done():
				// THE ARM THAT ENDS THE WAIT ENDS THE COMMAND. This arm used to
				// say [watchCancel] had already SIGKILLed the group by the time it
				// could be taken, and nothing ordered that. Returning from here
				// closes `over`, and a watcher that had not reached its select
				// yet then finds both of its cases ready, is handed one at random,
				// and on `over` sends no kill. That is every cancel that arrives
				// as the command starts: a run's dollar limit reached on the very
				// call that issued the command, a wall that fires in the same
				// instant, a context already done. The command is a detached
				// session leader, so it lived on under no parent, in a folder
				// that was then removed. So the kill is sent HERE, by the one
				// goroutine that is certain to see the cancellation, and the
				// watcher stays for the stretch before this select is reached. A
				// second SIGKILL to a group that is gone is answered ESRCH and
				// changes nothing.
				//
				// AN ADOPTED CALL IS NOT KILLED, and answers with its adoption:
				// the process is the adopter's, and which of two ready cases this
				// select was handed does not change whose it is.
				if answer, isError, adopted := call.close(); adopted {
					if timer != nil {
						timer.Stop()
					}
					return answer, isError, nil
				}
				// A PROCESS ALREADY REAPED IS NOT SIGNALLED. When the exit and the
				// cancellation were both ready its pid is free to be somebody
				// else's, so the kill goes only to a command still running.
				select {
				case waitErr = <-waitCh:
				default:
					killProcessGroup(cmd)
				}
				// THE CANCELLATION ENDS THE WAIT, AND THE REAPER FINISHES BEHIND
				// US. The group has been SIGKILLed above; what was
				// still being waited for is `cmd.Wait`, and Wait does not return
				// while ANY holder of the output pipe is alive — a grandchild
				// that escaped the group (its own setsid, a daemon that
				// re-parented) holds it until `WaitDelay` forces the pipes shut
				// three seconds later. Three seconds is not long, and it was
				// three seconds of a person's stop that the person could not end,
				// which is the whole subject of issue #265.
				//
				// WHAT COMES BACK IS WHAT THE COMMAND HAD SAID SO FAR, which is
				// why this arm can be taken at all: the output is accumulated as
				// it arrives rather than read at the end, so a cut test runner
				// still names every check it reached. The tail below reads
				// `ctx.Err()` and spells it "Command aborted", exactly as it
				// already did for a cancellation that arrived a moment earlier.
				//
				// The wait goroutine keeps running and both channels it writes to
				// are buffered, so it parks on neither: it reaps the process and
				// exits on its own. Nothing is leaked and nothing is waited for.
			case <-call.promoted:
				if timer != nil {
					timer.Stop()
				}
				answer, isError, _ := call.close()
				return answer, isError, nil
			}
			if timer != nil {
				timer.Stop()
			}
			// SEALED UNDER THE ACCUMULATOR'S OWN LOCK, because the writer may
			// still be running. The three acts below used to be three unlocked
			// calls, which was safe only while this function could not be reached
			// before `cmd.Wait` returned — and the cancellation arm above is
			// exactly a way to reach it while the pipes are still being copied.
			snapshot := acc.sealed()
			text := snapshot.content
			if text == "" {
				text = "(no output)"
			}
			if snapshot.truncated {
				text += formatBashTruncationFooter(snapshot)
			}

			if call.wasTimedOut() {
				reportBashInterruption(ctx, "timed out")
				// The bound that was APPLIED, which is the model's own figure
				// or the ceiling it was given in place of one.
				timeoutSecs := timeoutMs / 1000
				text = appendStatus(text, fmt.Sprintf("Command timed out after %d seconds", timeoutSecs))
				// The hard limit, and not a model's shorter timeout, is what
				// fired: its line leads, for the step's transcript.
				if limit > 0 && timeoutMs >= limit*1000 {
					text = TimedOutLine(limit) + "\n" + text
				}
				return text, true, nil
			}

			// A CUT COMMAND SAYS SO, AND SAYS WHAT IT HAD. The test used to be
			// for cancellation alone, and the bound that actually fires here is
			// a DEADLINE — whatever room the caller narrowed onto this call —
			// so a SIGKILLed command came back as a clean success with
			// truncated output and the model reasoned from it.
			//
			// The output so far is the point. It is accumulated as the command
			// writes it (newOutputAccumulator, and StreamingShell so the bytes
			// actually arrive), so a test runner cut at nine minutes still names
			// every check it reached; that answers "does a check for this exist"
			// even when it can never answer "did this work break something". The
			// model reads the cut, sees the pace, and can scope the next one.
			//
			// A PERSON'S INTERRUPT IS NOT A CUT. Cancellation is somebody
			// stopping the turn, and the duration says nothing about pace;
			// it is reported as aborted, which is the word the session's
			// promotion rule and its record reader (why.go) both hold to, so
			// an interrupted command is never carried on as a background job.
			if errors.Is(ctx.Err(), context.Canceled) {
				reportBashInterruption(ctx, "cancelled")
				return appendStatus(text, "Command aborted"), true, nil
			}
			if ctx.Err() != nil {
				reportBashInterruption(ctx, "timed out")
				return commandCutWords(began, text), true, nil
			}

			// AN UNKNOWN ENDING IS NOT A CLEAN ONE. A shell that answered with no
			// exit status at all — the wait itself failed — used to fall through
			// to success here, and a check whose process nobody saw end was then
			// read as a check that passed.
			exitCode := exitCodeFromWait(waitErr)
			if exitCode == exitUnknown {
				return appendStatus(text, "Command ended without an exit status"), true, nil
			}
			if observe, _ := ctx.Value(bashExitKey{}).(func(int)); observe != nil {
				observe(exitCode)
			}
			if exitCode != 0 {
				return appendStatus(text, ExitStatusLine(exitCode)), true, nil
			}

			return text, false, nil
		},
	}
}

// startFailedText is the bash tool's result when the shell never started. A
// refusal the platform can explain puts that reason on the first line, which is
// the line a failed step's summary shows, with the advice and the platform's own
// words below it; every other failure keeps the plain one-line form.
func startFailedText(goos string, err error) string {
	reason, advice := shell.StartFailure(goos, err)
	if reason == "" {
		return "Failed to start command: " + err.Error()
	}
	return "Failed to start command: " + reason + "\n" + advice + "\nWindows said: " + err.Error()
}

// ExitStatusLine is the status line a non-zero exit appends to bash's output,
// exported so a caller that receives the code as data ([WithBashExit]) can
// take the line back off without spelling it a second time.
func ExitStatusLine(code int) string { return fmt.Sprintf("Command exited with code %d", code) }

// appendStatus mirrors pi's bash.js:appendStatus: join text and status with
// "\n\n", or just status if text is empty.
func appendStatus(text, status string) string {
	if text == "" {
		return status
	}
	return text + "\n\n" + status
}

// exitUnknown is the code for a wait that produced no exit status at all.
const exitUnknown = -1

// exitCodeFromWait is the exit status a cmd.Wait() error carries, in the
// shell's own convention, and never a zero it did not see.
//
//   - A PROCESS A SIGNAL KILLED is 128 plus the signal, as a shell reports it
//     (137 for SIGKILL). os.ProcessState.ExitCode answers -1 for one, and that
//     -1 used to be read as a success by every caller of this tool.
//   - exec.ErrWaitDelay is a process that EXITED ZERO whose output pipes a
//     grandchild held open past WaitDelay (Go returns an ExitError instead when
//     the exit was non-zero), so it is a zero.
//   - Anything else is [exitUnknown]: nobody saw the process end.
func exitCodeFromWait(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return exitUnknown
	}
	if status, ok := exitErr.Sys().(interface {
		Signaled() bool
		Signal() syscall.Signal
	}); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	if code := exitErr.ExitCode(); code >= 0 {
		return code
	}
	return exitUnknown
}

// getShellConfig mirrors pi's shell.js:getShellConfig on Unix: /bin/bash if
// it exists, then bash on PATH, then fallback to sh. Windows instead uses the
// engine's native bash, and refuses before a command can reach a WSL launcher.
// Its arguments end with command, run under [shell.PipefailArgs] like every
// other bash door.
func getShellConfig(command string) (string, []string, error) {
	program, flags, err := shell.Preferred()
	if err != nil {
		return "", nil, err
	}
	return program, shell.PipefailArgs(program, flags, command), nil
}

// killProcessGroup sends SIGKILL to the process group, mirroring pi's
// killProcessTree.
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := processgroup.Kill(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
	}
}

// isFinite checks whether a float64 is finite (not NaN or Inf), matching
// JS Number.isFinite.
func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// ── edit tool ──────────────────────────────────────────────────────────────

func newEditTool(cwd string) Tool {
	return Tool{
		Name:        "edit",
		Description: editDescription,
		Schema:      json.RawMessage(editSchemaJSON),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			// prepareEditArguments: parse the input, accepting string-encoded
			// edits arrays and legacy oldText/newText.
			edits, path, err := prepareEditArguments(args)
			if err != nil {
				MarkArgumentRejection(ctx)
				return err.Error(), true, nil
			}
			if len(edits) == 0 {
				return RejectArguments(ctx, "Edit tool input is invalid. edits must contain at least one replacement."), true, nil
			}

			absPath := resolveToCwd(path, cwd)

			return withFileMutationQueue(absPath, func() (string, bool, error) {
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}

				// Check if file exists.
				if _, err := os.Stat(absPath); err != nil {
					if ctx.Err() != nil {
						return "Operation aborted", true, nil
					}
					errMsg := "ENOENT"
					if os.IsNotExist(err) {
						errMsg = "Error code: ENOENT"
					} else {
						errMsg = err.Error()
					}
					return fmt.Sprintf("Could not edit file: %s. %s.", path, errMsg), true, nil
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}

				// Read the file.
				rawContent, err := regularfile.ReadWhole(absPath, readFileCeiling)
				if refusal := regularfile.Refusal(path, err); refusal != "" {
					return refusal, true, nil
				}
				if err != nil {
					return fmt.Sprintf("Could not process edit: %s. %s", path, err.Error()), true, nil
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}

				// Strip BOM, detect EOL, normalize to LF.
				decoded, encoding, err := textfile.Decode(rawContent)
				if err != nil {
					return fmt.Sprintf("Could not process edit: %s. %s", path, err), true, nil
				}
				bom, content := stripBom(decoded)
				originalEnding := textfile.DetectLineEnding(content)
				normalizedContent := textfile.NormalizeToLF(content)

				result, err := applyEditsToNormalizedContent(normalizedContent, edits, path)
				if err != nil {
					return err.Error(), true, nil
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}

				finalContent := bom + textfile.RestoreLineEndings(result.newContent, originalEnding)
				written, err := writeFileObserved(absPath, encoding.Encode(finalContent))
				if err != nil {
					return fmt.Sprintf("Could not process edit: %s. %s", path, err.Error()), true, nil
				}
				if observe := writeObserverFrom(ctx); observe != nil {
					observe(written)
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}

				return fmt.Sprintf("Successfully replaced %d block(s) in %s.", len(edits), path), false, nil
			})
		},
	}
}

// prepareEditArguments mirrors pi's edit.js:prepareEditArguments. It accepts:
//   - edits as a JSON array (normal case)
//   - edits as a JSON string (some models send this) → parse to array
//   - legacy top-level oldText/newText → merge into edits[]
//
// Returns the edits list and the path.
func prepareEditArguments(args json.RawMessage) ([]editPair, string, error) {
	// Decode into a flexible structure.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(args, &raw); err != nil {
		return nil, "", err
	}

	var path string
	if p, ok := raw["path"]; ok {
		if err := json.Unmarshal(p, &path); err != nil {
			return nil, "", err
		}
	}

	// Parse edits — may be an array or a JSON string encoding an array.
	var edits []editPair
	if e, ok := raw["edits"]; ok {
		// Try as array first.
		var arr []struct {
			OldText string `json:"oldText"`
			NewText string `json:"newText"`
		}
		if err := json.Unmarshal(e, &arr); err == nil && arr != nil {
			edits = make([]editPair, len(arr))
			for i, a := range arr {
				edits[i] = editPair{oldText: a.OldText, newText: a.NewText}
			}
		} else {
			// Try as a JSON string encoding an array.
			var s string
			if err := json.Unmarshal(e, &s); err == nil {
				if err := json.Unmarshal([]byte(s), &arr); err == nil && arr != nil {
					edits = make([]editPair, len(arr))
					for i, a := range arr {
						edits[i] = editPair{oldText: a.OldText, newText: a.NewText}
					}
				}
			}
		}
	}

	// Legacy oldText/newText at top level — merge into edits.
	var legacyOld, legacyNew string
	if v, ok := raw["oldText"]; ok {
		_ = json.Unmarshal(v, &legacyOld)
	}
	if v, ok := raw["newText"]; ok {
		_ = json.Unmarshal(v, &legacyNew)
	}
	if legacyOld != "" || legacyNew != "" {
		edits = append(edits, editPair{oldText: legacyOld, newText: legacyNew})
	}

	return edits, path, nil
}

// ── write tool ─────────────────────────────────────────────────────────────

func newWriteTool(cwd string) Tool {
	return Tool{
		Name:        "write",
		Description: writeDescription,
		Schema:      json.RawMessage(writeSchemaJSON),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var p struct {
				Path    string  `json:"path"`
				Content *string `json:"content"`
			}
			if err := json.Unmarshal(args, &p); err != nil {
				return RejectArguments(ctx, "Invalid arguments: "+err.Error()), true, nil
			}

			if p.Content == nil {
				return "Invalid arguments: content is required and must be a string", true, nil
			}

			absPath := resolveToCwd(p.Path, cwd)

			return withFileMutationQueue(absPath, func() (string, bool, error) {
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}
				dir := filepath.Dir(absPath)
				if err := os.MkdirAll(dir, 0755); err != nil {
					return err.Error(), true, nil
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}
				original, err := textfile.ReadForWrite(absPath)
				if err != nil && !os.IsNotExist(err) {
					return err.Error(), true, nil
				}
				content, err := textfile.WriteContent(original, *p.Content)
				if err != nil {
					return err.Error(), true, nil
				}
				written, err := writeFileObserved(absPath, content)
				if err != nil {
					return err.Error(), true, nil
				}
				// The observer runs INSIDE the mutation queue, right after the
				// bytes landed and before any later abort is noticed: what it is
				// told is a fact of this write and nothing else.
				if observe := writeObserverFrom(ctx); observe != nil {
					observe(written)
				}
				if ctx.Err() != nil {
					return "Operation aborted", true, nil
				}
				// pi uses content.length which is the JS string char length
				// (UTF-16 code units), NOT the byte length.
				return fmt.Sprintf("Successfully wrote %d bytes to %s", utf16Length(*p.Content), p.Path), false, nil
			})
		},
	}
}

// WriteEvent is what one successful write or edit tool call did to the disk, observed
// inside the file's mutation queue by the writer itself.
//
// Created is true ONLY when this call made the file: the path was absent when
// the queue was entered and the write created it exclusively, so no other
// writer through this queue and no earlier creation can be mistaken for it. An
// existing file (an overwrite) is Created false. Content is the exact bytes
// written and must not be retained or changed; Info is the written file as its
// own descriptor reported it, so it describes the inode that holds Content.
type WriteEvent struct {
	Path    string
	Created bool
	Content []byte
	Info    os.FileInfo
}

type writeObserverKey struct{}

// WithWriteObserver returns a context whose write and edit tool calls report each
// successful write to observe, inside the file mutation queue. It is generic:
// the tool neither knows nor cares what the observer is for.
func WithWriteObserver(ctx context.Context, observe func(WriteEvent)) context.Context {
	return context.WithValue(ctx, writeObserverKey{}, observe)
}

func writeObserverFrom(ctx context.Context) func(WriteEvent) {
	observe, _ := ctx.Value(writeObserverKey{}).(func(WriteEvent))
	return observe
}

// writeFileObserved writes content to path as os.WriteFile does (mode 0644,
// truncating an existing file), except that an absent path is created with
// O_EXCL so the answer to "did this call create it" is the filesystem's, not a
// look taken beforehand. It must be called inside the file's mutation queue.
func writeFileObserved(path string, content []byte) (WriteEvent, error) {
	created := false
	var file *os.File
	var err error
	if _, statErr := os.Lstat(path); os.IsNotExist(statErr) {
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		created = err == nil
		if err != nil && !os.IsExist(err) {
			return WriteEvent{}, err
		}
	}
	if file == nil {
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
		if err != nil {
			return WriteEvent{}, err
		}
	}
	if _, err = file.Write(content); err != nil {
		_ = file.Close()
		return WriteEvent{}, err
	}
	info, statErr := file.Stat()
	if err = file.Close(); err != nil {
		return WriteEvent{}, err
	}
	if statErr != nil {
		info = nil
	}
	return WriteEvent{Path: path, Created: created, Content: content, Info: info}, nil
}

// utf16Length returns the number of UTF-16 code units in a string, matching
// JS's string.length. Runes outside the BMP count as 2 (surrogate pair).
func utf16Length(s string) int {
	count := 0
	for _, r := range s {
		if r > 0xFFFF {
			count += 2
		} else {
			count++
		}
	}
	return count
}

// ── per-realpath mutation serialization ────────────────────────────────────

// fileMutationQueues serializes file mutation operations targeting the same
// file (by resolved realpath). Operations for different files run in
// parallel. This mirrors pi's file-mutation-queue.js.
var (
	mutationMu     sync.Mutex
	mutationQueues = map[string]chan struct{}{}
)

func withFileMutationQueue(filePath string, fn func() (string, bool, error)) (string, bool, error) {
	key := mutationQueueKey(filePath)

	ch := mutationQueueFor(key)

	ch <- struct{}{}
	defer func() {
		<-ch
		releaseMutationQueue(key, ch)
	}()

	return fn()
}

// mutationQueueFor hands back the queue for one file, making it on first use.
//
// It is its own function so the map's lock is released by a defer directly
// under the acquisition: a panic between the two — a map grown while another
// goroutine reads it, anything — would otherwise leave every later writer to
// any file blocked on a mutex nobody holds.
func mutationQueueFor(key string) chan struct{} {
	mutationMu.Lock()
	defer mutationMu.Unlock()
	ch, ok := mutationQueues[key]
	if !ok {
		ch = make(chan struct{}, 1)
		mutationQueues[key] = ch
	}
	return ch
}

// releaseMutationQueue forgets a queue nobody is waiting on. The channel is
// passed back in rather than looked up again because the map may already hold a
// different one for this key, and deleting that would strand its waiters.
func releaseMutationQueue(key string, ch chan struct{}) {
	mutationMu.Lock()
	defer mutationMu.Unlock()
	if len(ch) == 0 && mutationQueues[key] == ch {
		delete(mutationQueues, key)
	}
}

// mutationQueueKey resolves aliases before mutation, including dangling leaf
// symlinks and absent files whose parent directory is reached through a symlink.
func mutationQueueKey(filePath string) string {
	resolved := filepath.Clean(filePath)
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return resolved
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return mutationDanglingKey(abs)
}

// mutationDanglingKey walks components even past an absent target. A symlink's
// parent is resolved before its relative target, and target components stay
// uncleaned so dir/.. follows dir's real parent rather than its lexical parent.
func mutationDanglingKey(abs string) string {
	const maxSymlinkHops = 40
	volume := filepath.VolumeName(abs)
	resolved := volume + string(filepath.Separator)
	pending := strings.Split(filepath.ToSlash(strings.TrimPrefix(abs, volume)), "/")
	hops := 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, part)
		target, err := os.Readlink(next)
		if err != nil {
			resolved = next
			continue
		}
		// The file operation will refuse loops and excessive chains. Bound
		// queue-key traversal too, so those paths cannot strand the caller.
		if hops == maxSymlinkHops {
			return abs
		}
		hops++
		if filepath.IsAbs(target) {
			volume = filepath.VolumeName(target)
			resolved = volume + string(filepath.Separator)
			target = strings.TrimPrefix(target, volume)
		}
		pending = append(strings.Split(filepath.ToSlash(target), "/"), pending...)
	}
	return resolved
}

// ── bash output accumulator ────────────────────────────────────────────────

// outputAccumulator mirrors pi's OutputAccumulator: a streaming tail
// accumulator with a rolling byte buffer, line/byte caps, and temp file spill
// when the output exceeds the caps. The snapshot runs truncateTail on the
// accumulated tail text.
type outputAccumulator struct {
	// caps are the belt's own bounds; maxBytes and maxLines are the same two
	// numbers under the names pi's accumulator gives them, kept because every
	// arithmetic below reads them one at a time.
	caps             Caps
	maxBytes         int
	maxLines         int
	maxRollingBytes  int
	tailText         []byte
	totalDecoded     int
	totalLines       int
	completedLines   int
	currentLineBytes int
	hasOpenLine      bool
	finished         bool
	spill            *bashSpill
	// mirror is where a PROMOTED call's output goes (promote.go). Once it is
	// set, this accumulator stops accumulating altogether: the tool result has
	// already been answered, nobody will ask for another snapshot, and the one
	// place the rest of the output belongs is the adopter's own log. Two files
	// for one command would be two answers to "where is the rest of it".
	observer io.Writer
	mirror   io.Writer
	mu       sync.Mutex
}

// Write implements io.Writer so both cmd.Stdout and cmd.Stderr can be set
// to the same accumulator. Go's exec package copies each stream via its
// own goroutine, so the mutex serializes concurrent writes from both.
func (a *outputAccumulator) Write(data []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.append(data)
	if a.observer != nil {
		_, _ = a.observer.Write(data)
	}
	return len(data), nil
}

func newOutputAccumulator(caps Caps) *outputAccumulator {
	caps = caps.resolve()
	return &outputAccumulator{
		caps:            caps,
		maxBytes:        caps.MaxBytes,
		maxLines:        caps.MaxLines,
		maxRollingBytes: caps.MaxBytes * 2,
	}
}

// mirrorTo redirects everything from here on into w, after replaying what has
// already arrived so the adopter's log opens with the output the person was
// already watching. See [BashCall.Attach] for what the replay can and cannot
// promise.
func (a *outputAccumulator) mirrorTo(w io.Writer) {
	if w == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.tailText) > 0 {
		_, _ = w.Write(a.tailText)
	}
	a.mirror = w
	// The temp spill ends here for the same reason the accumulation does: the
	// full log is the adopter's file now.
	a.closeTempFile()
}

func (a *outputAccumulator) append(data []byte) {
	if a.mirror != nil {
		_, _ = a.mirror.Write(data)
		return
	}
	if a.finished {
		return
	}
	// Start the snapshot before dropping any prefix from the rolling buffer.
	// A spill created only after appending used to begin halfway through output.
	if a.spill == nil && (a.totalDecoded+len(data) > a.maxBytes || a.completedLines+bytes.Count(data, []byte{'\n'}) > a.maxLines) {
		a.ensureTempFile()
	}
	if a.spill != nil {
		a.spill.write(data)
	}
	a.totalDecoded += len(data)
	a.tailText = append(a.tailText, data...)
	if len(a.tailText) > a.maxRollingBytes*2 {
		a.trimTail()
	}

	// Counted over the bytes as they arrived. This used to run over a string
	// copy of the chunk, which bought nothing — the only questions asked of it
	// are how many newlines there are and how far the last one is from the end,
	// and both are byte questions — while paying a full copy of every pipe read
	// of a command that may be writing megabytes.
	newlines := bytes.Count(data, []byte{'\n'})
	if newlines == 0 {
		a.currentLineBytes += len(data)
		a.hasOpenLine = true
	} else {
		a.completedLines += newlines
		open := len(data) - bytes.LastIndexByte(data, '\n') - 1
		a.currentLineBytes = open
		a.hasOpenLine = open > 0
	}
	a.totalLines = a.completedLines
	if a.hasOpenLine {
		a.totalLines++
	}

}

// sealed ends the accumulation and reports what it holds, under ONE hold of the
// accumulator's own lock.
//
// IT IS THE ONLY DOOR ONTO THE THREE ACTS IT PERFORMS, and that is the point:
// finishing, snapshotting and closing the spill file all read and write fields
// that [outputAccumulator.Write] is writing from the exec package's own copier
// goroutines, so performing them beside a live writer is a data race. The bash
// tool can now return while that writer is still going (tools.go's cancellation
// arm), so the lock is not a precaution — it is the thing that makes the arm
// legal.
func (a *outputAccumulator) sealed() accumulatorSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.finish()
	a.closeTempFile()
	return a.snapshot()
}

// finish, snapshot and closeTempFile are the unlocked halves of [outputAccumulator.sealed]
// and have no other caller: the lock is held for all three at once, so each of
// them taking it again would deadlock.
func (a *outputAccumulator) finish() {
	if a.finished {
		return
	}
	a.finished = true
	if a.shouldUseTempFile() {
		a.ensureTempFile()
	}
}

type accumulatorSnapshot struct {
	content           string
	truncated         bool
	truncatedBy       string
	totalLines        int
	outputLines       int
	outputBytes       int
	lastLinePartial   bool
	lastLineBytes     int
	fullOutputPath    string
	outputDescription string
	// capBytes is the byte cap this snapshot was cut at, so the footer quotes
	// the bound that actually bound it rather than a constant.
	capBytes int
}

func (a *outputAccumulator) snapshot() accumulatorSnapshot {
	snapshotText := shell.OutputText(a.getSnapshotText())
	tailTrunc := truncateTail(snapshotText, a.caps)

	truncated := a.totalLines > a.maxLines || a.totalDecoded > a.maxBytes
	truncatedBy := ""
	if truncated {
		truncatedBy = tailTrunc.truncatedBy
		if truncatedBy == "" {
			if a.totalDecoded > a.maxBytes {
				truncatedBy = "bytes"
			} else {
				truncatedBy = "lines"
			}
		}
	}

	if truncated {
		a.ensureTempFile()
	}

	path, description := "", ""
	if a.spill != nil {
		path, description = a.spill.path, a.spill.description()
	}
	return accumulatorSnapshot{
		content:           tailTrunc.content,
		truncated:         truncated,
		truncatedBy:       truncatedBy,
		totalLines:        a.totalLines,
		outputLines:       tailTrunc.outputLines,
		outputBytes:       tailTrunc.outputBytes,
		lastLinePartial:   tailTrunc.lastLinePartial,
		lastLineBytes:     a.currentLineBytes,
		fullOutputPath:    path,
		outputDescription: description,
		capBytes:          a.maxBytes,
	}
}

func (a *outputAccumulator) getSnapshotText() string {
	return string(a.tailText)
}

func (a *outputAccumulator) trimTail() {
	if len(a.tailText) <= a.maxRollingBytes {
		return
	}
	start := len(a.tailText) - a.maxRollingBytes
	for start < len(a.tailText) && (a.tailText[start]&0xc0) == 0x80 {
		start++
	}
	a.tailText = a.tailText[start:]
}

func (a *outputAccumulator) shouldUseTempFile() bool {
	return a.totalDecoded > a.maxBytes || a.totalLines > a.maxLines
}

func (a *outputAccumulator) ensureTempFile() {
	if a.spill != nil {
		return
	}
	a.spill = newBashSpill()
	a.spill.write(a.tailText)
}

func (a *outputAccumulator) closeTempFile() {
	a.spill.close()
}

// formatBashTruncationFooter renders the exact pi footer for a truncated bash
// snapshot. Called by the bash Execute when snapshot.truncated is true.
func formatBashTruncationFooter(snap accumulatorSnapshot) string {
	if !snap.truncated {
		return ""
	}
	startLine := snap.totalLines - snap.outputLines + 1
	endLine := snap.totalLines
	output := snap.outputDescription
	if output == "" {
		output = "Output snapshot unavailable"
	}
	if snap.lastLinePartial {
		return fmt.Sprintf("\n\n[Showing last %s of line %d (line is %s). %s]", formatSize(snap.outputBytes), endLine, formatSize(snap.lastLineBytes), output)
	}
	if snap.truncatedBy == "lines" {
		return fmt.Sprintf("\n\n[Showing lines %d-%d of %d. %s]", startLine, endLine, snap.totalLines, output)
	}
	return fmt.Sprintf("\n\n[Showing lines %d-%d of %d (%s limit). %s]", startLine, endLine, snap.totalLines, formatSize(snap.capBytes), output)
}

// _ keeps strconv imported for potential future use.
var _ = strconv.Itoa

// cutWords is how a command that ran out of the leaf's room reports itself.
//
// The duration leads because it is the fact the model has to act on: "cut after
// 9m12s" says the command is too big for this leaf on this machine, which is an
// instruction to scope it — run one test file, not the suite — where "aborted"
// says only that something went wrong and invites the same command again.
func commandCutWords(began time.Time, text string) string {
	head := "cut after " + time.Since(began).Round(time.Second).String() + "; output so far:"
	if strings.TrimSpace(text) == "" || text == "(no output)" {
		return head + " nothing had been written yet"
	}
	return head + "\n" + text
}

// availableTools omits a shell with no native implementation, so the model
// cannot select a command that will fail on every call. Unix is unchanged.
func availableTools(tools []Tool) []Tool {
	if _, err := shell.Bash(); err == nil {
		return tools
	}
	out := tools[:0]
	for _, tool := range tools {
		if tool.Name != "bash" {
			out = append(out, tool)
		}
	}
	return out
}
