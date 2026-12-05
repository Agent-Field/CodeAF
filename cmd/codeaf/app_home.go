package main

import (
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

const appHomePoll = 50 * time.Millisecond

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
	if err := os.MkdirAll(home.Dir(), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(home.Join("app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(appHomeWait)
	said := false
	for {
		err := filelock.Lock(file, true, true)
		if err == nil {
			appHomeLock = file
			// THE HOLDER WRITES ITS PID INTO THE LOCK, so an engine started
			// while this one is still closing can say whom it is waiting for.
			// The lock itself is the OS's and is never judged by this number;
			// a failed write only leaves the waiter unable to name the holder.
			if file.Truncate(0) == nil {
				_, _ = file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
			}
			return nil
		}
		if !filelock.IsBusy(err) {
			_ = file.Close()
			return fmt.Errorf("hold codeaf app home: %w", err)
		}
		// A WAITING ENGINE SAYS SO, ONCE. The sixth live A+B run's restart
		// spent two silent fifteen-second starts behind an engine that was
		// still leaving; this line is what tells the log, and the app reading
		// it, that the start is waiting and not wedged.
		if !said {
			said = true
			fmt.Fprintln(os.Stderr, appHomeWaitingLine(file))
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return fmt.Errorf("another codeaf app is still closing this home after %s; nothing was started. Quit it, then open the app again", appHomeWait)
		}
		time.Sleep(appHomePoll)
	}
}

// appHomeWaitingLine is the one stderr line an engine writes while another
// engine still holds its home, naming that engine's pid when the lock says.
func appHomeWaitingLine(lock *os.File) string {
	raw := make([]byte, 32)
	n, _ := lock.ReadAt(raw, 0)
	if pid, err := strconv.Atoi(strings.TrimSpace(string(raw[:n]))); err == nil && pid > 0 {
		return fmt.Sprintf("codeaf app: waiting for the engine still closing this home (pid %d); it starts the moment that one has gone", pid)
	}
	return "codeaf app: waiting for the engine still closing this home; it starts the moment that one has gone"
}
