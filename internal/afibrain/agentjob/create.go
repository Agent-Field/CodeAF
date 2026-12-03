package agentjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Create makes the agent channel the person said yes to: the collection
// Topic and its real Automation, or neither. The draft is checked again
// here, since it comes back from the desk.
//
// The Automation is active (this call is the person's yes to the draft
// card) and asks first before every run (automation.TrustAsksFirst); its
// per-run limit is the monthly budget split over the runs its schedule makes
// in 30 days.
func (j *Jobs) Create(ctx context.Context, scope ab.Scope, d wire.Draft) (string, string, error) {
	if err := personal(scope); err != nil {
		return "", "", err
	}
	if j.d.Automations == nil {
		return "", "", errors.New("afibrain: automations are off")
	}
	d.Sentence = oneLine(d.Sentence)
	if d.Sentence == "" {
		return "", "", errors.New("afibrain: a channel needs the sentence it was drafted from")
	}
	job, err := j.check(ctx, d.AgentJob)
	if err != nil {
		return "", "", err
	}
	name, err := j.name(ctx, scope, d.Name)
	if err != nil {
		return "", "", j.suggest(ctx, scope, err, job.Summary)
	}
	job.AutomationID = newAutomationID()
	a, err := j.automation(job, name, automation.Automation{
		ID: job.AutomationID, Words: job.Sentence, Workspace: j.d.Workspace,
		CreatedBy: automation.PersonCreator(), AnswersIn: automation.ScopeNotHere,
		Status: automation.StatusActive, Trust: automation.TrustAsksFirst,
	})
	if err != nil {
		return "", "", err
	}
	saved, err := j.d.Automations.Create(a)
	if err != nil {
		return "", "", fmt.Errorf("afibrain: the automation: %w", err)
	}
	ch, err := j.d.Store.CreateTopic(ctx, ab.Topic{
		Scope: scope, Owner: ab.OwnerMe, Kind: ab.KindGeneric, Key: KeyOf(saved.ID), Title: name,
		Class: ab.ClassCollection, Origin: ab.OriginAgent, Status: []ab.Segment{ab.T(job.Summary)},
		Rule: &ab.CollectRule{Notify: ab.NotifyBrief, AutomationID: saved.ID, Agent: &job},
	})
	if err != nil {
		// ALL OR NOTHING: no automation outlives the channel it was for.
		if derr := j.d.Automations.Delete(saved.ID); derr != nil {
			return "", "", errors.Join(err, derr)
		}
		if errors.Is(err, store.ErrChannelNameTaken) {
			return "", "", j.suggest(ctx, scope, &NameError{Name: name, Taken: true}, job.Summary)
		}
		return "", "", err
	}
	return ch.ID, saved.ID, nil
}

// automation fills base with the job: its title, schedule, per-run limit,
// look (watch) and brief. Trust and status stay what base says.
func (j *Jobs) automation(job ab.AgentJob, name string, base automation.Automation) (automation.Automation, error) {
	a := base
	a.Title = "#" + name + ": " + job.Summary
	a.Schedule = j.schedule(job.Schedule)
	if prev := base.Schedule; prev.Every == a.Schedule.Every && prev.Zone == a.Schedule.Zone {
		a.Schedule.Anchor = prev.Anchor
	}
	a.Limits.USD = perRun(a.Schedule, job.BudgetUSD, j.d.Now())
	a.Action = automation.Action{Do: brief(job, name, base.ID)}
	a.Look = nil
	if job.Job == ab.JobWatch {
		args, err := json.Marshal(map[string]any{"channel": KeyOf(base.ID), "sources": job.Sources})
		if err != nil {
			return a, err
		}
		a.Look = &automation.Look{Tool: LookTool, Args: args, Condition: "a new signal from " + listOr(job.Sources, "the connected sources") + " fits: " + job.Summary}
	}
	return a, nil
}

// brief is the work an agent run does, and the report it must give.
func brief(job ab.AgentJob, name, automationID string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Afi agent channel #%s (%s). Job: %s. %s\n", name, KeyOf(automationID), job.Job, job.Summary)
	fmt.Fprintf(&b, "Sources: %s.\n", listOr(job.Sources, "none connected"))
	if len(job.MayAlone) > 0 {
		fmt.Fprintf(&b, "It may do these without asking: %s. Anything else waits for the person.\n", strings.Join(job.MayAlone, ", "))
	} else {
		b.WriteString("It takes no action on anyone's behalf; it only reports.\n")
	}
	b.WriteString("Report done with the detail as JSON shaped like: " + reportShape + ". Set digest to true for one digest of the run.")
	b.WriteString("\nThe person asked: " + quoteData(job.Sentence))
	return b.String()
}

// reportShape is an example of the RunOutput a run reports, from its own type.
var reportShape = func() string {
	b, _ := json.Marshal(RunOutput{Items: []RunItem{{Key: "a stable id", Title: "a short title", Kind: ab.KindGeneric,
		Facts: map[string]string{"status": "one line"}, Summary: "one or two sentences"}}})
	return string(b)
}()

// perRun splits a monthly budget over the runs a schedule makes in the
// longest month, so the runs of any month together stay within it.
func perRun(s automation.Schedule, budget float64, now time.Time) float64 {
	n := 0
	at, end := now, now.Add(31*24*time.Hour)
	for n < 50000 {
		next, err := s.Next(at)
		if err != nil || next.IsZero() || next.After(end) {
			break
		}
		n++
		at = next
	}
	if n < 1 {
		n = 1
	}
	usd := math.Floor(budget/float64(n)*1e6) / 1e6
	if usd < minPerRunUSD {
		usd = minPerRunUSD
	}
	return usd
}
