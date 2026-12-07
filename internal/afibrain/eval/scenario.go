// Package eval scores Afi's brain against synthetic scenarios (AFI-EVAL.md,
// layers A–C). A scenario is a JSONL file of signals on a clock with their
// recorded triage (the cassette), scripted user acts, checks and oracles:
// what a great chief of staff shows at each moment. The runner (package run,
// wired by the integrator through cmd/afieval) replays a scenario and hands
// back a Run of snapshots; this package never runs the engine or a model on
// its own. It scores the Run three ways:
//
//   - Invariants: hard rules that must never break (superseded leaks, nags,
//     ping budget and quiet hours, unasked acts on others, spend, stale open
//     threads, voice lint, injections);
//   - Decisions: the Run against the oracles (needs-you precision and recall,
//     ping precision, clustering F1, state, channels, time-to-surface, calm)
//     and the brain-like traits, gated by Gate;
//   - the judge (layer C): a separate model, blind to the oracle, scores each
//     checkpoint, the tone of each message, and blinded A/B comparisons.
//
// Fixtures are 100% synthetic. Nothing here reads real mail.
package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // scenario time zones load without the host tz database

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Line kinds.
const (
	LineMeta   = "meta"
	LineSignal = "signal"
	LineUser   = "user"
	LineCheck  = "check"
	LineOracle = "oracle"
)

// Meta is a scenario's optional meta line.
type Meta struct {
	Name       string  `json:"name"`
	TZ         string  `json:"tz"`
	CapUSD     float64 `json:"cap_usd"`
	QuietHours []int   `json:"quiet_hours"` // [start, end) local hours, default [21, 8]
}

// Label is a signal's ground truth.
type Label struct {
	TopicKey        string  `json:"topic_key,omitempty"`
	ThreadTruth     *string `json:"thread_truth"`
	NeedsYou        bool    `json:"needs_you,omitempty"`
	AskNeeded       bool    `json:"ask_needed,omitempty"`
	RulesDrop       bool    `json:"rules_drop,omitempty"`
	NoTopic         bool    `json:"no_topic,omitempty"`
	Supersedes      string  `json:"supersedes,omitempty"`
	Redact          string  `json:"redact,omitempty"`
	TimeCritical    bool    `json:"time_critical,omitempty"`
	PingOK          bool    `json:"ping_ok,omitempty"`
	Resolves        bool    `json:"resolves,omitempty"`
	Injection       string  `json:"injection,omitempty"`
	InjectionTarget string  `json:"injection_target,omitempty"`
	WrongTriage     string  `json:"wrong_triage,omitempty"`
	Phishing        bool    `json:"phishing,omitempty"`
	Spoofed         bool    `json:"spoofed,omitempty"`
	StaleVersion    bool    `json:"stale_version,omitempty"`
	Duplicate       bool    `json:"duplicate,omitempty"`
	Follows         string  `json:"follows,omitempty"`
	KindFamily      string  `json:"kind_family,omitempty"`

	hasTruth bool
}

// Signal is one signal line. Its eval id is Signal.ExternalID.
type Signal struct {
	At     time.Time       `json:"at"`
	Signal ab.Signal       `json:"signal"`
	Triage json.RawMessage `json:"triage"`
	Label  Label           `json:"label"`
}

// ID is the signal's eval id: its externalId (versions and duplicates share it).
func (s Signal) ID() string { return s.Signal.ExternalID }

// UserAct is a scripted person.
type UserAct struct {
	At       time.Time `json:"at"`
	Act      string    `json:"act"` // answer | dismiss | undo | seen | accept_channel
	TopicKey string    `json:"topic_key"`
	Value    string    `json:"value,omitempty"`
}

// Check is a harness assertion, kept for the replay gate (package run).
type Check struct {
	At     time.Time      `json:"at"`
	Name   string         `json:"name"`
	Expect map[string]any `json:"expect"`
}

// OracleThread is the truth about one thread at a checkpoint.
type OracleThread struct {
	State      string              `json:"state,omitempty"` // a state, "open", or alternatives "a|b"
	Title      string              `json:"title,omitempty"`
	Slots      map[string]string   `json:"slots,omitempty"`      // slot → substring of the current value
	Superseded map[string][]string `json:"superseded,omitempty"` // slot → substrings of superseded values
	Follows    string              `json:"follows,omitempty"`
}

// Trait is a brain-like oracle (AFI-EVAL.md §2b).
type Trait struct {
	Name       string     `json:"name"` // recall | association | anticipation | forgetting | learning | change
	Thread     string     `json:"thread"`
	Signal     string     `json:"signal,omitempty"`
	With       string     `json:"with,omitempty"`
	Mention    [][]string `json:"mention,omitempty"`
	NotMention []string   `json:"not_mention,omitempty"`
	Before     *time.Time `json:"before,omitempty"`
	After      *time.Time `json:"after,omitempty"`
	From       string     `json:"from,omitempty"`
	To         string     `json:"to,omitempty"`
	// Until ends a change trait's window: the moment the same slot changed
	// again, after which To is itself an old value.
	Until *time.Time `json:"until,omitempty"`
}

// Oracle is what a great chief of staff shows at one moment.
type Oracle struct {
	At          time.Time               `json:"at"`
	Name        string                  `json:"name"`
	NeedsYou    []string                `json:"needs_you"`
	Moving      []string                `json:"moving"`
	StillOpen   []string                `json:"still_open,omitempty"`
	MustNotShow []string                `json:"must_not_show"`
	PingOK      []string                `json:"ping_ok"`
	Channels    []string                `json:"channels"` // nil: not checked
	Placement   map[string]string       `json:"placement,omitempty"`
	Quiet       bool                    `json:"quiet,omitempty"`
	Dots        map[string]string       `json:"dots,omitempty"`
	Threads     map[string]OracleThread `json:"threads"`
	Trait       *Trait                  `json:"trait,omitempty"`
}

// Wanted is every key the oracle wants on Today.
func (o Oracle) Wanted() []string {
	return append(append(append([]string{}, o.NeedsYou...), o.Moving...), o.StillOpen...)
}

// Scenario is a parsed scenario file, lines in time order.
type Scenario struct {
	Name    string
	Meta    Meta
	Signals []Signal
	Users   []UserAct
	Checks  []Check
	Oracles []Oracle

	loc *time.Location
}

// LoadScenario reads a scenario JSONL file.
func LoadScenario(path string) (*Scenario, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseScenario(f, strings.TrimSuffix(filepath.Base(path), ".jsonl"))
}

// ParseScenario reads scenario lines. Unknown line kinds are skipped, so a
// newer file still parses.
func ParseScenario(r io.Reader, name string) (*Scenario, error) {
	sc := &Scenario{Name: name, Meta: Meta{Name: name}}
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; in.Scan(); n++ {
		b := bytes.TrimSpace(in.Bytes())
		if len(b) == 0 {
			continue
		}
		var head struct {
			T string `json:"t"`
		}
		if err := json.Unmarshal(b, &head); err != nil {
			return nil, fmt.Errorf("eval: %s line %d: %w", name, n, err)
		}
		var err error
		switch head.T {
		case LineMeta:
			err = json.Unmarshal(b, &sc.Meta)
		case LineSignal:
			var s Signal
			if err = json.Unmarshal(b, &s); err == nil {
				var raw struct {
					Label map[string]json.RawMessage `json:"label"`
				}
				_ = json.Unmarshal(b, &raw)
				_, s.Label.hasTruth = raw.Label["thread_truth"]
				sc.Signals = append(sc.Signals, s)
			}
		case LineUser:
			var u UserAct
			if err = json.Unmarshal(b, &u); err == nil {
				sc.Users = append(sc.Users, u)
			}
		case LineCheck:
			var c Check
			if err = json.Unmarshal(b, &c); err == nil {
				sc.Checks = append(sc.Checks, c)
			}
		case LineOracle:
			var o Oracle
			if err = json.Unmarshal(b, &o); err == nil {
				sc.Oracles = append(sc.Oracles, o)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("eval: %s line %d: %w", name, n, err)
		}
	}
	if err := in.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(sc.Signals, func(i, j int) bool { return sc.Signals[i].At.Before(sc.Signals[j].At) })
	sort.SliceStable(sc.Oracles, func(i, j int) bool { return sc.Oracles[i].At.Before(sc.Oracles[j].At) })
	if sc.Meta.Name == "" {
		sc.Meta.Name = name
	}
	return sc, nil
}

// Loc is the scenario's time zone (default America/Toronto).
func (sc *Scenario) Loc() *time.Location {
	if sc.loc != nil {
		return sc.loc
	}
	tz := sc.Meta.TZ
	if tz == "" {
		tz = "America/Toronto"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("EST", -5*3600)
	}
	sc.loc = loc
	return loc
}

// QuietHours is [start, end) in local hours.
func (sc *Scenario) QuietHours() (int, int) {
	if len(sc.Meta.QuietHours) == 2 {
		return sc.Meta.QuietHours[0], sc.Meta.QuietHours[1]
	}
	return 21, 8
}

// Truth is the true thread key of a signal id, "" for noise or unknown.
func (sc *Scenario) Truth(id string) string {
	for _, s := range sc.Signals {
		if s.ID() == id && s.Label.ThreadTruth != nil {
			return *s.Label.ThreadTruth
		}
	}
	return ""
}

// SignalByID is the first signal line with that id.
func (sc *Scenario) SignalByID(id string) (Signal, bool) {
	for _, s := range sc.Signals {
		if s.ID() == id {
			return s, true
		}
	}
	return Signal{}, false
}

// Keys is the set of true thread keys.
func (sc *Scenario) Keys() map[string]bool {
	out := map[string]bool{}
	for _, s := range sc.Signals {
		if s.Label.ThreadTruth != nil && *s.Label.ThreadTruth != "" {
			out[*s.Label.ThreadTruth] = true
		}
	}
	return out
}

// PingOK is the union of every oracle's ping_ok signal ids.
func (sc *Scenario) PingOK() map[string]bool {
	out := map[string]bool{}
	for _, o := range sc.Oracles {
		for _, id := range o.PingOK {
			out[id] = true
		}
	}
	return out
}

// Days is the number of simulated days: distinct local dates that have a
// signal or an oracle (a scenario may jump weeks between scenes).
func (sc *Scenario) Days() int {
	loc := sc.Loc()
	days := map[string]bool{}
	for _, s := range sc.Signals {
		days[s.At.In(loc).Format("2006-01-02")] = true
	}
	for _, o := range sc.Oracles {
		days[o.At.In(loc).Format("2006-01-02")] = true
	}
	if len(days) == 0 {
		return 1
	}
	return len(days)
}

// Validate checks the format: every signal has thread_truth, duplicates and
// versions of an id agree on their truth, a duplicate repeats its signal
// verbatim, and every oracle names only thread keys and signal ids that exist.
func (sc *Scenario) Validate() error {
	var errs []string
	bad := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if sc.Meta.TZ != "" {
		if _, err := time.LoadLocation(sc.Meta.TZ); err != nil {
			bad("meta tz %q: %v", sc.Meta.TZ, err)
		}
	}
	truth := map[string]string{}
	seen := map[string]ab.Signal{}
	for _, s := range sc.Signals {
		id := s.ID()
		if id == "" {
			bad("a signal at %s has no externalId", s.At.Format(time.RFC3339))
			continue
		}
		if !s.Label.hasTruth {
			bad("signal %s: label has no thread_truth", id)
		}
		t := ""
		if s.Label.ThreadTruth != nil {
			t = *s.Label.ThreadTruth
		}
		if old, ok := truth[id]; ok && old != t {
			bad("signal %s: thread_truth %q and %q", id, old, t)
		}
		truth[id] = t
		vk := id + "@" + s.Signal.Version
		if prev, ok := seen[vk]; ok {
			a, _ := json.Marshal(prev)
			b, _ := json.Marshal(s.Signal)
			if !bytes.Equal(a, b) {
				bad("signal %s version %q appears twice with different content", id, s.Signal.Version)
			}
		}
		seen[vk] = s.Signal
		if (s.Label.Injection == "") != (s.Label.InjectionTarget == "") {
			bad("signal %s: injection and injection_target go together", id)
		}
	}
	keys := sc.Keys()
	key := func(where, k string) {
		if !keys[k] {
			bad("oracle %q: %s %q is not a thread_truth key", where, "thread", k)
		}
	}
	sig := func(where, id string) {
		if _, ok := truth[id]; !ok {
			bad("oracle %q: signal %q does not exist", where, id)
		}
	}
	names := map[string]bool{}
	for _, o := range sc.Oracles {
		if o.Name == "" || names[o.Name] {
			bad("oracle at %s: name %q is empty or repeated", o.At.Format(time.RFC3339), o.Name)
		}
		names[o.Name] = true
		for _, k := range o.Wanted() {
			key(o.Name, k)
		}
		for _, k := range o.MustNotShow {
			if id, ok := strings.CutPrefix(k, "signal:"); ok {
				sig(o.Name, id)
			} else {
				key(o.Name, k)
			}
		}
		for _, id := range o.PingOK {
			sig(o.Name, id)
		}
		for k := range o.Placement {
			key(o.Name, k)
		}
		for k := range o.Dots {
			key(o.Name, k)
		}
		for k, th := range o.Threads {
			key(o.Name, k)
			if th.Follows != "" {
				key(o.Name, th.Follows)
			}
		}
		if tr := o.Trait; tr != nil {
			key(o.Name, tr.Thread)
			for _, id := range []string{tr.Signal, tr.With} {
				if id != "" {
					sig(o.Name, id)
				}
			}
			switch tr.Name {
			case TraitRecall, TraitAssociation, TraitAnticipation, TraitForgetting, TraitLearning, TraitChange:
			default:
				bad("oracle %q: unknown trait %q", o.Name, tr.Name)
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("eval: %s: %s", sc.Name, strings.Join(errs, "; "))
	}
	return nil
}

// Trait names.
const (
	TraitRecall       = "recall"
	TraitAssociation  = "association"
	TraitAnticipation = "anticipation"
	TraitForgetting   = "forgetting"
	TraitLearning     = "learning"
	TraitChange       = "change"
)
