package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/home"
)

// appHomeLock stays reachable until process death. Closing it when runApp
// returns would admit a new engine while main still finishes saving. The OS
// releases it on any exit, so a crash leaves nothing to clean up.
var appHomeLock *os.File

// appHomeWait is how long an engine waits for one that is closing the same home.
// It outlasts the longest careful wrap-up, so an update's replacement engine
// starts as soon as the old one ends.
var appHomeWait = appLeaveWait + 10*time.Second

const (
	appHomePoll = 50 * time.Millisecond
	// appHomePhoneHolder is what `codeaf phone serve` writes on the second line
	// of the lock's record, so an app that finds the home held can say whom it
	// found. The FIRST line stays the holder's pid, as it always was: a build
	// that predates this line parses the whole record as a pid, fails, and falls
	// back to its generic waiting line, which still honours the OS lock.
	appHomePhoneHolder = "phone serve"
	// appHomePhoneRefusal is what an app says, at once, when `codeaf phone serve`
	// holds its home. The wait for a closing engine is the wrong answer for a
	// command that runs until a person stops it.
	appHomePhoneRefusal = "codeaf phone serve is running on this computer; stop it, then open the app again."
)

// errAppHomeHeld is a non-waiting hold finding the home taken.
var errAppHomeHeld = errors.New("codeaf app home is held")

// appFlags is `codeaf app`'s flag set, kept in one place so runApp and the
// early reading of --home ([useAppHomeEarly]) cannot disagree about what is a
// flag and what is its value.
type appFlags struct {
	set      *flag.FlagSet
	home     *string
	turnLong *time.Duration
	schema   *bool
}

func newAppFlags() appFlags {
	set := commandFlags("app")
	return appFlags{
		set:      set,
		home:     set.String("home", "", "codeaf's state folder for this app, instead of CODEAF_HOME or ~/.codeaf"),
		turnLong: set.Duration("turn-long", appTurnLong, "how long a reply runs before the app is told it is running long"),
		schema:   set.Bool("schema", false, "print the wire's JSON Schema, generated from its Go types, and exit"),
	}
}

// useAppHomeEarly applies `codeaf app --home <dir>` and `codeaf phone serve
// --home <dir>` at the very start of the process, before anything reads the
// state root.
//
// main reads the state root before either command has parsed a flag: the
// legacy-folder adoption, the first look at the root's identity (home.Witness),
// and the crash-telemetry consent, which is read from the profile under it. Left
// to the command, one started with --home would have its consent read from the
// command line's folder and could adopt the command line's legacy folder.
// Whatever is wrong with the rest of the command line is the command's to say:
// this reads the flag from the command's own flag set, so the two cannot
// disagree about what is a flag and what is its value, and acts on nothing else.
func useAppHomeEarly(args []string) {
	if len(args) > 1 && args[0] == "phone" && args[1] == "serve" {
		names := newPhoneServeFlags()
		_ = names.set.Parse(reorder(names.set, args[2:]))
		_, _ = useAppHome(*names.home)
		return
	}
	if len(args) == 0 || args[0] != "app" {
		return
	}
	names := newAppFlags()
	_ = names.set.Parse(args[1:])
	_, _ = useAppHome(*names.home)
}

// useAppHome points this process at the state folder the app asked for with
// --home, and answers the restore for it. No folder asked for leaves the
// environment alone.
//
// THE FOLDER MOVES CODEAF'S STATE AND NOTHING THAT IS THE PERSON'S. CODEAF_HOME
// takes the journal, the sessions, the logs, the sockets and the profile, and
// codeaf's own skills folder, <folder>/.codeaf/skills, where the app installs
// its skills. The dot-folders other programs keep under the person's home —
// Claude Code's, Codex's and their kin's skills — do not move with it, so the
// person's login home is recorded beside it (home.KeepLogin) and every read of
// those folders goes through home.Login, which answers it. Both are plain
// environment, so the children this process starts see the same two answers. A
// process that sets only CODEAF_HOME still gets the quarantine home.Login
// gives it.
func useAppHome(dir string) (restore func(), err error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return func() {}, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.Setenv(home.EnvVar, abs); err != nil {
		return nil, err
	}
	return home.KeepLogin(), nil
}

// holdAppHome makes this the one engine on this home. Two engines would both
// spend on the same work. It runs before anything that could make a paid call.
func holdAppHome() error {
	file, err := holdHome("", appHomeWait)
	if err != nil {
		return err
	}
	appHomeLock = file
	return nil
}

// holdPhoneHome makes `codeaf phone serve` hold the home for as long as it runs,
// through the same lock the app holds, and answers the release. It never waits:
// a home that is already held is [errAppHomeHeld]. THE LOCK USED TO ONLY BE
// LOOKED AT, so an app started after the look found the home free and two
// engines ran on one (#3019). The OS drops the lock on any exit, a crash
// included, and the command releases it when it returns so an in-process caller
// is not left holding it.
func holdPhoneHome() (release func(), err error) {
	file, err := holdHome(appHomePhoneHolder, 0)
	if err != nil {
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}

// holdHome takes the home's lock for the app (holder "", waiting up to wait for
// an engine that is closing) or for `codeaf phone serve` (a holder name, no
// wait). The holder writes its pid on the first line of the lock's record, and a
// named holder writes its name on the second.
func holdHome(holder string, wait time.Duration) (*os.File, error) {
	if err := os.MkdirAll(home.Dir(), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(home.Join("app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	said := false
	phonePID := 0
	for {
		err := filelock.Lock(file, true, true)
		if err == nil {
			// Keep the PID on the first line so a waiting app can name the
			// holder. The OS lock controls ownership even if the write fails.
			record := strconv.Itoa(os.Getpid()) + "\n"
			if holder != "" {
				record += holder + "\n"
			}
			if file.Truncate(0) == nil {
				_, _ = file.WriteAt([]byte(record), 0)
			}
			return file, nil
		}
		if !filelock.IsBusy(err) {
			_ = file.Close()
			return nil, fmt.Errorf("hold codeaf app home: %w", err)
		}
		if wait == 0 {
			_ = file.Close()
			return nil, errAppHomeHeld
		}
		pid, kind := holderOf(file)
		if kind == appHomePhoneHolder {
			// A new holder may still be replacing the old record. Confirm
			// the same phone holder on two busy polls before refusing.
			if pid == phonePID {
				_ = file.Close()
				return nil, errors.New(appHomePhoneRefusal)
			}
			phonePID = pid
		} else {
			phonePID = 0
			// The app reads this once so a slow restart behind a closing
			// engine is visible in its log.
			if !said {
				said = true
				fmt.Fprintln(os.Stderr, appHomeWaitingLine(file))
			}
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return nil, fmt.Errorf("another codeaf app is still closing this home after %s; nothing was started. Quit it, then open the app again", wait)
		}
		time.Sleep(appHomePoll)
	}
}

// appHomeWaitingLine is the one stderr line an engine writes while another
// engine still holds its home, naming that engine's pid when the lock says.
func appHomeWaitingLine(lock *os.File) string {
	if pid, _ := holderOf(lock); pid > 0 {
		return fmt.Sprintf("codeaf app: waiting for the engine still closing this home (pid %d); it starts the moment that one has gone", pid)
	}
	return "codeaf app: waiting for the engine still closing this home; it starts the moment that one has gone"
}

// holderOf reads the record the holder of a busy lock wrote: its pid, and the
// name it gave itself when it is not an app. A record that does not begin with a
// pid reads as no holder at all.
func holderOf(lock *os.File) (pid int, kind string) {
	var raw [32]byte
	n, _ := lock.ReadAt(raw[:], 0)
	first, rest, _ := strings.Cut(string(raw[:n]), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil || pid <= 0 {
		return 0, ""
	}
	if kind, ok := strings.CutSuffix(rest, "\n"); ok {
		return pid, kind
	}
	return pid, ""
}
