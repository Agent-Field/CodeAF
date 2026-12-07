package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// stepConversationsDir is where a factory keeps the step conversations its
// workers sent, under the store's root: <dir>/<job>/<hex step>/<round>.json.
// The step's name is hex-encoded so no name can reach outside its job's
// folder, and each round is its own document so a job's read never decodes
// them.
const stepConversationsDir = "step-conversations"

func (st *Store) stepConversationDir(job int, step string) string {
	return filepath.Join(st.root, stepConversationsDir, strconv.Itoa(job), hex.EncodeToString([]byte(step)))
}

// PutStepConversation keeps one finished round of one step's conversation for
// job, replacing what was kept for that round: a worker that sends a round
// again after an unanswered report sends the same round. It is bounded
// ([factory.BoundStepConversation]) and refused when it names no step or
// round ([factory.ValidStepConversation]).
func (st *Store) PutStepConversation(job int, c factory.StepConversation) error {
	if err := checkID(job); err != nil {
		return err
	}
	c = factory.BoundStepConversation(c)
	if !factory.ValidStepConversation(c) {
		return errors.New("factory store: a step conversation names a step and a round of known lines")
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	dir := st.stepConversationDir(job, c.Step)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, strconv.Itoa(c.Round)+".json"), data)
}

// StepConversation is the kept conversation of job's step in round, or found
// false when none was kept.
func (st *Store) StepConversation(job int, step string, round int) (c factory.StepConversation, found bool, err error) {
	if err := checkID(job); err != nil {
		return c, false, err
	}
	if round < 1 {
		return c, false, nil
	}
	data, err := os.ReadFile(filepath.Join(st.stepConversationDir(job, step), strconv.Itoa(round)+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, false, fmt.Errorf("factory store: job %d step conversation: %w", job, err)
	}
	return c, true, nil
}

// StepConversationRounds is the rounds of job's step that have a kept
// conversation, oldest first.
func (st *Store) StepConversationRounds(job int, step string) ([]int, error) {
	if err := checkID(job); err != nil {
		return nil, err
	}
	names, err := os.ReadDir(st.stepConversationDir(job, step))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rounds []int
	for _, n := range names {
		base, ok := strings.CutSuffix(n.Name(), ".json")
		if !ok || n.IsDir() {
			continue
		}
		if r, err := strconv.Atoi(base); err == nil && r >= 1 {
			rounds = append(rounds, r)
		}
	}
	slices.Sort(rounds)
	return rounds, nil
}

// DeleteStepConversations deletes every step conversation kept for job. A
// dropped job keeps none of its conversations, the steps' included.
func (st *Store) DeleteStepConversations(job int) error {
	if err := checkID(job); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(st.root, stepConversationsDir, strconv.Itoa(job)))
}
