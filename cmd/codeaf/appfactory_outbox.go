package main

// THE FACTORY OUTBOX (EF6 "Write replies; they send when it's back").
//
// A reply written while the factory does not answer is kept in
// <app dir>/factory-outbox.json and sent, oldest first, once the factory
// answers again. Only a job answer is kept: it names its question and the
// job revision it was written against, so the factory refuses a late send
// that no longer applies instead of acting twice. A refused item stays as
// failed, with the factory's words, until the person drops it.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/redact"
)

// appOutboxEvery is how often a waiting outbox tries the factory again.
const appOutboxEvery = 30 * time.Second

type appFactoryOutbox struct {
	mu      sync.Mutex
	path    string
	started bool
	send    func(context.Context, appwire.FactoryJobAnswerParams) error
	stopped func() bool
	now     func() time.Time
}

var _ appwire.FactoryOutbox = (*appBackend)(nil)

func (b *appBackend) outbox() *appFactoryOutbox {
	b.outboxOnce.Do(func() {
		b.factoryOutbox = &appFactoryOutbox{
			path: filepath.Join(b.factoryHub().dir(), "factory-outbox.json"),
			send: func(ctx context.Context, a appwire.FactoryJobAnswerParams) error {
				_, err := b.FactoryJobAnswer(ctx, a)
				return err
			},
			stopped: func() bool {
				closing := false
				b.locked(func() { closing = b.closing })
				return closing
			},
			now: time.Now,
		}
	})
	return b.factoryOutbox
}

func (b *appBackend) FactoryOutboxAdd(_ context.Context, a appwire.FactoryJobAnswerParams) (appwire.FactoryOutboxItem, error) {
	return b.outbox().add(a)
}

func (b *appBackend) FactoryOutboxList(_ context.Context, factory string) (appwire.FactoryOutboxList, error) {
	o := b.outbox()
	items, err := o.read()
	o.resume(items)
	out := appwire.FactoryOutboxList{Items: []appwire.FactoryOutboxItem{}}
	for _, it := range items {
		if factory == "" || it.Answer.Factory == factory {
			out.Items = append(out.Items, it)
		}
	}
	return out, err
}

func (b *appBackend) FactoryOutboxDrop(_ context.Context, id string) error {
	o := b.outbox()
	o.mu.Lock()
	defer o.mu.Unlock()
	items, err := o.load()
	if err != nil {
		return err
	}
	kept := items[:0]
	found := false
	for _, it := range items {
		if it.ID == id {
			found = true
			continue
		}
		kept = append(kept, it)
	}
	if !found {
		return appwire.Errorf(appwire.CodeNotFound, "That reply is not waiting")
	}
	return o.save(kept)
}

func (o *appFactoryOutbox) add(a appwire.FactoryJobAnswerParams) (appwire.FactoryOutboxItem, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	items, err := o.load()
	if err != nil {
		return appwire.FactoryOutboxItem{}, err
	}
	if len(items) >= appwire.FactoryOutboxMost {
		return appwire.FactoryOutboxItem{}, appwire.Errorf(appwire.CodeBadParams, "%d replies are already waiting for a factory; send this once some of them are", appwire.FactoryOutboxMost)
	}
	item := appwire.FactoryOutboxItem{ID: "out_" + rand.Text()[:12], At: o.now().UTC(), Answer: a, State: "waiting"}
	if err := o.save(append(items, item)); err != nil {
		return appwire.FactoryOutboxItem{}, err
	}
	if !o.started {
		o.started = true
		guard.Go("app/factory outbox", o.loop)
	}
	return item, nil
}

// resume starts sending again after a restart: the first read of an outbox
// that still holds waiting replies picks the loop back up.
func (o *appFactoryOutbox) resume(items []appwire.FactoryOutboxItem) {
	for _, it := range items {
		if it.State == "waiting" {
			if o.claimLoop() {
				guard.Go("app/factory outbox", o.loop)
			}
			return
		}
	}
}

// claimLoop says whether the caller is the one to start the sending loop, and
// marks it started. The lock is released from a defer so a panic a guard
// absorbs cannot leave the outbox locked.
func (o *appFactoryOutbox) claimLoop() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	start := !o.started
	o.started = true
	return start
}

// releaseLoop marks the sending loop as ended, so the next reply starts it again.
func (o *appFactoryOutbox) releaseLoop() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.started = false
}

func (o *appFactoryOutbox) read() ([]appwire.FactoryOutboxItem, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.load()
}

func (o *appFactoryOutbox) load() ([]appwire.FactoryOutboxItem, error) {
	raw, err := os.ReadFile(o.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []appwire.FactoryOutboxItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (o *appFactoryOutbox) save(items []appwire.FactoryOutboxItem) error {
	if err := os.MkdirAll(filepath.Dir(o.path), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return err
	}
	tmp := o.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, o.path)
}

func (o *appFactoryOutbox) loop() {
	for {
		time.Sleep(appOutboxEvery)
		if o.stopped() {
			return
		}
		if waiting := o.flush(context.Background()); !waiting {
			o.releaseLoop()
			return
		}
	}
}

// flush tries each waiting reply once, oldest first, and stops at the first
// factory that still does not answer so replies to it keep their order. It
// says whether anything is still waiting.
func (o *appFactoryOutbox) flush(ctx context.Context) bool {
	items, err := o.read()
	if err != nil {
		return true
	}
	down := map[string]bool{}
	for _, it := range items {
		if it.State != "waiting" || down[it.Answer.Factory] {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := o.send(cctx, it.Answer)
		cancel()
		o.settle(it.ID, err, down)
	}
	left, _ := o.read()
	for _, it := range left {
		if it.State == "waiting" {
			return true
		}
	}
	return false
}

func (o *appFactoryOutbox) settle(id string, err error, down map[string]bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	items, lerr := o.load()
	if lerr != nil {
		return
	}
	now := o.now().UTC()
	kept := items[:0]
	for _, it := range items {
		if it.ID != id {
			kept = append(kept, it)
			continue
		}
		var w *appwire.Error
		switch {
		case err == nil:
			continue // sent: it leaves the outbox
		case errors.As(err, &w) && w.Code == appwire.CodeUnreachable:
			down[it.Answer.Factory] = true
			it.Tries++
			it.LastTried = &now
		default:
			it.Tries++
			it.LastTried = &now
			it.State, it.Error = "failed", redact.Secrets(err.Error())
		}
		kept = append(kept, it)
	}
	_ = o.save(kept)
}
