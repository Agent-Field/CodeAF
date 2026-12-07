package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math/big"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Identity link refusals, in a person's words.
var (
	ErrIdentityLinkMissing  = errors.New("that account link is not there")
	ErrIdentityLinkExists   = errors.New("you already linked an account there; revoke it before linking another")
	ErrIdentityLinkUnproven = errors.New("post your code from that account first; nothing has arrived from it yet")
	ErrIdentityLinkExpired  = errors.New("that account link expired; start again for a new code")
	ErrIdentityAccountTaken = errors.New("that account is already linked to someone in this organization")
)

const identityLinkTableSchema = `CREATE TABLE IF NOT EXISTS identity_links (
	id TEXT PRIMARY KEY, handle TEXT NOT NULL, provider TEXT NOT NULL,
	account TEXT NOT NULL DEFAULT '', code_hash TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL DEFAULT '',
	proven_at TEXT NOT NULL DEFAULT '', linked_at TEXT NOT NULL DEFAULT ''
)`

// An index on state alone keeps the linked-account rows in their stored order
// within that state, including rows that project to the same map key.
// Code and account lead their indexes so a provider-only prefix does not
// compete with the more selective handle lookup.
const identityLinkIndexes = `
CREATE INDEX IF NOT EXISTS identity_links_handle_created ON identity_links (handle, created_at, id);
CREATE INDEX IF NOT EXISTS identity_links_code_provider_state ON identity_links (code_hash, provider, state);
CREATE INDEX IF NOT EXISTS identity_links_account_provider_state ON identity_links (account, provider, state);
CREATE INDEX IF NOT EXISTS identity_links_state_with_account ON identity_links (state) WHERE account<>'';
`

const identityLinkSchema = identityLinkTableSchema + ";" + identityLinkIndexes

const identityLinkColumns = "id, handle, provider, account, state, created_at, expires_at, proven_at, linked_at"

const (
	identityLinkListSQL            = "SELECT " + identityLinkColumns + " FROM identity_links WHERE handle=? ORDER BY created_at, id"
	identityLinkLinkedForHandleSQL = "SELECT count(*) FROM identity_links WHERE handle=? AND provider=? AND state=?"
	identityLinkPendingCodeSQL     = "SELECT " + identityLinkColumns + " FROM identity_links WHERE provider=? AND code_hash=? AND state=?"
	identityLinkProveAccountSQL    = "SELECT count(*) FROM identity_links WHERE provider=? AND account=? AND state=? AND handle<>?"
	identityLinkByIDSQL            = "SELECT " + identityLinkColumns + " FROM identity_links WHERE id=? AND handle=?"
	identityLinkConfirmAccountSQL  = "SELECT count(*) FROM identity_links WHERE provider=? AND account=? AND state=? AND id<>?"
	identityLinkedAccountsSQL      = "SELECT provider, account, handle FROM identity_links WHERE state=? AND account<>''"
)

func identityLinkTableExists(db *sql.DB) (bool, error) {
	var found int
	err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='identity_links'").Scan(&found)
	return found != 0, err
}

// addIdentityLinkIndexes upgrades an older table on open. A store with no
// links still creates the table only when an identity link is written.
func addIdentityLinkIndexes(db *sql.DB) error {
	found, err := identityLinkTableExists(db)
	if err != nil || !found {
		return err
	}
	_, err = db.Exec(identityLinkIndexes)
	return err
}

// identityCodeHash is how a code is kept: a code is shown once, and a copy of
// the database never lets anyone post someone else's.
func identityCodeHash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func newIdentityCode() (string, error) {
	code := []byte("codeaf-link-")
	max := big.NewInt(int64(len(factory.IdentityLinkCodeAlphabet)))
	for range 10 {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		code = append(code, factory.IdentityLinkCodeAlphabet[n.Int64()])
	}
	return string(code), nil
}

func newIdentityLinkID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "il_" + hex.EncodeToString(b), nil
}

func identityTime(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

func identityTimePtr(text string) *time.Time {
	if text == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return nil
	}
	return &at
}

type identityScanner interface{ Scan(...any) error }

func scanIdentityLink(row identityScanner) (factory.IdentityLink, error) {
	var l factory.IdentityLink
	var created, expires, proven, linked string
	if err := row.Scan(&l.ID, &l.Handle, &l.Provider, &l.Account, &l.State, &created, &expires, &proven, &linked); err != nil {
		return l, err
	}
	l.Proof = factory.IdentityLinkProofPostedCode
	if at := identityTimePtr(created); at != nil {
		l.CreatedAt = *at
	}
	if l.State != factory.IdentityLinkLinked {
		l.ExpiresAt = identityTimePtr(expires)
	}
	l.ProvenAt, l.LinkedAt = identityTimePtr(proven), identityTimePtr(linked)
	return l, nil
}

// expiredIdentityLink says a link not yet confirmed has run out of time.
func expiredIdentityLink(l factory.IdentityLink, now time.Time) bool {
	return l.State != factory.IdentityLinkLinked && l.ExpiresAt != nil && !now.Before(*l.ExpiresAt)
}

// IdentityLinks is handle's links, oldest first. A link that expired before
// it was confirmed is not listed.
func (st *Store) IdentityLinks(handle string, now time.Time) ([]factory.IdentityLink, error) {
	links := []factory.IdentityLink{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return links, err
	}
	if found, err := identityLinkTableExists(db); err != nil || !found {
		return links, err
	}
	rows, err := db.Query(identityLinkListSQL, handle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		l, err := scanIdentityLink(rows)
		if err != nil {
			return nil, err
		}
		if !expiredIdentityLink(l, now) {
			links = append(links, l)
		}
	}
	return links, rows.Err()
}

// StartIdentityLink begins handle's link to an account at provider and
// answers the one-time code to post from it. A link handle started earlier
// and never confirmed there is replaced; a confirmed one must be revoked
// first.
func (st *Store) StartIdentityLink(handle, provider string, now time.Time) (factory.IdentityLinkStarted, error) {
	var out factory.IdentityLinkStarted
	code, err := newIdentityCode()
	if err != nil {
		return out, err
	}
	id, err := newIdentityLinkID()
	if err != nil {
		return out, err
	}
	expires := now.Add(factory.IdentityLinkTTL)
	err = st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(identityLinkSchema); err != nil {
			return err
		}
		var linked int
		if err := tx.QueryRow(identityLinkLinkedForHandleSQL,
			handle, provider, factory.IdentityLinkLinked).Scan(&linked); err != nil {
			return err
		}
		if linked > 0 {
			return ErrIdentityLinkExists
		}
		if _, err := tx.Exec("DELETE FROM identity_links WHERE handle=? AND provider=? AND state<>?",
			handle, provider, factory.IdentityLinkLinked); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO identity_links (id,handle,provider,code_hash,state,created_at,expires_at)
			VALUES (?,?,?,?,?,?,?)`, id, handle, provider, identityCodeHash(code), factory.IdentityLinkPending,
			identityTime(now), identityTime(expires))
		return err
	})
	if err != nil {
		return out, err
	}
	out.Code = code
	out.Link = factory.IdentityLink{ID: id, Handle: handle, Provider: provider, State: factory.IdentityLinkPending,
		Proof: factory.IdentityLinkProofPostedCode, CreatedAt: now.UTC(), ExpiresAt: &expires}
	return out, nil
}

// ProveIdentityLink records that code arrived from account at provider, as
// the provider's own source verified the sender. It answers whether a
// pending link took it. A code proves once; an account already linked to a
// member proves nothing for anyone else.
func (st *Store) ProveIdentityLink(provider, account, code string, now time.Time) (bool, error) {
	if account == "" || !factory.IdentityLinkCode.MatchString(code) {
		return false, nil
	}
	proved := false
	err := st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(identityLinkSchema); err != nil {
			return err
		}
		row := tx.QueryRow(identityLinkPendingCodeSQL,
			provider, identityCodeHash(code), factory.IdentityLinkPending)
		l, err := scanIdentityLink(row)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if expiredIdentityLink(l, now) {
			return nil
		}
		var taken int
		if err := tx.QueryRow(identityLinkProveAccountSQL,
			provider, account, factory.IdentityLinkLinked, l.Handle).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return nil
		}
		_, err = tx.Exec("UPDATE identity_links SET account=?, code_hash='', state=?, proven_at=? WHERE id=?",
			account, factory.IdentityLinkProven, identityTime(now), l.ID)
		proved = err == nil
		return err
	})
	return proved, err
}

// ConfirmIdentityLink is handle confirming the proven account of their link
// id is theirs.
func (st *Store) ConfirmIdentityLink(handle, id string, now time.Time) (factory.IdentityLink, error) {
	var saved factory.IdentityLink
	err := st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(identityLinkSchema); err != nil {
			return err
		}
		l, err := scanIdentityLink(tx.QueryRow(identityLinkByIDSQL, id, handle))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrIdentityLinkMissing
		}
		if err != nil {
			return err
		}
		switch {
		case l.State == factory.IdentityLinkLinked:
			saved = l
			return nil
		case expiredIdentityLink(l, now):
			return ErrIdentityLinkExpired
		case l.State != factory.IdentityLinkProven || l.Account == "":
			return ErrIdentityLinkUnproven
		}
		var taken int
		if err := tx.QueryRow(identityLinkConfirmAccountSQL,
			l.Provider, l.Account, factory.IdentityLinkLinked, l.ID).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return ErrIdentityAccountTaken
		}
		if _, err := tx.Exec("UPDATE identity_links SET state=?, linked_at=? WHERE id=?",
			factory.IdentityLinkLinked, identityTime(now), l.ID); err != nil {
			return err
		}
		at := now.UTC()
		l.State, l.LinkedAt, l.ExpiresAt = factory.IdentityLinkLinked, &at, nil
		saved = l
		return nil
	})
	return saved, err
}

// RevokeIdentityLink removes handle's link id, in any state.
func (st *Store) RevokeIdentityLink(handle, id string) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(identityLinkSchema); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM identity_links WHERE id=? AND handle=?", id, handle)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			if err == nil {
				err = ErrIdentityLinkMissing
			}
			return err
		}
		return nil
	})
}

// IdentityLinkedAccounts is every confirmed link as "<provider>:<account>" to
// its member's handle: what names the member behind a job's
// [factory.Item.AuthorAccount]. A link only proven, or revoked, names nobody.
func (st *Store) IdentityLinkedAccounts() (map[string]string, error) {
	linked := map[string]string{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return linked, err
	}
	if found, err := identityLinkTableExists(db); err != nil || !found {
		return linked, err
	}
	rows, err := db.Query(identityLinkedAccountsSQL, factory.IdentityLinkLinked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var provider, account, handle string
		if err := rows.Scan(&provider, &account, &handle); err != nil {
			return nil, err
		}
		linked[provider+":"+account] = handle
	}
	return linked, rows.Err()
}
