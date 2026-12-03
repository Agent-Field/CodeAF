// Package phoneops records a phone action's intent before it reaches an
// existing checked verb and records its result once that verb returns.
package phoneops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Agent-Field/codeaf/internal/filelock"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
)

const MaxBatch = 8

var word = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,120}$`)

func ValidKey(key string) bool { return word.MatchString(key) }

type Batch struct {
	Key      string     `json:"key"`
	NotAfter int64      `json:"not_after,omitempty"`
	Items    []Decision `json:"items"`
}

type Decision struct {
	ID         string     `json:"id"`
	Revision   string     `json:"revision"`
	Action     string     `json:"action"`
	Option     string     `json:"option,omitempty"`
	Text       string     `json:"text,omitempty"`
	Scope      string     `json:"scope,omitempty"`
	Until      *time.Time `json:"until,omitempty"`
	AsideID    string     `json:"aside_id,omitempty"`
	ShareAside bool       `json:"share_aside,omitempty"`
}

type Winner struct {
	Option  string    `json:"option,omitempty"`
	Text    string    `json:"text,omitempty"`
	Actor   string    `json:"actor,omitempty"`
	ActorID string    `json:"actor_id,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Source  string    `json:"source"`
}

type Result struct {
	ID       string             `json:"id,omitempty"`
	Kind     string             `json:"kind,omitempty"`
	Subject  string             `json:"subject,omitempty"`
	State    string             `json:"state"`
	Reason   string             `json:"reason,omitempty"`
	Message  string             `json:"message,omitempty"`
	Revision string             `json:"revision,omitempty"`
	Winner   *Winner            `json:"winner,omitempty"`
	Items    []Result           `json:"items,omitempty"`
	Aside    *phoneaside.Thread `json:"aside,omitempty"`
	AsideID  string             `json:"aside_id,omitempty"`
}

type record struct {
	Digest string `json:"digest"`
	Result Result `json:"result"`
}

type Journal struct{ Root string }

func (j Journal) Apply(scope, key string, body []byte, apply func() (Result, error)) (Result, error) {
	return j.ApplyTracked(scope, key, "", body, apply)
}

func (j Journal) ApplyTracked(scope, key, method string, body []byte, apply func() (Result, error)) (Result, error) {
	if !ValidKey(key) {
		return Result{State: "refused", Reason: "bad_call"}, nil
	}
	path := j.path(scope, key)
	if err := os.MkdirAll(j.Root, 0700); err != nil {
		return Result{}, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return Result{}, err
	}
	defer lock.Close()
	if err := filelock.Lock(lock, true, false); err != nil {
		return Result{}, err
	}
	defer filelock.Unlock(lock)
	digest := hash(body)
	previous, err := read(path)
	if err == nil {
		if previous.Digest != digest {
			return Result{State: "refused", Reason: "key_conflict"}, nil
		}
		return previous.Result, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Result{}, err
	}
	if method != "" {
		if err := j.rememberReceipt(scope, key, method); err != nil {
			return Result{}, err
		}
	}
	pending := record{Digest: digest, Result: Result{State: "ambiguous", Reason: "delivery_unknown"}}
	if err := write(path, pending); err != nil {
		return Result{}, err
	}
	result, err := apply()
	if err != nil {
		return Result{}, err
	}
	return result, write(path, record{Digest: digest, Result: result})
}

func (j Journal) Read(scope, key string) (Result, error) {
	if !ValidKey(key) {
		return Result{State: "refused", Reason: "bad_call"}, nil
	}
	row, err := read(j.path(scope, key))
	if errors.Is(err, os.ErrNotExist) {
		return Result{State: "waiting"}, nil
	}
	return row.Result, err
}

func (j Journal) path(scope, key string) string {
	return filepath.Join(j.Root, hash([]byte(scope+"\x00"+key))+".json")
}

func hash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func read(path string) (record, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return record{}, err
	}
	var row record
	err = json.Unmarshal(raw, &row)
	return row, err
}

func write(path string, row any) error {
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "phone-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err := fsreplace.Rename(f.Name(), path); err != nil {
		return err
	}
	return fsreplace.SyncDir(dir)
}

// LinkAside resolves a private thread under the answer's own receipt scope.
// Only an explicit share adds any of the thread's words to the source.
func (j Journal) LinkAside(scope string, item Decision, now time.Time) (Decision, bool) {
	if item.AsideID == "" {
		return item, !item.ShareAside
	}
	result, err := j.Read(scope, item.AsideID)
	if err != nil || result.Aside == nil || !now.Before(result.Aside.Expires) ||
		result.Aside.Anchor.ID != item.ID || result.Aside.Anchor.Revision != item.Revision {
		return item, false
	}
	if item.ShareAside && item.Action == "snooze" {
		return item, false
	}
	if item.ShareAside {
		if item.Text != "" {
			item.Text += "\n\n"
		}
		item.Text += "Shared aside: " + phonefeed.DisplayText(result.Aside.Answer, 800)
	}
	item.AsideID, item.ShareAside = "", false
	return item, true
}
