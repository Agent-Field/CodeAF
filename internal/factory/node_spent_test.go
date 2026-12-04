package factory

import "testing"

// What SWE-AF and PR-AF spent on a job through the organization's model door
// is the job's money too: a job's lifetime spend counts it, so its budget stops
// it. Before the door it was counted nowhere, and a $0.56 run read $0.00027.
func TestJobLifetimeSpentCountsNodeSpend(t *testing.T) {
	it := Item{SpentBefore: 0.0001, ChatSpent: 0.00017, NodeSpent: 0.56}
	if got := JobLifetimeSpent(it); got < 0.56027-1e-9 || got > 0.56027+1e-9 {
		t.Fatalf("lifetime = %g, want 0.56027", got)
	}
	ClearJobRun(&it)
	if got := JobLifetimeSpent(it); got < 0.56027-1e-9 || got > 0.56027+1e-9 {
		t.Fatalf("after a cleared run, lifetime = %g: the node spend must be neither lost nor counted twice", got)
	}
}
