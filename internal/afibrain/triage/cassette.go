package triage

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
)

// ErrCassetteMiss is a replayed request the cassette never recorded.
var ErrCassetteMiss = errors.New("afibrain: triage cassette has no answer for this request")

// cassetteLine is one recorded call in the JSONL file. It holds the answer
// and its usage, never the prompt.
type cassetteLine struct {
	Key     string  `json:"key,omitempty"`
	UserSHA string  `json:"user_sha"`
	Raw     string  `json:"raw"`
	Model   string  `json:"model"`
	In      int     `json:"in"`
	Out     int     `json:"out"`
	CostUSD float64 `json:"cost_usd"`
}

// Cassette is a Completer for CI and replay. Loaded, it answers from a
// recorded JSONL file, by the exact user content first and then by the
// request key (the signal id), so a reworded prompt still replays; each
// answer reports the model and cost its line recorded ("recorded" when the
// line names no model), and the replay itself is priced as Recorded.
// Recording, it wraps a real Completer, prices calls at its rates, and
// appends each answer to the file.
type Cassette struct {
	mu     sync.Mutex
	byUser map[string]cassetteLine
	byKey  map[string]cassetteLine
	real   Completer
	file   *os.File
}

// LoadCassette opens a recorded cassette for replay.
func LoadCassette(path string) (*Cassette, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c := &Cassette{byUser: map[string]cassetteLine{}, byKey: map[string]cassetteLine{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var line cassetteLine
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			return nil, fmt.Errorf("afibrain: cassette line %d: %w", n, err)
		}
		c.remember(line)
	}
	return c, sc.Err()
}

// RecordCassette wraps a real Completer and writes every answer to path.
func RecordCassette(path string, real Completer) (*Cassette, error) {
	if real == nil {
		return nil, errors.New("afibrain: recording needs a completer")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Cassette{byUser: map[string]cassetteLine{}, byKey: map[string]cassetteLine{}, real: real, file: f}, nil
}

// Close flushes a recording cassette.
func (c *Cassette) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == nil {
		return nil
	}
	err := c.file.Close()
	c.file = nil
	return err
}

func (c *Cassette) remember(line cassetteLine) {
	c.byUser[line.UserSHA] = line
	if line.Key != "" {
		if _, seen := c.byKey[line.Key]; !seen {
			c.byKey[line.Key] = line // the first answer for a signal, not its retry
		}
	}
}

func userSHA(user string) string {
	h := sha256.Sum256([]byte(user))
	return hex.EncodeToString(h[:])
}

// Rates is the recording's price (nothing) on replay, else the real
// completer's.
func (c *Cassette) Rates(ctx context.Context) (Rates, error) {
	if c.real == nil {
		return Recorded(), nil
	}
	return c.real.Rates(ctx)
}

// Complete replays a recorded answer, or records a real one.
func (c *Cassette) Complete(ctx context.Context, req StructuredRequest) ([]byte, Usage, error) {
	sum := userSHA(req.User)
	if c.real == nil {
		c.mu.Lock()
		line, ok := c.byUser[sum]
		if !ok && req.Key != "" {
			line, ok = c.byKey[req.Key]
		}
		c.mu.Unlock()
		if !ok {
			return nil, Usage{}, ErrCassetteMiss
		}
		model := line.Model
		if model == "" {
			model = RecordedModel
		}
		return []byte(line.Raw), Usage{Model: model, InTokens: line.In, OutTokens: line.Out, CostUSD: line.CostUSD}, nil
	}
	raw, u, err := c.real.Complete(ctx, req)
	if err != nil {
		return raw, u, err
	}
	line := cassetteLine{Key: req.Key, UserSHA: sum, Raw: string(raw), Model: u.Model, In: u.InTokens, Out: u.OutTokens, CostUSD: u.CostUSD}
	data, err := json.Marshal(line)
	if err != nil {
		return raw, u, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remember(line)
	if c.file == nil {
		return raw, u, errors.New("afibrain: cassette is closed")
	}
	if _, err := c.file.Write(append(data, '\n')); err != nil {
		return raw, u, err
	}
	return raw, u, nil
}
