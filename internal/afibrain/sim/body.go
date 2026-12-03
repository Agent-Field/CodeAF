package sim

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrNoBodyModel refuses realistic prose (Options.Bodies) with no
// Options.BodyModel: the model that writes it comes from the caller, never
// from the build.
var ErrNoBodyModel = errors.New("sim: realistic prose needs the model that writes it (Options.BodyModel)")

// BodyRequest is the structured event a BodyWriter turns into prose. The
// template is the deterministic default; Facts are the values the prose must
// keep, verbatim, so the recorded triage still matches the mail.
type BodyRequest struct {
	Hash        string            `json:"hash"`
	Event       string            `json:"event"`
	Kind        string            `json:"kind"`
	Source      string            `json:"source"`
	Subject     string            `json:"subject"`
	Body        string            `json:"body"`
	FromName    string            `json:"from_name"`
	Facts       map[string]string `json:"facts"`
	Keep        []string          `json:"keep"`
	Model       string            `json:"model"`
	Seed        int64             `json:"seed"`
	Temperature float64           `json:"temperature"`
}

// Body is what a writer returns.
type Body struct {
	Subject  string `json:"subject"`
	Body     string `json:"body"`
	FromName string `json:"from_name"`
}

// BodyWriter fills a signal's prose from its structured event.
type BodyWriter interface {
	Write(ctx context.Context, req BodyRequest) (Body, error)
}

// TemplateWriter returns the template unchanged (the default).
type TemplateWriter struct{}

func (TemplateWriter) Write(_ context.Context, r BodyRequest) (Body, error) {
	return Body{Subject: r.Subject, Body: r.Body, FromName: r.FromName}, nil
}

// FakeWriter is a deterministic stand-in for the model: it wraps the
// template in a greeting and a sign-off. Calls counts its calls.
type FakeWriter struct{ Calls int }

func (f *FakeWriter) Write(_ context.Context, r BodyRequest) (Body, error) {
	f.Calls++
	return Body{Subject: r.Subject, Body: "Hi,\n\n" + r.Body + "\n\nThanks,\n" + r.FromName, FromName: r.FromName}, nil
}

// CachedWriter caches bodies on disk by event hash, so reruns are free and
// identical.
type CachedWriter struct {
	Dir   string
	Inner BodyWriter
}

func (c CachedWriter) Write(ctx context.Context, r BodyRequest) (Body, error) {
	path := filepath.Join(c.Dir, r.Hash+".json")
	if b, err := os.ReadFile(path); err == nil {
		var out Body
		if err := json.Unmarshal(b, &out); err == nil {
			return out, nil
		}
	}
	out, err := c.Inner.Write(ctx, r)
	if err != nil {
		return out, err
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return out, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	return out, os.WriteFile(path, b, 0o644)
}

// labelWords may never appear in prose: a body must not leak its own labels.
var labelWords = []string{"needs_you", "thread_truth", "ask_needed", "rules_drop", "no_topic", "supersedes", "time_critical",
	"ping_ok", "wrong_triage", "injection_target", "kind_family", "must_not_show", "oracle"}

// LintBody refuses prose that leaks a label word or drops a fact it must keep.
func LintBody(b Body, keep []string) error {
	text := strings.ToLower(b.Subject + "\n" + b.Body + "\n" + b.FromName)
	for _, w := range labelWords {
		if strings.Contains(text, w) {
			return fmt.Errorf("sim: body leaks label word %q", w)
		}
	}
	for _, k := range keep {
		if k != "" && !strings.Contains(text, strings.ToLower(k)) {
			return fmt.Errorf("sim: body drops fact %q", k)
		}
	}
	if _, bad := ContainsBanned([]byte(text)); bad {
		return errors.New("sim: body names a banned real name")
	}
	return nil
}

// fillBodies runs the writer over every thread signal on model. A body that
// fails the lint keeps its template. The model only ever writes subject,
// body and from-name; labels and oracles never come from a model.
func fillBodies(g *gen, w BodyWriter, model string) error {
	ctx := context.Background()
	for _, l := range g.sigs {
		if l.Truth == nil {
			continue
		}
		req := bodyRequest(l, g.o.Seed, model)
		out, err := w.Write(ctx, req)
		if err != nil {
			return err
		}
		if LintBody(out, req.Keep) != nil {
			continue
		}
		l.Signal.Subject, l.Signal.Body = out.Subject, out.Body
		if out.FromName != "" && out.FromName != req.FromName && l.From() != "" {
			l.Signal.Actors[0] = fmt.Sprintf("%s <%s>", out.FromName, addrOf(l.Signal.Actors[0]))
		}
	}
	return nil
}

func bodyRequest(l *SignalLine, seed int64, model string) BodyRequest {
	from := l.From()
	if i := strings.LastIndex(from, "<"); i > 0 {
		from = strings.TrimSpace(from[:i])
	}
	r := BodyRequest{Event: l.Truth.Event, Kind: string(l.Truth.Kind), Source: l.Signal.Source, Subject: l.Signal.Subject, Body: l.Signal.Body,
		FromName: from, Facts: map[string]string{}, Model: model, Seed: seed, Temperature: 0}
	for _, s := range l.Truth.Slots {
		r.Facts[s.Name] = s.Value
		r.Keep = append(r.Keep, s.Show)
	}
	sort.Strings(r.Keep)
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	r.Hash = hex.EncodeToString(h[:16])
	return r
}
