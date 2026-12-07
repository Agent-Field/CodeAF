package store

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestIdentityLinkIndexesUpgradeExistingLookups(t *testing.T) {
	st := open(t)
	old, err := sql.Open("sqlite", filepath.Join(st.Root(), WorkstreamsDB))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(identityLinkTableSchema); err != nil {
		t.Fatal(err)
	}
	const stamp = "2026-11-01T12:00:00Z"
	const future = "2026-11-01T12:30:00Z"
	now := time.Date(2026, time.November, 1, 12, 10, 0, 0, time.UTC)
	tx, err := old.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`WITH RECURSIVE history(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM history WHERE i<400)
		INSERT INTO identity_links(id,handle,provider,account,state,created_at,expires_at)
		SELECT 'history-'||i,'person-'||i,'slack','T:U'||i,'revoked','2025-11-01T00:00:00Z','2025-11-01T00:30:00Z' FROM history`); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, handle, provider, account, state, expires string
	}{
		// Distinct provider/account pairs may have the same projected key in an
		// old database. Store this pair first to distinguish rowid order from
		// provider or account sort order.
		{"alias", "raj", "slack:T", "U", "linked", ""},
		{"b", "priya", "slack", "T:U", "linked", ""},
		{"a", "priya", "slack", "", "pending", future},
		{"expired", "priya", "slack", "", "pending", stamp},
		{"without-account", "empty", "slack", "", "linked", ""},
	} {
		if _, err := tx.Exec(`INSERT INTO identity_links(id,handle,provider,account,state,created_at,expires_at,code_hash)
			VALUES(?,?,?,?,?,?,?,?)`, row.id, row.handle, row.provider, row.account, row.state, stamp, row.expires, "hash-"+row.id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	queries := []struct {
		name, sql, index string
		args             []any
	}{
		{"list", identityLinkListSQL, "identity_links_handle_created", []any{"priya"}},
		{"linked by handle", identityLinkLinkedForHandleSQL, "identity_links_handle_created", []any{"priya", "slack", "linked"}},
		{"pending code", identityLinkPendingCodeSQL, "identity_links_code_provider_state", []any{"slack", "hash-a", "pending"}},
		{"prove account", identityLinkProveAccountSQL, "identity_links_account_provider_state", []any{"slack", "T:U", "linked", "raj"}},
		{"confirm account", identityLinkConfirmAccountSQL, "identity_links_account_provider_state", []any{"slack", "T:U", "linked", "a"}},
		{"linked accounts", identityLinkedAccountsSQL, "identity_links_state_with_account", []any{"linked"}},
		{"confirm by id", identityLinkByIDSQL, "", []any{"a", "priya"}},
	}
	for _, q := range queries {
		plan := explainQueryPlan(t, old, q.sql, q.args...)
		t.Logf("before %s: %s", q.name, plan)
		if q.index != "" && !strings.Contains(plan, "SCAN identity_links") ||
			q.index == "" && !strings.Contains(plan, "SEARCH identity_links USING INDEX sqlite_autoindex_identity_links_1") {
			t.Errorf("unexpected old plan for %s: %s", q.name, plan)
		}
	}
	before := snapshotIdentityLinks(t, old)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := st.wsDB(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range queries {
		plan := explainQueryPlan(t, db, q.sql, q.args...)
		t.Logf("after %s: %s", q.name, plan)
		wantIndex := q.index
		if wantIndex == "" {
			wantIndex = "sqlite_autoindex_identity_links_1"
		}
		if !strings.Contains(plan, "SEARCH identity_links") || !strings.Contains(plan, wantIndex) || strings.Contains(plan, "SCAN identity_links") {
			t.Errorf("new plan for %s = %q, want a search using %s", q.name, plan, wantIndex)
		}
	}
	if after := snapshotIdentityLinks(t, db); after != before {
		t.Fatal("opening the old database changed its saved links")
	}
	links, err := st.IdentityLinks("priya", now)
	if err != nil || len(links) != 2 || links[0].ID != "a" || links[0].State != "pending" || links[1].ID != "b" || links[1].State != "linked" {
		t.Fatalf("old visible links = %+v, %v", links, err)
	}
	if got, err := st.IdentityLinkedAccounts(); err != nil || !maps.Equal(got, map[string]string{"slack:T:U": "priya"}) {
		t.Fatalf("old linked accounts = %v, %v", got, err)
	}
	if _, err := st.StartIdentityLink("priya", "slack", now); !errors.Is(err, ErrIdentityLinkExists) {
		t.Fatalf("a second link on the same provider returned %v", err)
	}
}

func snapshotIdentityLinks(t *testing.T, db *sql.DB) string {
	t.Helper()
	var snapshot string
	err := db.QueryRow(`SELECT json_group_array(json_array(id,handle,provider,account,code_hash,state,created_at,expires_at,proven_at,linked_at))
		FROM (SELECT * FROM identity_links ORDER BY id)`).Scan(&snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestIdentityLinkLookupsKeepExpiryAndConcurrentConfirmation(t *testing.T) {
	st := open(t)
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	start := func(handle string) factory.IdentityLinkStarted {
		link, err := st.StartIdentityLink(handle, "slack", now)
		if err != nil || link.Code == "" || link.Link.State != "pending" {
			t.Fatalf("starting %s = %+v, %v", handle, link, err)
		}
		return link
	}
	expired := start("expired")
	after := now.Add(factory.IdentityLinkTTL)
	if proved, err := st.ProveIdentityLink("slack", "T:Expired", expired.Code, after); err != nil || proved {
		t.Fatalf("expired receipt proved: %v, %v", proved, err)
	}
	if _, err := st.ConfirmIdentityLink("expired", expired.Link.ID, after); !errors.Is(err, ErrIdentityLinkExpired) {
		t.Fatalf("expired confirmation = %v", err)
	}
	if links, err := st.IdentityLinks("expired", after); err != nil || len(links) != 0 {
		t.Fatalf("expired links = %+v, %v", links, err)
	}

	const provider, account = "slack", "T:Shared"
	a, b := start("priya"), start("raj")
	if _, err := st.ConfirmIdentityLink("priya", a.Link.ID, now); !errors.Is(err, ErrIdentityLinkUnproven) {
		t.Fatalf("unproven confirmation = %v", err)
	}
	for _, link := range []factory.IdentityLinkStarted{a, b} {
		if proved, err := st.ProveIdentityLink(provider, account, link.Code, now); err != nil || !proved {
			t.Fatalf("could not prove %s: %v, %v", link.Link.Handle, proved, err)
		}
		if proved, err := st.ProveIdentityLink(provider, account, link.Code, now); err != nil || proved {
			t.Fatalf("repeated proof of %s = %v, %v", link.Link.Handle, proved, err)
		}
		if links, err := st.IdentityLinks(link.Link.Handle, now); err != nil || len(links) != 1 || links[0].State != "proven" {
			t.Fatalf("proved links = %+v, %v", links, err)
		}
	}
	if _, err := st.ConfirmIdentityLink("unknown", a.Link.ID, now); !errors.Is(err, ErrIdentityLinkMissing) {
		t.Fatalf("wrong owner confirmation = %v", err)
	}
	type confirmation struct {
		link factory.IdentityLink
		err  error
	}
	results := make([]confirmation, 2)
	var confirm sync.WaitGroup
	for i, request := range []factory.IdentityLinkStarted{a, b} {
		confirm.Go(func() {
			results[i].link, results[i].err = st.ConfirmIdentityLink(request.Link.Handle, request.Link.ID, now)
		})
	}
	confirm.Wait()
	winner := slices.IndexFunc(results, func(r confirmation) bool { return r.err == nil })
	if winner < 0 || !errors.Is(results[1-winner].err, ErrIdentityAccountTaken) || results[winner].link.State != "linked" {
		t.Fatalf("confirmations = %s", fmt.Sprint(results))
	}
	linked := results[winner].link
	if got, err := st.IdentityLinkedAccounts(); err != nil || !maps.Equal(got, map[string]string{provider + ":" + account: linked.Handle}) {
		t.Fatalf("linked accounts = %v, %v", got, err)
	}
	if err := st.RevokeIdentityLink(linked.Handle, linked.ID); err != nil {
		t.Fatal(err)
	}
	if accounts, err := st.IdentityLinkedAccounts(); err != nil || len(accounts) != 0 {
		t.Fatalf("revoked account is still linked: %v, %v", accounts, err)
	}
	if links, err := st.IdentityLinks(linked.Handle, now); err != nil || len(links) != 0 {
		t.Fatalf("revoked account is still listed: %+v, %v", links, err)
	}
}
