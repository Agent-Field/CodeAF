package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

func TestOrgPolicyRevisionReadDoesNotHoldCacheLock(t *testing.T) {
	st := open(t)
	if _, err := st.SavePolicy(acl.DefaultPolicy(), 0); err != nil {
		t.Fatal(err)
	}
	queries := 0
	st.policy.revision = func(q policyReader) (int, error) {
		queries++
		if !st.policy.TryLock() {
			t.Error("revision query holds the policy cache lock")
		} else {
			st.policy.Unlock()
		}
		return policyRevision(q)
	}
	before := st.policy.reloads.Load()
	for range 20 {
		p, err := st.OrgPolicy()
		if err != nil || p.Rev != 1 {
			t.Fatalf("policy: rev %d, %v", p.Rev, err)
		}
	}
	if queries != 20 {
		t.Fatalf("revision queries = %d, want 20", queries)
	}
	if got := st.policy.reloads.Load() - before; got != 0 {
		t.Fatalf("unchanged revision reloads = %d, want 0", got)
	}
}

func TestOrgPolicyReadersCanQueryConcurrently(t *testing.T) {
	for _, cold := range []bool{false, true} {
		t.Run(map[bool]string{false: "warm", true: "cold"}[cold], func(t *testing.T) {
			st := open(t)
			if _, err := st.SavePolicy(acl.DefaultPolicy(), 0); err != nil {
				t.Fatal(err)
			}
			if cold {
				st.policy.loaded = false
			}
			const readers = 8
			entered := make(chan bool, readers)
			release := make(chan struct{})
			st.policy.revision = func(q policyReader) (int, error) {
				unlocked := st.policy.TryRLock()
				if unlocked {
					st.policy.RUnlock()
				}
				entered <- unlocked
				// With the old exclusive query lock, report the failure and let the next
				// reader enter instead of deadlocking the test's rendezvous.
				if unlocked {
					<-release
				}
				return policyRevision(q)
			}
			results := make(chan error, readers)
			before := st.policy.reloads.Load()
			for range readers {
				go func() { _, err := st.OrgPolicy(); results <- err }()
			}
			concurrent := 0
			for range readers {
				if <-entered {
					concurrent++
				}
			}
			close(release)
			for range readers {
				if err := <-results; err != nil {
					t.Fatal(err)
				}
			}
			if concurrent != readers {
				t.Fatalf("%d of %d revision readers reached the rendezvous without a cache lock", concurrent, readers)
			}
			want := int64(0)
			if cold {
				want = 1
			}
			if got := st.policy.reloads.Load() - before; got != want {
				t.Fatalf("concurrent revision reloads = %d, want %d", got, want)
			}
		})
	}
}
