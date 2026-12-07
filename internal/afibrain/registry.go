package afibrain

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// KindSpec is a Topic kind: its slots (the keys that supersede), how long its
// topics live, and how its one-line status is composed from current facts.
// A new kind is one KindSpec plus RegisterKind; the core does not change.
type KindSpec struct {
	Name  Kind
	Title string
	// Slots are the fact keys a new value supersedes in place.
	Slots []string
	// Expiry is when a topic of this kind stops mattering, given its facts;
	// nil time means it never expires on its own.
	Expiry func(t Topic, now time.Time) *time.Time
	// Status composes the one line of current truth; nil uses the default
	// (the most important current slots joined by " · ").
	Status func(t Topic) []Segment
}

// HasSlot reports whether slot belongs to the kind.
func (k KindSpec) HasSlot(slot string) bool {
	for _, s := range k.Slots {
		if s == slot {
			return true
		}
	}
	return false
}

// Source is a plugin that produces signals. Poll is incremental from cursor
// and returns the next cursor; it is called on a timer and whenever a push
// hint arrives. A source never decides scope: the host stamps it.
type Source interface {
	Name() string
	Poll(ctx context.Context, cursor string) (signals []Signal, next string, err error)
}

// Reversibility classes for the restraint grid.
type Reversibility string

const (
	ReversibleEasy Reversibility = "easy"
	ReversibleHard Reversibility = "hard"
	ReachesOthers  Reversibility = "reaches_others"
)

// Receipt is what an Actor leaves behind; Cause links it to the signal and
// topic that caused it (shared with the results lane).
type Receipt struct {
	ID         string     `json:"id"`
	ActionType string     `json:"actionType"`
	TopicID    string     `json:"topicId"`
	Signal     string     `json:"signal,omitempty"`
	Summary    []Segment  `json:"summary"`
	UndoUntil  *time.Time `json:"undoUntil,omitempty"`
}

// Actor performs one action type with the person's own permissions, through
// the host's existing approval path.
type Actor interface {
	ActionType() string
	Reversibility() Reversibility
	Act(ctx context.Context, t Topic, args map[string]string) (Receipt, error)
	Undo(ctx context.Context, r Receipt) error
}

// Registry holds the pluggable kinds, sources and actors. The default
// registry (Default) is populated by package kinds at init.
type Registry struct {
	mu      sync.RWMutex
	kinds   map[Kind]KindSpec
	sources map[string]Source
	actors  map[string]Actor
}

// NewRegistry makes an empty registry (tests use their own).
func NewRegistry() *Registry {
	return &Registry{kinds: map[Kind]KindSpec{}, sources: map[string]Source{}, actors: map[string]Actor{}}
}

// Default is the process registry.
var Default = NewRegistry()

// RegisterKind adds a kind; registering a name twice is a programming error.
func (r *Registry) RegisterKind(k KindSpec) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.kinds[k.Name]; dup {
		panic(fmt.Sprintf("afibrain: kind %q registered twice", k.Name))
	}
	r.kinds[k.Name] = k
}

// Kind returns a kind's spec, falling back to generic for unknown names.
func (r *Registry) Kind(name Kind) KindSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if k, ok := r.kinds[name]; ok {
		return k
	}
	if g, ok := r.kinds[KindGeneric]; ok {
		return g
	}
	return KindSpec{Name: KindGeneric, Title: "Topic"}
}

// Known reports whether a kind is registered.
func (r *Registry) Known(name Kind) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.kinds[name]
	return ok
}

// Kinds lists registered kinds by name.
func (r *Registry) Kinds() []KindSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]KindSpec, 0, len(r.kinds))
	for _, k := range r.kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// RegisterSource adds a signal source plugin.
func (r *Registry) RegisterSource(s Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources[s.Name()] = s
}

// Sources lists the sources by name.
func (r *Registry) Sources() []Source {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Source, 0, len(r.sources))
	for _, s := range r.sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// RegisterActor adds an action type.
func (r *Registry) RegisterActor(a Actor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actors[a.ActionType()] = a
}

// Actor returns an action type's actor.
func (r *Registry) Actor(actionType string) (Actor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.actors[actionType]
	return a, ok
}
