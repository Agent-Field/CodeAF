package automation

// store.go is the one place automations and their runs are kept: a small SQLite
// database beside the presence folder and the clock's lock.
//
// IT IS A DATABASE AND NOT A FOLDER OF FILES, and that is the lesson of the
// feature this replaces. Its state lived in one JSON file per item, rewritten by
// whichever of several processes was looking, and most of its 6,000 lines were
// fences against those writers disagreeing — revision guards, pending-delivery
// markers, four schema barriers. Here a run is inserted and its slot advanced
// in ONE transaction, a slot can be dispatched at most once because the table
// says so, and every window reads the same rows.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/sqlitefile"
	_ "modernc.org/sqlite"
)

// applicationID marks the file as this store's, so a database belonging to
// anything else is refused rather than read as empty. "AUTO".
const applicationID = 0x4155544f

// schemaVersion is the shape below. A newer file is refused, never rewritten.
const schemaVersion = 1

// busyTimeout bounds how long a write waits behind another process's. Every
// write here is small, so ten seconds is a stuck peer, not a slow one.
const busyTimeout = 10 * time.Second

// ErrNotFound is an automation or a run that is not in the store.
var ErrNotFound = errors.New("no such automation")

// errChanged is a clock write refused because the person changed the
// automation while the clock was holding an older copy. Their act is newer.
var errChanged = errors.New("the automation changed while it was being run")

// Store is the automations database.
type Store struct {
	db   *sql.DB
	root string
	now  func() time.Time
}

// DatabaseName is the file inside the root.
const DatabaseName = "automations.db"

// Open opens, or creates, the store under root (normally
// ~/.codeaf/v3/automations).
func Open(root string) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("automations: no folder")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	}
	path := filepath.Join(absolute, DatabaseName)
	// THE FILE IS MADE PRIVATE BEFORE SQLITE OPENS IT, so SQLite never creates
	// it with its own default permissions.
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	} else if err := f.Close(); err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	}
	q := make(url.Values)
	q.Set("mode", "rw")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	// WAL lets every window read while the clock writes; FULL keeps a run that
	// was recorded recorded across a power cut.
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", sqlitefile.URI(path, q.Encode()))
	if err != nil {
		return nil, fmt.Errorf("automations: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, root: absolute, now: time.Now}
	if err := s.ensureSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Root is the folder the store, the presence files and the clock lock live in.
func (s *Store) Root() string { return s.root }

// SetClock makes every write read its time from now instead of the wall clock:
// when an automation was made or changed, and when a run was asked for, started
// and ended. nil puts the wall clock back.
//
// IT IS FOR WRITING A HISTORY THAT ALREADY HAPPENED, AND NOTHING IN THE PRODUCT
// CALLS IT. The clock process and every window read the wall clock. The one
// caller is the demo home (cmd/codeaf-demo-home), which builds a fortnight of
// runs out of this store's own doors — Create, Take, Start, Finish, SetStatus —
// and has no other way to say that a run started on a Tuesday: Start and Finish
// stamp the time themselves, and a fixture that wrote those columns with its
// own SQL would be a second author of this table, which is the drift this store
// exists to end. Take already takes its moment as an argument; this is the same
// courtesy for the doors that do not.
//
// It is not safe while another goroutine is using the store. Call it between
// writes, from the one goroutine that owns the store.
func (s *Store) SetClock(now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	s.now = now
}

// Close releases the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) ensureSchema(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	defer tx.Rollback()
	var app, version int
	if err := tx.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	switch {
	case app == applicationID && version == schemaVersion:
		return finishAutomationSchema(ctx, tx)
	case app != 0 || version != 0:
		return fmt.Errorf("automations: %s is not an automations database this build can read (application %d, version %d)", filepath.Join(s.root, DatabaseName), app, version)
	}
	var tables int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'").Scan(&tables); err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	if tables != 0 {
		return fmt.Errorf("automations: %s belongs to something else", filepath.Join(s.root, DatabaseName))
	}
	_, err = tx.ExecContext(ctx, `
CREATE TABLE counter (id INTEGER PRIMARY KEY CHECK (id = 1), seq INTEGER NOT NULL);
INSERT INTO counter (id, seq) VALUES (1, 0);
CREATE TABLE automations (
 id TEXT PRIMARY KEY,
 doc TEXT NOT NULL,
 status TEXT NOT NULL,
 next_ms INTEGER NOT NULL DEFAULT 0,
 seen TEXT NOT NULL DEFAULT '',
 memo TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1,
 seq INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX automations_due ON automations(status, next_ms);
CREATE TABLE runs (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 automation_id TEXT NOT NULL,
 due_ms INTEGER NOT NULL,
 why TEXT NOT NULL,
 phase TEXT NOT NULL,
 started_ms INTEGER NOT NULL DEFAULT 0,
 finished_ms INTEGER NOT NULL DEFAULT 0,
 outcome TEXT NOT NULL DEFAULT '',
 line TEXT NOT NULL DEFAULT '',
 detail TEXT NOT NULL DEFAULT '',
 usd REAL NOT NULL DEFAULT 0,
 transcript TEXT NOT NULL DEFAULT '',
 stop INTEGER NOT NULL DEFAULT 0,
 told INTEGER NOT NULL DEFAULT 0,
 seq INTEGER NOT NULL DEFAULT 0,
 UNIQUE (automation_id, due_ms, why)
);
CREATE INDEX runs_by_automation ON runs(automation_id, id);
CREATE INDEX runs_by_phase ON runs(phase);
CREATE INDEX runs_by_seq ON runs(seq);
`)
	if err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id=%d; PRAGMA user_version=%d", applicationID, schemaVersion)); err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	return finishAutomationSchema(ctx, tx)
}

// finishAutomationSchema keeps both supported schema paths on the same
// additive migrations and commits them in the transaction that admitted the store.
func finishAutomationSchema(ctx context.Context, tx *sql.Tx) error {
	if err := ensureOriginRevision(ctx, tx); err != nil {
		return err
	}
	if err := ensureRunAsked(ctx, tx); err != nil {
		return err
	}
	if err := ensureRunConversations(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ── automations ─────────────────────────────────────────────────────────────

// Create saves a new automation the person agreed to, and works out when it
// first wakes.
func (s *Store) Create(a Automation) (Automation, error) {
	now := s.now()
	a.ID = strings.TrimSpace(a.ID)
	if a.ID == "" {
		a.ID = newID()
	}
	// A PROPOSED ONE STAYS PROPOSED: it is saved so it can be shown and
	// changed, and nothing runs before the person ratifies it (trust.go).
	if a.Status != StatusProposed {
		a.Status = StatusActive
	}
	a.Created, a.Updated = now, now
	a.Revision = 1
	a.ArchivedAt = nil
	a.Seen, a.Memo = "", ""
	if a.Schedule.Repeats() && a.Schedule.Anchor.IsZero() && a.Schedule.Interval() > 0 {
		a.Schedule.Anchor = now
	}
	// A FOLDER UNDER ~ IS THIS MACHINE'S ~, wherever the line was typed.
	workspace, err := ExpandHome(a.Workspace)
	if err != nil {
		return Automation{}, err
	}
	a.Workspace = workspace
	if err := a.Validate(); err != nil {
		return Automation{}, err
	}
	first, err := a.Schedule.First(now)
	if err != nil {
		return Automation{}, err
	}
	a.Next = first
	a.Last = nil
	doc, err := json.Marshal(a)
	if err != nil {
		return Automation{}, err
	}
	err = s.write(func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`INSERT INTO automations (id, doc, status, next_ms, seen, revision, seq) VALUES (?, ?, ?, ?, '', 1, ?)`,
			a.ID, string(doc), string(a.Status), ms(a.Next), seq)
		return err
	})
	if err != nil {
		return Automation{}, err
	}
	return a, nil
}

// Get reads one automation, with the last run that ended.
func (s *Store) Get(id string) (Automation, error) {
	row := s.db.QueryRow(`SELECT doc, status, next_ms, seen, memo, revision FROM automations WHERE id = ?`, id)
	a, err := scanAutomation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Automation{}, ErrNotFound
	}
	if err != nil {
		return Automation{}, err
	}
	last, err := s.queryRuns(`WHERE automation_id = ? AND phase = ? ORDER BY id DESC LIMIT 1`, id, string(PhaseOver))
	if err != nil {
		return Automation{}, err
	}
	if len(last) == 1 {
		a.Last = &last[0]
	}
	return a, nil
}

// List is every automation, the ones waiting on the person first, then the
// soonest to wake, then the rest.
func (s *Store) List() ([]Automation, error) {
	rows, err := s.db.Query(`SELECT doc, status, next_ms, seen, memo, revision FROM automations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []Automation
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// THE LAST RUN OF EVERY AUTOMATION IN ONE QUERY, not one per row: a list
	// is read on every window's beat, and over --host every query is a trip.
	last, err := s.queryRuns(`WHERE id IN (SELECT MAX(id) FROM runs WHERE phase = ? GROUP BY automation_id)`, string(PhaseOver))
	if err != nil {
		return nil, err
	}
	byAutomation := make(map[string]*Run, len(last))
	for i := range last {
		byAutomation[last[i].AutomationID] = &last[i]
	}
	for i := range all {
		all[i].Last = byAutomation[all[i].ID]
	}
	sortAutomations(all)
	return all, nil
}

// Update saves the person's change to an automation's own half — its title,
// schedule, look, action, place and limits. Its status is left alone (that is
// [Store.SetStatus]'s door). A changed schedule is worked out again from now,
// a finished one-time automation given a new moment wakes again, and a new
// moment that has already passed is refused ([errPassed]) — a zone changed
// alone too, which moves a one-time moment's instant as much as a new one. A watch
// whose look or condition changed forgets what it had seen, so its first new
// "yes" speaks.
func (s *Store) Update(a Automation) (Automation, error) { return s.update(a, -1) }

// UpdateIf is [Store.Update] over the revision the caller read: a change
// made since is refused with [ErrOrderRevision] rather than written over.
func (s *Store) UpdateIf(a Automation, revision int64) (Automation, error) {
	if revision < 0 {
		return Automation{}, ErrOrderRevision
	}
	return s.update(a, revision)
}

// update is Update; a revision of -1 saves over whatever is stored.
func (s *Store) update(a Automation, revision int64) (Automation, error) {
	now := s.now()
	var saved Automation
	err := s.write(func(tx *sql.Tx, seq int64) error {
		current, err := scanAutomation(tx.QueryRow(`SELECT doc, status, next_ms, seen, memo, revision FROM automations WHERE id = ?`, a.ID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.ArchivedAt != nil {
			return ErrOrderArchived
		}
		if revision >= 0 && current.Revision != revision {
			return ErrOrderRevision
		}
		a.ArchivedAt = nil
		a.Created, a.Updated = current.Created, now
		a.Revision = current.Revision + 1
		workspace, err := ExpandHome(a.Workspace)
		if err != nil {
			return err
		}
		a.Workspace = workspace
		a.Status, a.Next, a.Seen, a.Memo = current.Status, current.Next, current.Seen, current.Memo
		// THE LADDER IS THE STORE'S TO MOVE, never an edit's: a changed brief
		// keeps the trust it had, and only a verdict or the person's own
		// trust setting moves it.
		a.Trust, a.Approved, a.Granted = current.Trust, current.Approved, current.Granted
		// WHERE AN AUTOMATION WAS MADE IS A FACT OF ITS MAKING, never an edit's:
		// the creation team recorded at create is kept whatever the caller
		// passes, so no change can retarget, upgrade or erase it.
		a.Origin.Team = current.Origin.Team
		a.CreatedBy = current.CreatedBy
		a.Action.MorningBriefProject = morningBriefBinding(current)
		if lookChanged(current.Look, a.Look) {
			a.Seen, a.Memo = "", ""
		}
		if ScheduleChanged(current.Schedule, a.Schedule) {
			// A MOMENT THAT PASSED WHILE THE CARD WAS UP IS REFUSED, not saved as
			// the next run: the clock would take it at once and the reminder the
			// person had just moved later would be finished again a beat after
			// they saved it.
			if !a.Schedule.Repeats() && !a.Schedule.At.After(now) {
				return errPassed(a.Schedule, now)
			}
			a.Schedule = rescheduled(a.Schedule, now)
			first, err := a.Schedule.First(now)
			if err != nil {
				return err
			}
			a.Next = first
			if a.Status == StatusFinished {
				a.Status = StatusActive
			}
		} else {
			a.Schedule.Anchor = current.Schedule.Anchor
		}
		if err := a.Validate(); err != nil {
			return err
		}
		a.Last = nil
		doc, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE automations SET doc = ?, status = ?, next_ms = ?, seen = ?, memo = ?, revision = ?, seq = ? WHERE id = ?`,
			string(doc), string(a.Status), ms(a.Next), a.Seen, a.Memo, a.Revision, seq, a.ID)
		saved = a
		return err
	})
	return saved, err
}

// SetStatus pauses or resumes an automation, as the person's change. Resuming
// a rhythm starts from its next slot after now: a pause is not a missed run, so
// nothing catches up for the time it was paused. A one-time automation resumed
// after its moment runs once, late.
func (s *Store) SetStatus(id string, status Status) (Automation, error) {
	if status != StatusActive && status != StatusPaused {
		return Automation{}, fmt.Errorf("a person cannot set the status %q", status)
	}
	now := s.now()
	var saved Automation
	err := s.write(func(tx *sql.Tx, seq int64) error {
		a, err := scanAutomation(tx.QueryRow(`SELECT doc, status, next_ms, seen, memo, revision FROM automations WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if a.Status == status || a.Status == StatusFinished {
			saved = a
			return nil
		}
		// A PROPOSED ONE IS RATIFIED, NEVER RESUMED, and a stopped one is over.
		switch a.Status {
		case StatusProposed:
			return fmt.Errorf("%s has not been agreed to yet", a.Title)
		case StatusStopped:
			return fmt.Errorf("%s was stopped", a.Title)
		}
		a.Status = status
		if status == StatusActive {
			if a.Schedule.Repeats() {
				if a.Next, err = a.Schedule.Next(now); err != nil {
					return err
				}
			} else {
				a.Next = a.Schedule.At
			}
		}
		a.Revision++
		a.Updated = now
		a.Last = nil
		doc, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE automations SET doc = ?, status = ?, next_ms = ?, revision = ?, seq = ? WHERE id = ?`,
			string(doc), string(a.Status), ms(a.Next), a.Revision, seq, id)
		saved = a
		return err
	})
	return saved, err
}

// Delete removes an automation and its history: the rows, and every run's
// folder that holds nothing but what the run said ([Store.forgetRunFolders]).
func (s *Store) Delete(id string) error {
	err := s.write(func(tx *sql.Tx, seq int64) error {
		res, err := tx.Exec(`DELETE FROM automations WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.Exec(`DELETE FROM runs WHERE automation_id = ?`, id)
		return err
	})
	if err != nil {
		return err
	}
	s.forgetRunFolders(id, nil)
	return nil
}

// KeepRuns is how many runs of one automation the store keeps: the history the
// place draws, and no more. A watch on a fifteen-minute rhythm runs ninety-six
// times a day, and a history nobody can scroll to is only disk.
const KeepRuns = 100

// prune forgets the runs of one automation past the newest [KeepRuns], and
// their folders. It runs after a run is recorded, so a history never grows
// past what the place can show.
func (s *Store) prune(id string) {
	var gone []int64
	err := s.write(func(tx *sql.Tx, seq int64) error {
		rows, err := tx.Query(`SELECT id FROM runs WHERE automation_id = ? AND phase = ? ORDER BY id DESC LIMIT -1 OFFSET ?`, id, string(PhaseOver), KeepRuns)
		if err != nil {
			return err
		}
		for rows.Next() {
			var run int64
			if err := rows.Scan(&run); err != nil {
				rows.Close()
				return err
			}
			gone = append(gone, run)
		}
		rows.Close()
		if err := rows.Err(); err != nil || len(gone) == 0 {
			return err
		}
		_, err = tx.Exec(`DELETE FROM runs WHERE automation_id = ? AND phase = ? AND id <= ?`, id, string(PhaseOver), gone[0])
		return err
	})
	if err == nil && len(gone) > 0 {
		s.forgetRunFolders(id, gone)
	}
}

// runFolderTrees is the folder inside a run's own folder that holds the
// separate worktree a run of work cut (internal/session's Place.Trees).
const runFolderTrees = "trees"

// forgetRunFolders removes the folders of one automation's runs — the named
// runs, or with none named every run it has — under `<root>/runs/<id>/`.
//
// A FOLDER HOLDING A WORKTREE IS KEPT. A run of work in a separate worktree
// leaves its changes there for the person to review, committed or not, and
// removing the checkout would lose them; such a folder stays until the person
// lands or discards the work. Everything else in a run's folder is what the run
// said, and goes with its row.
func (s *Store) forgetRunFolders(id string, runs []int64) {
	base := filepath.Join(s.root, "runs", id)
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, `/\`) {
		return
	}
	var dirs []string
	if runs == nil {
		entries, err := os.ReadDir(base)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				dirs = append(dirs, filepath.Join(base, entry.Name()))
			}
		}
	} else {
		for _, run := range runs {
			dirs = append(dirs, filepath.Join(base, strconv.FormatInt(run, 10)))
		}
	}
	for _, dir := range dirs {
		if entries, err := os.ReadDir(filepath.Join(dir, runFolderTrees)); err == nil && len(entries) > 0 {
			continue
		}
		_ = os.RemoveAll(dir)
	}
	_ = os.Remove(base) // only when nothing is left in it
}

// ── the clock's own writes ──────────────────────────────────────────────────
//
// THE CLOCK NEVER REWRITES THE DOCUMENT. Its copy of an automation can be
// minutes old by the time a look or a piece of work ends, and writing that copy
// back would put an older slot over the one [Store.Take] already advanced. So
// the clock writes columns, by name, and only while the person's revision is
// still the one it read.

// SetSeen records a watch's newest decided judgment, and what its look keeps
// for the next one.
func (s *Store) SetSeen(id string, revision int64, seen, memo string) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		res, err := tx.Exec(`UPDATE automations SET seen = ?, memo = ?, seq = ? WHERE id = ? AND revision = ?`, seen, memo, seq, id, revision)
		return changedUnless(res, err)
	})
}

// FinishWatch ends a once-watch that has spoken.
func (s *Store) FinishWatch(id string, revision int64) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		res, err := tx.Exec(`UPDATE automations SET status = ?, next_ms = 0, seq = ? WHERE id = ? AND revision = ?`,
			string(StatusFinished), seq, id, revision)
		return changedUnless(res, err)
	})
}

// changedUnless turns a guarded update that matched no row into errChanged:
// the person's revision moved, or the automation is gone.
func changedUnless(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errChanged
	}
	return nil
}

// ── runs ────────────────────────────────────────────────────────────────────

// Due is every active automation whose slot has come by now.
func (s *Store) Due(now time.Time) ([]Automation, error) {
	rows, err := s.db.Query(`SELECT doc, status, next_ms, seen, memo, revision FROM automations WHERE status = ? AND next_ms > 0 AND next_ms <= ? ORDER BY next_ms`,
		string(StatusActive), ms(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []Automation
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, err
		}
		due = append(due, a)
	}
	return due, rows.Err()
}

// NextWake is the earliest slot of any active automation, and zero when none.
func (s *Store) NextWake() (time.Time, error) {
	var next sql.NullInt64
	err := s.db.QueryRow(`SELECT min(next_ms) FROM automations WHERE status = ? AND next_ms > 0`, string(StatusActive)).Scan(&next)
	if err != nil || !next.Valid {
		return time.Time{}, err
	}
	return fromMS(next.Int64), nil
}

// Take turns a due automation's slot into a queued run and moves the
// automation on, in one transaction: its next slot after now, or — for a
// one-time automation — finished. However many slots were missed, ONE run is
// queued and it is marked late; the rest are not run, because a person coming
// back after a weekend wants the weekly report once, not twice.
//
// The take is refused (errChanged) when the person changed the automation since
// the clock read it, and the UNIQUE slot makes a second take of the same slot
// impossible however the clock is interrupted.
func (s *Store) Take(a Automation, now time.Time) (Run, error) {
	why := WhyOnTime
	if now.Sub(a.Next) > LateAfter {
		why = WhyLate
	}
	run := Run{AutomationID: a.ID, Due: a.Next, Why: why, Phase: PhaseQueued}
	next := time.Time{}
	status := a.Status
	if a.Schedule.Repeats() {
		var err error
		if next, err = a.Schedule.Next(now); err != nil {
			return Run{}, err
		}
	} else {
		status = StatusFinished
	}
	err := s.write(func(tx *sql.Tx, seq int64) error {
		var revision, nextMS int64
		var current string
		if err := tx.QueryRow(`SELECT revision, next_ms, status FROM automations WHERE id = ?`, a.ID).Scan(&revision, &nextMS, &current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if revision != a.Revision || nextMS != ms(a.Next) || current != string(StatusActive) {
			return errChanged
		}
		res, err := tx.Exec(`INSERT INTO runs (automation_id, due_ms, why, phase, seq) VALUES (?, ?, ?, ?, ?)`,
			a.ID, ms(run.Due), string(run.Why), string(PhaseQueued), seq)
		if err != nil {
			return err
		}
		run.ID, _ = res.LastInsertId()
		_, err = tx.Exec(`UPDATE automations SET next_ms = ?, status = ?, seq = ? WHERE id = ?`,
			ms(next), string(status), seq, a.ID)
		return err
	})
	if err != nil {
		return Run{}, err
	}
	return run, nil
}

// advance moves an automation past a slot without queuing a run for it, as the
// clock's own guarded write.
func (s *Store) advance(a Automation, next time.Time) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		res, err := tx.Exec(`UPDATE automations SET next_ms = ?, seq = ? WHERE id = ? AND revision = ? AND next_ms = ? AND status = ?`,
			ms(next), seq, a.ID, a.Revision, ms(a.Next), string(StatusActive))
		return changedUnless(res, err)
	})
}

// QueueNow asks for a run outside the schedule. Any window may ask; the clock
// takes it on its next look, within seconds.
func (s *Store) QueueNow(id string) (Run, error) { return s.queueNow(id, PhaseQueued) }

// QueueAsking asks for a run outside the schedule that waits for the person's
// go before the clock may start it: the person's own "run it now" on work not
// yet trusted, answered with [Store.Answer] at once. Queued any other way,
// the clock could start it between the two writes.
func (s *Store) QueueAsking(id string) (Run, error) { return s.queueNow(id, PhaseAsking) }

func (s *Store) queueNow(id string, phase Phase) (Run, error) {
	now := s.now()
	run := Run{AutomationID: id, Due: now, Why: WhyNow, Phase: phase}
	err := s.write(func(tx *sql.Tx, seq int64) error {
		a, err := scanAutomation(tx.QueryRow(`SELECT doc, status, next_ms, seen, memo, revision FROM automations WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if a.ArchivedAt != nil {
			return ErrOrderArchived
		}
		var waiting int
		if err := tx.QueryRow(`SELECT count(*) FROM runs WHERE automation_id = ? AND phase != ?`, id, string(PhaseOver)).Scan(&waiting); err != nil {
			return err
		}
		if waiting > 0 {
			return errors.New("it is already running")
		}
		res, err := tx.Exec(`INSERT INTO runs (automation_id, due_ms, why, phase, seq) VALUES (?, ?, ?, ?, ?)`,
			id, ms(now), string(WhyNow), string(phase), seq)
		if err != nil {
			return err
		}
		run.ID, _ = res.LastInsertId()
		if phase == PhaseAsking {
			run.Asked = now
			return noteAsked(tx, run.ID, now)
		}
		return nil
	})
	return run, err
}

// Queued is every run waiting for the clock, oldest first.
func (s *Store) Queued() ([]Run, error) {
	return s.queryRuns(`WHERE phase = ? ORDER BY id`, string(PhaseQueued))
}

// Active is every run queued or in hand.
func (s *Store) Active() ([]Run, error) {
	return s.queryRuns(`WHERE phase != ? ORDER BY id`, string(PhaseOver))
}

// ActiveForOrder lists an order's outstanding runs without a history limit.
func (s *Store) ActiveForOrder(id string) ([]Run, error) {
	return s.queryRuns(`WHERE automation_id = ? AND phase != ? ORDER BY id`, id, string(PhaseOver))
}

// startQueued claims a still-queued run against the order settings the clock read.
func (s *Store) startQueued(id int64, a Automation) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		result, err := tx.Exec(`UPDATE runs SET phase = ?, started_ms = ?, seq = ? WHERE id = ? AND phase = ? AND stop = 0 AND EXISTS (SELECT 1 FROM automations WHERE id = ? AND status != ? AND revision = ?)`,
			string(PhaseRunning), ms(s.now()), seq, id, string(PhaseQueued), a.ID, string(StatusStopped), a.Revision)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n != 1 {
			return ErrOrderRevision
		}
		return err
	})
}

func (s *Store) finishQueued(id int64, line string) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`UPDATE runs SET phase = ?, finished_ms = ?, outcome = ?, line = ?, seq = ? WHERE id = ? AND phase = ?`,
			string(PhaseOver), ms(s.now()), string(OutcomeStopped), line, seq, id, string(PhaseQueued))
		return err
	})
}

// Start marks a run as in hand.
func (s *Store) Start(id int64) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`UPDATE runs SET phase = ?, started_ms = ?, seq = ? WHERE id = ?`,
			string(PhaseRunning), ms(s.now()), seq, id)
		return err
	})
}

// Finish records what a run came to.
//
// A RUN CODEAF CLOSING CUT OFF IS PAUSED, NOT OVER ([Run.Closed]). In the same
// write its automation is made due again at the moment it was cut off, so the
// next clock takes it once when a window next opens — marked late, like a slot
// missed while codeaf was shut, unless codeaf was back within [LateAfter].
//
// THE MOMENT IS A NEW SLOT AND NOT THE OLD ONE. A slot is taken once and the
// store refuses a second take of it, so the run that picks up after a cut-off
// one is a run of its own, and the history keeps both.
func (s *Store) Finish(run Run) error {
	err := s.write(func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`UPDATE runs SET phase = ?, finished_ms = ?, outcome = ?, line = ?, detail = ?, usd = ?, transcript = ?, seq = ? WHERE id = ?`,
			string(PhaseOver), ms(s.now()), string(run.Outcome), run.Line, run.Detail, run.USD, run.Transcript, seq, run.ID)
		if err != nil {
			return err
		}
		if run.ConversationID != "" {
			if _, err := tx.Exec(`INSERT INTO run_conversations (run_id, conversation_id)
				SELECT id, ? FROM runs WHERE id = ?
				ON CONFLICT(run_id) DO UPDATE SET conversation_id = excluded.conversation_id`, run.ConversationID, run.ID); err != nil {
				return err
			}
		}
		if !run.Closed() {
			return nil
		}
		return dueAgain(tx, seq, run.AutomationID, s.now())
	})
	if err == nil {
		s.prune(run.AutomationID)
	}
	return err
}

// dueAgain makes an automation due at the moment a run of it was cut off: a
// one-time one that [Store.Take] marked finished wakes again, and an active
// rhythm whose next slot is later is brought back to it. A paused one is left paused — resuming it is
// the person's word — and a deleted one has nothing to wake.
func dueAgain(tx *sql.Tx, seq int64, id string, at time.Time) error {
	var status string
	var next int64
	err := tx.QueryRow(`SELECT status, next_ms FROM automations WHERE id = ?`, id).Scan(&status, &next)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if at.IsZero() {
		return nil
	}
	switch Status(status) {
	case StatusFinished:
		status = string(StatusActive)
	case StatusActive:
	default:
		return nil
	}
	if next != 0 && next <= ms(at) {
		return nil
	}
	_, err = tx.Exec(`UPDATE automations SET status = ?, next_ms = ?, seq = ? WHERE id = ?`, status, ms(at), seq, id)
	return err
}

// RequestStop asks the clock to stop a run. Any window may ask; the clock sees
// it within seconds and the run ends as stopped.
func (s *Store) RequestStop(id int64) error {
	return s.write(func(tx *sql.Tx, seq int64) error {
		_, err := tx.Exec(`UPDATE runs SET stop = 1, seq = ? WHERE id = ? AND phase != ?`, seq, id, string(PhaseOver))
		return err
	})
}

// StopRequested is the set of run ids somebody asked to stop.
func (s *Store) StopRequested() (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT id FROM runs WHERE stop = 1 AND phase != ?`, string(PhaseOver))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stops := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		stops[id] = true
	}
	return stops, rows.Err()
}

// Abandoned closes runs a previous clock left in hand. A clock is only ever
// taken from a process that is gone — the lock dies with it — so a run still
// "running" is one nobody is running; it is recorded as stopped, and when the
// line says codeaf closed it, its automation is due again and runs once, late,
// which is the rule for any run codeaf closing cut off ([Store.Finish]).
func (s *Store) Abandoned(line string) (int, error) {
	var closed int
	err := s.write(func(tx *sql.Tx, seq int64) error {
		// THE RUNS ARE READ BEFORE THEY ARE CLOSED, because each one closed with
		// codeaf's own line makes its automation due again ([Store.Finish]).
		rows, err := tx.Query(`SELECT automation_id FROM runs WHERE phase = ?`, string(PhaseRunning))
		if err != nil {
			return err
		}
		var cut []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			cut = append(cut, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		res, err := tx.Exec(`UPDATE runs SET phase = ?, finished_ms = ?, outcome = ?, line = ?, seq = ? WHERE phase = ?`,
			string(PhaseOver), ms(s.now()), string(OutcomeStopped), line, seq, string(PhaseRunning))
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		closed = int(n)
		if line != LineClosed {
			return nil
		}
		// A GONE CLOCK SAYS NOTHING ABOUT WHEN IT WENT, so the runs it left are
		// due from the hour before this one: late, as they are.
		at := s.now().Add(-time.Hour)
		for _, id := range cut {
			if err := dueAgain(tx, seq, id, at); err != nil {
				return err
			}
		}
		return nil
	})
	return closed, err
}

// Runs is an automation's history, newest first, at most limit long.
func (s *Store) Runs(id string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 50
	}
	return s.queryRuns(`WHERE automation_id = ? ORDER BY id DESC LIMIT ?`, id, limit)
}

// Run reads one run.
func (s *Store) Run(id int64) (Run, error) {
	runs, err := s.queryRuns(`WHERE id = ?`, id)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, ErrNotFound
	}
	return runs[0], nil
}

// Changes is every run that changed after the cursor, in the order it changed,
// and the cursor to ask from next time. A window keeps the cursor and reads
// what is new; nobody has to be the process that ran it.
//
// THE COUNTER IS READ FIRST AND THE RUNS ARE READ UP TO IT. Every write stamps
// its rows and moves the counter in one transaction, so every run at or below
// the counter just read is already committed; read the other way round, a
// write landing between the two reads would move the cursor past a run that
// was never returned, and its news would be lost for good.
func (s *Store) Changes(after int64) ([]Run, int64, error) {
	var seq int64
	if err := s.db.QueryRow(`SELECT seq FROM counter WHERE id = 1`).Scan(&seq); err != nil {
		return nil, after, err
	}
	if seq <= after {
		return nil, after, nil
	}
	runs, err := s.queryRuns(`WHERE seq > ? AND seq <= ? ORDER BY seq`, after, seq)
	if err != nil {
		return nil, after, err
	}
	return runs, seq, nil
}

// Claim reports whether the caller is the first to ask for a run — the one
// window on the machine that raises its desktop notification, when several are
// open and every one of them read the same news.
//
// IT MOVES NO CURSOR. The run's news has already been read by every window, and
// a claim that stamped it again would hand it to all of them a second time.
func (s *Store) Claim(id int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE runs SET told = 1 WHERE id = ? AND told = 0`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Cursor is the store's change counter now: a window that wants only what
// happens from here on starts from it.
func (s *Store) Cursor() (int64, error) {
	var seq int64
	err := s.db.QueryRow(`SELECT seq FROM counter WHERE id = 1`).Scan(&seq)
	return seq, err
}

func (s *Store) queryRuns(where string, args ...any) ([]Run, error) {
	// When a run asked rides along in the same read (store_asked.go).
	rows, err := s.db.Query(`SELECT runs.id, runs.automation_id, runs.due_ms, runs.why, runs.phase, runs.started_ms, runs.finished_ms, runs.outcome, runs.line, runs.detail, runs.usd, runs.transcript, COALESCE(run_asked.asked_ms, 0), COALESCE(run_conversations.conversation_id, '') FROM runs LEFT JOIN run_asked ON run_asked.run_id = runs.id LEFT JOIN run_conversations ON run_conversations.run_id = runs.id `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		var r Run
		var due, started, finished, asked int64
		var why, phase, outcome string
		if err := rows.Scan(&r.ID, &r.AutomationID, &due, &why, &phase, &started, &finished, &outcome, &r.Line, &r.Detail, &r.USD, &r.Transcript, &asked, &r.ConversationID); err != nil {
			return nil, err
		}
		r.Due, r.Started, r.Finished, r.Asked = fromMS(due), fromMS(started), fromMS(finished), fromMS(asked)
		r.Why, r.Phase, r.Outcome = Why(why), Phase(phase), Outcome(outcome)
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// write runs change inside one immediate transaction with a fresh value of the
// change counter, which every row it touches is stamped with.
func (s *Store) write(change func(tx *sql.Tx, seq int64) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	defer tx.Rollback()
	var seq int64
	if err := tx.QueryRow(`UPDATE counter SET seq = seq + 1 WHERE id = 1 RETURNING seq`).Scan(&seq); err != nil {
		return fmt.Errorf("automations: %w", err)
	}
	if err := change(tx, seq); err != nil {
		return err
	}
	return tx.Commit()
}

type scanner interface{ Scan(dest ...any) error }

func scanAutomation(row scanner) (Automation, error) {
	var doc, status, seen, memo string
	var next, revision int64
	if err := row.Scan(&doc, &status, &next, &seen, &memo, &revision); err != nil {
		return Automation{}, err
	}
	return decodeAutomation(doc, status, next, seen, memo, revision)
}

// decodeAutomation is one stored row's columns made an automation.
func decodeAutomation(doc, status string, next int64, seen, memo string, revision int64) (Automation, error) {
	var a Automation
	if err := json.Unmarshal([]byte(doc), &a); err != nil {
		return Automation{}, fmt.Errorf("automations: a damaged row: %w", err)
	}
	// THE COLUMNS ARE THE TRUTH FOR THE CLOCK'S STATE; the document carries the
	// person's half and is rewritten with them, so it can only lag, never lead.
	a.Status = Status(status)
	a.Next = fromMS(next)
	a.Seen = seen
	a.Memo = memo
	a.Revision = revision
	a.Last = nil
	return a, nil
}

func sortAutomations(all []Automation) {
	rank := func(a Automation) int {
		switch a.Status {
		case StatusActive:
			return 0
		case StatusPaused:
			return 1
		}
		return 2
	}
	for i := 1; i < len(all); i++ {
		for j := i; j > 0; j-- {
			a, b := all[j-1], all[j]
			ra, rb := rank(a), rank(b)
			swap := ra > rb
			if ra == rb {
				switch {
				case a.Next.IsZero() && !b.Next.IsZero():
					swap = true
				case !a.Next.IsZero() && !b.Next.IsZero():
					swap = a.Next.After(b.Next)
				case a.Next.IsZero() && b.Next.IsZero():
					swap = a.Created.Before(b.Created)
				}
			}
			if !swap {
				break
			}
			all[j-1], all[j] = b, a
		}
	}
}

func lookChanged(a, b *Look) bool {
	if (a == nil) != (b == nil) {
		return true
	}
	if a == nil {
		return false
	}
	return a.Command != b.Command || a.Files != b.Files || a.Tool != b.Tool || string(a.Args) != string(b.Args) || a.Condition != b.Condition
}

// ScheduleChanged reports whether b is a different schedule from a: another
// moment, another rhythm or another zone. It is the ONE reading of that, which
// [Store.Update] reschedules on and a change's card works its next run out by
// (internal/session's automation_tool.go), so the card cannot promise a next run
// the save does not give.
func ScheduleChanged(a, b Schedule) bool {
	return !a.At.Equal(b.At) || strings.TrimSpace(a.Every) != strings.TrimSpace(b.Every) || a.Zone != b.Zone
}

// NextAfterChange is the next run [Store.Update] gives stored saved as changed
// at now. It is the ONE reading a change's card says its next run by, through
// either door — the conversation's change (internal/session's
// automation_tool.go) and the typed edit (internal/tui3's automationscmd.go) —
// so a card cannot promise a next run the save does not give: a new schedule
// worked out again from now, the next run it already has for an unchanged one
// (none for a finished one), and none while it is paused, because a paused
// automation does not run whatever its schedule says.
func NextAfterChange(stored, changed Automation, now time.Time) (time.Time, error) {
	switch {
	case stored.Status == StatusPaused:
		return time.Time{}, nil
	case !ScheduleChanged(stored.Schedule, changed.Schedule):
		return stored.Next, nil
	}
	return rescheduled(changed.Schedule, now).First(now)
}

// rescheduled is a new schedule as [Store.Update] keeps it: an interval counts
// from the moment it was changed.
func rescheduled(s Schedule, now time.Time) Schedule {
	if s.Repeats() && s.Interval() > 0 {
		s.Anchor = now
	}
	return s
}

// errPassed refuses a one-time moment that is not after now, said in the
// schedule's own zone. A moment in now's own minute is said to the second:
// `20:33 has already passed` read at 20:33:05 looks like a clock disagreeing
// with itself.
func errPassed(s Schedule, now time.Time) error {
	loc, err := s.location()
	if err != nil {
		loc = time.Local
	}
	layout := "Mon 2 Jan 15:04"
	if s.At.Truncate(time.Minute).Equal(now.Truncate(time.Minute)) {
		layout += ":05"
	}
	return fmt.Errorf("%s has already passed", s.At.In(loc).Format(layout))
}

func newID() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}
