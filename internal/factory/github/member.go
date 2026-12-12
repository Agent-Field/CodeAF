package github

import (
	"context"
	"errors"
	"sync"
)

// ErrNoMember is a read marked as a member's on the organization's server
// whose member is not known: the organization's server runner, say. It reads
// GitHub as nobody: never through the server's own connection.
var ErrNoMember = errors.New("no member is known for this GitHub read")

type memberKey struct{}

type memberAccess struct {
	handle func() (string, error)
	read   func() (string, error)
}

// WithMember marks ctx as a request a member makes of the organization's
// server: every GitHub read made for it uses the member's own access, which
// read answers at the time of use ("" is none). A nil read is a
// request whose member is not known ([ErrNoMember]).
func WithMember(ctx context.Context, handle string, read func() (string, error)) context.Context {
	return context.WithValue(ctx, memberKey{}, &memberAccess{handle: func() (string, error) { return handle, nil }, read: read})
}

// WithCaller resolves the request identity once, only if GitHub is needed.
// The credential itself can change between reads.
func WithCaller(ctx context.Context, caller func() (string, error), lookup func(string) (string, error)) context.Context {
	handle := sync.OnceValues(caller)
	return context.WithValue(ctx, memberKey{}, &memberAccess{handle: handle, read: func() (string, error) {
		person, err := handle()
		if err != nil {
			return "", err
		}
		return lookup(person)
	}})
}

// Member is the GitHub access of the member ctx was marked for
// ([WithMember]). ok is false for a read nobody marked: the server's own
// work, which keeps the server's connection.
func Member(ctx context.Context) (token string, ok bool, err error) {
	m, _ := ctx.Value(memberKey{}).(*memberAccess)
	if m == nil {
		return "", false, nil
	}
	if m.read == nil {
		return "", true, ErrNoMember
	}
	token, err = m.read()
	return token, true, err
}

// MemberSource lets background loaders keep a lookup without keeping a
// request context or an expiring copy of the access it returned.
func MemberSource(ctx context.Context) (string, func() (string, error)) {
	m, _ := ctx.Value(memberKey{}).(*memberAccess)
	if m == nil {
		return "", nil
	}
	handle, _ := m.handle()
	return handle, m.read
}
