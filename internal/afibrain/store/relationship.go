package store

import (
	"context"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// MaxDomainMail caps how much earlier mail MailWithDomain reads.
const MaxDomainMail = 200

// MailWithDomain lists the scope's mail from before `before` that has an
// address at domain among its actors (from, to or cc), oldest first, at most
// MaxDomainMail. The triage rules read it to tell a sender you know from a
// list you never open.
func (s *Store) MailWithDomain(ctx context.Context, scope ab.Scope, domain string, before time.Time) ([]ab.Signal, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if !scope.Valid() || domain == "" {
		return nil, nil
	}
	like := "%@" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(domain) + "%"
	rows, err := s.db.QueryContext(ctx, `SELECT `+signalColumns+` FROM signals
  WHERE scope = ? AND source = ? AND occurred_at < ? AND lower(actors) LIKE ? ESCAPE '\'
  ORDER BY occurred_at, id LIMIT ?`, string(scope), ab.SourceGmail, ms(before), like, MaxDomainMail*4)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ab.Signal
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, err
		}
		for _, a := range sig.Actors {
			if AddressDomain(a) == domain {
				out = append(out, sig)
				break
			}
		}
		if len(out) == MaxDomainMail {
			break
		}
	}
	return out, rows.Err()
}

// AddressDomain is the lowercased domain of "Name <a@b>" or "a@b", "" for
// an actor without one.
func AddressDomain(actor string) string {
	a := strings.ToLower(strings.TrimSpace(actor))
	if i := strings.LastIndex(a, "<"); i >= 0 {
		a = strings.TrimSuffix(a[i+1:], ">")
	}
	_, d, ok := strings.Cut(a, "@")
	if !ok {
		return ""
	}
	return strings.TrimSpace(d)
}
