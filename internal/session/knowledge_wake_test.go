package session

import (
	"encoding/json"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/knowledge"
)

func waitForKnowledgePending(t *testing.T, vault *knowledge.Vault, want int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		snapshot, err := vault.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Pending == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("wanted %d pending sources within %s, got %+v", want, within, snapshot)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestKnowledgeCaptureFollowsTheChatsOwnWrites(t *testing.T) {
	agent := consentChat(t, t.TempDir())
	vault := agent.Knowledge()
	if err := vault.StartBuild(); err != nil {
		t.Fatal(err)
	}
	collect(t, mustSubmit(t, agent, "Explain how the queue keeps work durable"))
	waitForKnowledgePending(t, vault, 2, time.Second)
}

// fastKnowledgeClock is the capture watch at a fifth of the product's
// intervals, set on one agent's config; the ratios the idle tests assert hold.
var fastKnowledgeClock = knowledgeClock{safety: knowledgeSafetyTick / 5, catchUp: knowledgeCatchUp / 5}

// fastConsentChat is [consentChat] whose capture watch runs on [fastKnowledgeClock].
func fastConsentChat(t *testing.T, profile string) *Agent {
	t.Helper()
	return consentChatWith(t, profile, func(c *Config) { c.knowledgeClock = fastKnowledgeClock })
}

func TestAnIdleChatsCaptureRunsOnlyTheSafetyTick(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		name := "capture off"
		if enabled {
			name = "capture on"
		}
		t.Run(name, func(t *testing.T) {
			agent := fastConsentChat(t, t.TempDir())
			path := agent.file.journalName()
			var scans atomic.Int64
			hook := func(scanned string) {
				if scanned == path {
					scans.Add(1)
				}
			}
			previous := knowledgeScanHook.Swap(&hook)
			t.Cleanup(func() { knowledgeScanHook.Store(previous) })
			if enabled {
				if err := agent.Knowledge().StartBuild(); err != nil {
					t.Fatal(err)
				}
			}
			collect(t, mustSubmit(t, agent, "Explain how the queue keeps work durable"))
			if enabled {
				waitForKnowledgePending(t, agent.Knowledge(), 2, 2*time.Second)
			}
			// Let the completed turn's catch-up finish before measuring idle scans:
			// two trailing looks and a second of room for a loaded machine.
			settle := 2*fastKnowledgeClock.catchUp + time.Second
			time.Sleep(settle)
			scans.Store(0)
			// A window of one safety tick and a fifth: at most two ticks land in it.
			window := fastKnowledgeClock.safety * 6 / 5
			time.Sleep(window)
			count := scans.Load()
			t.Logf("idle chat (%s): %d scans in %s", name, count, window)
			if count > 2 {
				t.Fatalf("idle chat scanned %d times; want <= 2", count)
			}
		})
	}
}

func TestKnowledgeCapturesAnotherWritersLinesWithinTheSafetyTick(t *testing.T) {
	agent := consentChat(t, t.TempDir())
	vault := agent.Knowledge()
	if err := vault.StartBuild(); err != nil {
		t.Fatal(err)
	}
	collect(t, mustSubmit(t, agent, "Explain how the queue keeps work durable"))
	waitForKnowledgePending(t, vault, 2, 2*time.Second)
	// No turn or catch-up wake should be left to discover the external append.
	time.Sleep(2200 * time.Millisecond)
	file, err := os.OpenFile(agent.file.journalName(), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = json.NewEncoder(file).Encode(map[string]any{
		"type": "message", "role": "user", "content": "Another writer keeps this source durable.",
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano),
	})
	closeErr := file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	waitForKnowledgePending(t, vault, 3, knowledgeSafetyTick+2*time.Second)
}

// AN IDLE CHAT WHOSE JOURNAL HAS NOT MOVED IS NOT READ AGAIN (live e2e round 9,
// idle CPU): every open chat's safety tick opened its journal and asked for
// consent every five seconds to find nothing new, with dozens of chats open on
// a desk. A look whose last read reached the end of a journal that has not
// changed since finds nothing whatever consent says, so it reads nothing.
func TestAnIdleChatsSafetyTickDoesNotReadAJournalThatHasNotMoved(t *testing.T) {
	agent := fastConsentChat(t, t.TempDir())
	path := agent.file.journalName()
	var reads atomic.Int64
	hook := func(read string) {
		if read == path {
			reads.Add(1)
		}
	}
	previous := knowledgeReadHook.Swap(&hook)
	t.Cleanup(func() { knowledgeReadHook.Store(previous) })
	if err := agent.Knowledge().StartBuild(); err != nil {
		t.Fatal(err)
	}
	collect(t, mustSubmit(t, agent, "Explain how the queue keeps work durable"))
	waitForKnowledgePending(t, agent.Knowledge(), 2, 2*time.Second)
	// Let the completed turn's catch-up finish before measuring idle reads.
	time.Sleep(2*fastKnowledgeClock.catchUp + time.Second)
	reads.Store(0)
	time.Sleep(fastKnowledgeClock.safety + time.Second)
	if count := reads.Load(); count != 0 {
		t.Fatalf("an idle chat read its unchanged journal %d times in a safety tick; want none", count)
	}
}
