//go:build e2e

package session

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/automation"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const liveMorningBriefModel = "deepseek/deepseek-v4.1-flash"

// TestMain isolates profile credentials before running tests.
var liveMorningBriefKey = func() string {
	if os.Getenv("CODEAF_LIVE_FACTORY") != "1" {
		return ""
	}
	profile := config.ProfileDir()
	if strings.TrimSpace(profile) == "" {
		profile = home.InheritedDir()
	}
	return strings.TrimSpace(config.APIKeyAt(profile))
}()

type morningBriefLiveAttempts struct{ count atomic.Int32 }

func (r *morningBriefLiveAttempts) BeforeAttempt(_ context.Context, info provider.ActualAttemptInfo) (provider.ActualAttemptToken, error) {
	if info.SelectedModel != liveMorningBriefModel || r.count.Add(1) != 1 {
		return nil, fmt.Errorf("unexpected model or additional Morning brief send")
	}
	return morningBriefLiveToken{}, nil
}

type morningBriefLiveToken struct{}

func (morningBriefLiveToken) EndTransport(provider.TransportEnd)             {}
func (morningBriefLiveToken) ObserveFinancial(provider.FinancialObservation) {}

func TestLiveRatifiedMorningBriefUsesRecordedProjectFactsUnderAsk(t *testing.T) {
	if os.Getenv("CODEAF_LIVE_FACTORY") != "1" {
		t.Skip("opt in to the bounded OpenRouter check")
	}
	if liveMorningBriefKey == "" {
		t.Fatal("no configured OpenRouter credential")
	}
	path := briefDeskFixture(t)
	zone, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	store := automationStoreFor(t)
	if _, err := automation.SaveBriefTimeZone(store.Root(), "https://example.test", "member", automation.BriefZonePreference{Zone: zone.String(), Rev: 1}); err != nil {
		t.Fatal(err)
	}
	item, err := store.Create(automation.Automation{
		Title: "Morning brief", Workstream: "the-project", Workspace: t.TempDir(),
		CreatedBy: automation.PersonCreator(), AnswersIn: automation.ScopeNotHere,
		Status: automation.StatusProposed, Trust: automation.TrustAsksFirst, Schedule: automation.Schedule{Every: "1d"},
		Action: automation.Action{Do: automation.MorningBriefStarter},
		Limits: automation.Limits{USD: .05},
	})
	if err != nil {
		t.Fatal(err)
	}
	item, err = store.Ratify(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	runner := NewAutomationRunner(func(workspace string) (Config, error) {
		return Config{Workspace: workspace, ProfileDir: t.TempDir(), ApprovalPosture: "ask",
			Model: liveMorningBriefModel, APIKey: liveMorningBriefKey, BaseURL: config.DefaultBaseURL,
			ContextWindow: 1_048_576}, nil
	}, store.Root())
	attempts := &morningBriefLiveAttempts{}
	ctx, err := provider.WithActualAttemptObserver(t.Context(), attempts)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := store.QueueAsking(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Answer(queued.ID, automation.ReplyGo); err != nil {
		t.Fatal(err)
	}
	presence := automation.NewPresence(store.Root())
	release, err := presence.Hold("live Morning brief")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	clockTime := time.Now()
	day := clockTime.In(zone).AddDate(0, 0, -1)
	doneAt := time.Date(day.Year(), day.Month(), day.Day(), 6, 22, 0, 0, zone)
	seedMorningBriefTask(t, path, "the-project", "0123456789abcdef", "cobalt release", doneAt)
	seedMorningBriefTask(t, path, "another-project", "1123456789abcdef", "indigo rollout")
	clock := &automation.Clock{Store: store, Runner: runner, Presence: presence, Now: func() time.Time { return clockTime }}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	done := make(chan error, 1)
	go func() { done <- clock.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	var result automation.Run
	for result.Phase != automation.PhaseOver {
		if ctx.Err() != nil {
			t.Fatal("the approved brief did not settle")
		}
		time.Sleep(50 * time.Millisecond)
		result, err = store.Run(queued.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if result.ConversationID != automation.RunConversationID(queued.ID) || result.Transcript == "" {
		t.Fatal("the finished brief has no saved conversation receipt")
	}
	transcript := (Place{Dir: result.Transcript}).Transcript()
	if row, ok := ReadRows([]string{transcript})[transcript]; !ok || row.ID != result.ConversationID {
		t.Fatal("the saved conversation is not an openable journal")
	}
	brief := strings.ToLower(result.Detail)
	if result.Outcome != automation.OutcomeDone || !strings.Contains(brief, "cobalt") || strings.Contains(brief, "indigo") ||
		!strings.Contains(brief, "6:22") || !strings.Contains(brief, "yesterday") || strings.Contains(brief, "utc") ||
		attempts.count.Load() != 1 || result.USD <= 0 || result.USD > item.Limits.USD {
		t.Fatalf("Morning brief outcome=%s, scoped facts=%t, sends=%d, USD=%g", result.Outcome,
			strings.Contains(brief, "cobalt") && !strings.Contains(brief, "indigo"), attempts.count.Load(), result.USD)
	}
	t.Logf("one call with %s, recorded %.8f USD and yesterday at 6:22 AM in the brief", liveMorningBriefModel, result.USD)
}
