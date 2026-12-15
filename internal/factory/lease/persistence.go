package lease

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/filelock"
)

const schema = 1

type publisherReceipt struct {
	Lease     Lease        `json:"lease"`
	Item      factory.Item `json:"item"`
	Restarted bool         `json:"restarted,omitempty"`
}

type document struct {
	Receipts []publisherReceipt `json:"publisher_receipts,omitempty"`
	Schema   int                `json:"schema"`
	Leases   []Lease            `json:"leases"`
	// Signals are what people asked of a job that its worker has not yet
	// collected, keyed by job id. They live beside the leases, under the same
	// lock, so a verb and the hold it is meant for can never disagree.
	Signals map[int][]Signal `json:"signals,omitempty"`
	// Withdrawn keeps the last replaced lease for each worker until its next
	// pull. Losing execution authority is different from a person's Stop.
	Withdrawn map[string]string `json:"withdrawn,omitempty"`
	// Stopped keeps the last lease revoked by a person's Stop for each worker
	// until its next pull, so an expired or lost hold is never mistaken for Stop.
	Stopped map[string]string `json:"stopped,omitempty"`
	// track follows the holds across the writes of one locked change, so a
	// hold that leaves the file is counted as runner time once.
	track *holdTrack
}

// holdTrack is the holds as last written, and the holds that left since.
type holdTrack struct {
	was   []Lease
	ended []Lease
}

// holdKey names one hold: its id, or for an older one its job and start.
func holdKey(l Lease) string {
	if l.ID != "" {
		return l.ID
	}
	return fmt.Sprintf("%d@%s", l.Job, l.Since.Format(time.RFC3339Nano))
}

// noteWritten records the holds in written that ended since the last write.
func (t *holdTrack) noteWritten(written []Lease) {
	if t == nil {
		return
	}
	still := make(map[string]bool, len(written))
	for _, l := range written {
		still[holdKey(l)] = true
	}
	for _, l := range t.was {
		if !still[holdKey(l)] {
			t.ended = append(t.ended, l)
		}
	}
	t.was = slices.Clone(written)
}

// countRunnerTime puts each ended hold's wall time on its job: from its start
// to now while it was still live, else to when its runner was last heard. A
// stop-only hold runs nothing and is not counted. A job that is gone keeps
// nothing, and a write that fails loses only that span: runner time is a
// record, never a reason to refuse the lease change it follows.
//
// A HOLD IS PRICED AT THE OPERATOR'S PRICE FOR ITS MACHINE AS IT ENDS, read
// once per change; settings that cannot be read count the time unpriced,
// never at a guessed price.
func (d *Desk) countRunnerTime(ended []Lease, now time.Time) {
	if len(ended) == 0 {
		return
	}
	var prices map[string]float64
	if settings, err := d.store.RunnerSettings(); err == nil {
		prices = settings.RunnerPrices
	}
	for _, held := range ended {
		if held.StopOnly || held.Since.IsZero() {
			continue
		}
		until := now
		if !held.live(now) {
			until = held.HeartbeatAt
		}
		span := until.Sub(held.Since)
		if span <= 0 {
			continue
		}
		_ = d.store.Annotate(held.Job, func(it *factory.Item) error {
			factory.AddRunnerTime(it, held.Machine, span, prices[held.Machine])
			return nil
		})
	}
}

// File is the shared document's name beside the factory's numbered job files.
const File = "leases.json"

// Path names the shared document beside the factory's numbered job files.
func (d *Desk) Path() string { return filepath.Join(d.store.Root(), File) }

// RenewalShape is the lease document as a look reads it: every hold, signal,
// receipt and withdrawal, WITHOUT the two facts a renewal moves (when a hold
// was last heard and when it expires). A held job's runner renews its hold
// every [HeartbeatEvery], so the file is rewritten every two seconds per hold
// while nothing a pull could find has changed; two equal shapes say a pull
// woken by that rewrite would find what it found before. ok is false for a
// document that cannot be read, which is never the same as another.
//
// EXPIRY IS NOT IN THE SHAPE, and needs not be: a hold expires because it was
// NOT renewed, so no write announces it. A look made at the end of a pull's
// wait is what requeues it, as it always was.
func RenewalShape(data []byte) (shape string, ok bool) {
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", false
	}
	for i := range doc.Leases {
		doc.Leases[i].HeartbeatAt, doc.Leases[i].ExpiresAt = time.Time{}, time.Time{}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return "", false
	}
	return string(out), true
}

func (d *Desk) locked(change func(*document, time.Time) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	lock, err := os.OpenFile(filepath.Join(d.store.Root(), "leases.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := filelock.Lock(lock, true, false); err != nil {
		return err
	}
	defer func() { _ = filelock.Unlock(lock) }()
	doc, err := d.readLocked()
	if err != nil {
		return err
	}
	doc.track = &holdTrack{was: slices.Clone(doc.Leases)}
	now := d.now()
	err = change(&doc, now)
	d.countRunnerTime(doc.track.ended, now)
	return err
}

// readLocked checks the file under the cross-process lock. The usual
// heartbeat reads only holds, which are values. Give each operation its
// own slice so a failed write cannot change the next reader's answer.
// Documents with signals or receipts have nested mutable state and take
// the ordinary read path.
func (d *Desk) readLocked() (document, error) {
	info, err := os.Stat(d.Path())
	if err == nil && sameFile(d.leaseFile, info) {
		return document{Schema: schema, Leases: slices.Clone(d.leases)}, nil
	}
	d.leaseFile, d.leases = nil, nil
	if os.IsNotExist(err) {
		return document{Schema: schema}, nil
	}
	doc, err := d.read()
	if err == nil && info != nil && doc.Receipts == nil && doc.Signals == nil && doc.Withdrawn == nil && doc.Stopped == nil {
		d.leaseFile, d.leases = info, slices.Clone(doc.Leases)
	}
	return doc, err
}

func (d *Desk) read() (document, error) {
	data, err := os.ReadFile(d.Path())
	if os.IsNotExist(err) {
		return document{Schema: schema}, nil
	}
	if err != nil {
		return document{}, err
	}
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return document{}, fmt.Errorf("factory lease: cannot read leases.json: %w", err)
	}
	if doc.Schema != schema {
		return document{}, fmt.Errorf("factory lease: unsupported leases.json schema %d", doc.Schema)
	}
	return doc, validate(doc.Leases)
}

// validate refuses an unreadable desk rather than treating it as empty. Losing
// evidence of ownership is never permission to start the same work again.
func validate(leases []Lease) error {
	jobs, workers, ids := map[int]bool{}, map[string]bool{}, map[string]bool{}
	for _, held := range leases {
		if held.Job <= 0 || held.Worker == "" || factory.NormalizeHandle(held.Handle) == "" || held.ExpiresAt.IsZero() {
			return fmt.Errorf("factory lease: invalid lease for job %d", held.Job)
		}
		if jobs[held.Job] || workers[held.Worker] || (held.ID != "" && ids[held.ID]) {
			return fmt.Errorf("factory lease: duplicate job or worker in leases.json")
		}
		jobs[held.Job], workers[held.Worker], ids[held.ID] = true, true, true
	}
	return nil
}

func (d *Desk) write(doc document) error {
	doc.Schema = schema
	if doc.Leases == nil {
		doc.Leases = []Lease{}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	write := d.persist
	if write == nil {
		write = writeAtomic
	}
	if err := write(d.Path(), append(data, '\n')); err != nil {
		return err
	}
	doc.track.noteWritten(doc.Leases)
	return nil
}

// writeAtomic publishes a complete synced document; a partial write can never
// turn the live claims desk into an empty or undecodable file.
func writeAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".leases.*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
