package appwire

import (
	"net/http"
	"reflect"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── FOR YOU'S MARKS: ONE STATE PER PERSON PER ITEM ─────────────────────────
//
// A mark is {key, read?, done?, cleared?, snooze_until?, at}
// ([factory.InboxMark]): the revision of an item the person read, the one they
// marked Done, the Done one they took off their Done list, and until when they
// asked to be reminded later. It is kept where the work lives: by the
// organization's server for an organization, per signed-in person, and by
// this engine for Personal, so no window keeps it alone.
//
//	factory.org_inbox_marks      {connection, since?} -> {marks, at}  GET  /v1/profile/inbox-marks?since=
//	factory.org_inbox_marks_set  {connection, marks}  -> {marks, at}  POST /v1/profile/inbox-marks
//	factory.inbox_marks          {since?}             -> {marks, at}  this computer (Personal)
//	factory.inbox_marks_set      {marks}              -> {marks, at}  this computer (Personal)
//
// A read answers at most factory.InboxMarksAnswerMost bytes of marks and
// says more when some are left, so it always fits what the engine reads
// (factory.InboxMarksAnswerRead).
//
// A write's marks are {key, read?, done?, cleared?, snooze_until?}: an omitted field is
// left as it is, "" (or 0) clears it, and the keeper stamps at inside the
// transaction that keeps it. A write answers the marks as kept and that
// stamp; a read answers at as where the next read starts, which it passes as
// since: just past the newest mark it saw (since again when it saw none), so
// a write kept a moment after a read answered is never skipped. After a write
// succeeds every window of this engine hears
// inbox_marks.changed {connection?, at} (no connection for Personal) and
// reads again.
//
// An engine that serves all four says "inbox_marks" in hello, and an
// organization's server that answers the route lists the same word in GET
// /v1/features.

// FeatureInboxMarks is the hello word, exactly as the desk reads it.
const FeatureInboxMarks = api.FeatureInboxMarks

// EventInboxMarksChanged says a write to For you's marks succeeded through
// this engine; its data is [InboxMarksChanged].
const EventInboxMarksChanged = "inbox_marks.changed"

// InboxMarksChanged is one write's news: the organization connection it went
// to (absent for Personal) and the keeper's stamp on it.
type InboxMarksChanged struct {
	Connection string `json:"connection,omitempty"`
	At         int64  `json:"at"`
}

// InboxMarksKeeper is an engine that keeps this computer's own marks.
type InboxMarksKeeper interface {
	InboxMarks(since int64) (factory.InboxMarks, error)
	SetInboxMarks(marks []factory.InboxMarkWrite) (factory.InboxMarks, error)
}

// InboxMarksNotifier is an engine that tells its windows of a write.
type InboxMarksNotifier interface {
	InboxMarksChanged(InboxMarksChanged)
}

func withInboxMarksFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); !ok {
		return hello
	}
	if _, ok := e.(InboxMarksKeeper); ok {
		hello = withFeature(hello, FeatureInboxMarks)
	}
	return hello
}

// InboxMarksParams is factory.inbox_marks's ask: since (ms) asks for the marks
// written at or after it, 0 or absent for every one.
type InboxMarksParams struct {
	Since int64 `json:"since,omitempty"`
}

// InboxMarksSetParams is factory.inbox_marks_set's ask.
type InboxMarksSetParams struct {
	Marks []factory.InboxMarkWrite `json:"marks"`
}

// OrgInboxMarksParams is factory.org_inbox_marks's ask.
type OrgInboxMarksParams struct {
	OrgConn
	Since int64 `json:"since,omitempty"`
}

// OrgInboxMarksSetParams is factory.org_inbox_marks_set's ask.
type OrgInboxMarksSetParams struct {
	OrgConn
	Marks []factory.InboxMarkWrite `json:"marks"`
}

func checkInboxMarks(marks []factory.InboxMarkWrite) error {
	if err := factory.CheckInboxMarks(marks); err != nil {
		return Errorf(CodeBadParams, "%s", err.Error())
	}
	return nil
}

func checkInboxSince(since int64) error {
	if since < 0 {
		return Errorf(CodeBadParams, "since is milliseconds since 1970")
	}
	return nil
}

func inboxMarksChanged(e Engine, ev InboxMarksChanged) {
	if n, ok := e.(InboxMarksNotifier); ok {
		n.InboxMarksChanged(ev)
	}
}

func inboxMarksKeeperOf(e Engine, name string) (InboxMarksKeeper, error) {
	k, ok := e.(InboxMarksKeeper)
	if !ok {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	return k, nil
}

func init() {
	eventShapes[EventInboxMarksChanged] = reflect.TypeFor[InboxMarksChanged]()
	nonNilMarks := func(m *factory.InboxMarks) { m.Marks = nonNil(m.Marks) }

	methods["factory.org_inbox_marks"] = filled(orgMethod[OrgInboxMarksParams, factory.InboxMarks]("factory.org_inbox_marks", func(p OrgInboxMarksParams) (OrgRequest, error) {
		if err := checkInboxSince(p.Since); err != nil {
			return OrgRequest{}, err
		}
		path := "/v1/profile/inbox-marks"
		if p.Since > 0 {
			path += "?since=" + strconv.FormatInt(p.Since, 10)
		}
		return OrgRequest{Method: http.MethodGet, Path: path, MaxAnswer: factory.InboxMarksAnswerRead}, nil
	}), nonNilMarks)

	methods["factory.org_inbox_marks_set"] = typed(func(e Engine, p OrgInboxMarksSetParams) (*factory.InboxMarks, error) {
		const name = "factory.org_inbox_marks_set"
		o, err := factoryOrgOf(e, name)
		if err != nil {
			return nil, err
		}
		id, err := p.id()
		if err != nil {
			return nil, err
		}
		if err := checkInboxMarks(p.Marks); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var out factory.InboxMarks
		req := OrgRequest{Method: http.MethodPost, Path: "/v1/profile/inbox-marks", Body: factory.InboxMarksWrite{Marks: nonNil(p.Marks)}, MaxAnswer: factory.InboxMarksAnswerRead}
		if err := o.FactoryOrgCall(ctx, id, req, &out); err != nil {
			return nil, err
		}
		out.Marks = nonNil(out.Marks)
		inboxMarksChanged(e, InboxMarksChanged{Connection: id, At: out.At})
		return &out, nil
	})

	methods["factory.inbox_marks"] = typed(func(e Engine, p InboxMarksParams) (*factory.InboxMarks, error) {
		k, err := inboxMarksKeeperOf(e, "factory.inbox_marks")
		if err != nil {
			return nil, err
		}
		if err := checkInboxSince(p.Since); err != nil {
			return nil, err
		}
		out, err := k.InboxMarks(p.Since)
		if err != nil {
			return nil, err
		}
		out.Marks = nonNil(out.Marks)
		return &out, nil
	})

	methods["factory.inbox_marks_set"] = typed(func(e Engine, p InboxMarksSetParams) (*factory.InboxMarks, error) {
		k, err := inboxMarksKeeperOf(e, "factory.inbox_marks_set")
		if err != nil {
			return nil, err
		}
		if err := checkInboxMarks(p.Marks); err != nil {
			return nil, err
		}
		out, err := k.SetInboxMarks(p.Marks)
		if err != nil {
			return nil, err
		}
		out.Marks = nonNil(out.Marks)
		inboxMarksChanged(e, InboxMarksChanged{At: out.At})
		return &out, nil
	})
}
