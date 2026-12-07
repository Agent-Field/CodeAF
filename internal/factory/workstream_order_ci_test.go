package factory

import (
	"testing"
	"time"
)

// AN ORDER RUN BY CI FAILURES names its repository and what one run may
// spend, has no schedule, and runs once per failing commit.
func TestAnOrderRunByCIFailuresRunsOncePerFailingCommit(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	trigger := &OrderTrigger{Kind: OrderTriggerCIFailed, Repo: "acme/api"}
	if _, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Does: "Find why CI failed.", Trigger: trigger}, PersonRef{ID: "maya"}, now); err == nil {
		t.Fatal("a CI order with no per-run budget was made")
	}
	if _, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{When: "every 1h", Does: "x", Trigger: trigger, BudgetPerRunUSD: 1}, PersonRef{ID: "maya"}, now); err == nil {
		t.Fatal("an order with both a schedule and a trigger was made")
	}
	o, err := NewWorkstreamOrder("ws", "or_1", WorkstreamOrderNew{Does: "Find why CI failed.", Trigger: trigger, BudgetPerRunUSD: 1}, PersonRef{ID: "maya"}, now)
	if err != nil || !o.On || o.Next != "" || o.Every != "" || o.When(now) != "when CI fails on acme/api's default branch" {
		t.Fatalf("the CI order = %+v, %v", o, err)
	}
	ran, ok := o.RanOnCI("abc", now)
	if !ok || ran.Runs != 1 || ran.CISeenSHA != "abc" {
		t.Fatalf("first failing commit: %+v %v", ran, ok)
	}
	if _, again := ran.RanOnCI("abc", now); again {
		t.Fatal("one failing commit ran the order twice")
	}
	if off := ran.Switch(false, now); off.Next != "" {
		t.Fatalf("switched off = %+v", off)
	} else if _, ok := off.RanOnCI("def", now); ok {
		t.Fatal("an order switched off ran on CI")
	}
}
