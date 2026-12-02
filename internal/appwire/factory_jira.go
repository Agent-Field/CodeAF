package appwire

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── factory.jira_connect, factory.jira_status, factory.jira_disconnect ─────
//
// A factory reads Jira Cloud tickets as work: every ticket the person's JQL
// finds becomes a job through the inbox, and the ticket gets a comment with
// the pull request's link when the job opens it and when it merges
// (internal/factory/jira). These three methods connect, read and forget that
// connection.
//
// factory.jira_connect PARAMS ARE {factory, site, email, token, jql}, every
// one required. The engine checks the email and API token against Jira's
// /myself and the JQL with one search BEFORE it keeps anything, and answers
// the connection's status; a refusal keeps nothing. THE TOKEN TRAVELS IN ONE
// DIRECTION ONLY: it is kept where the GitHub token is kept and no answer,
// event or error ever carries it back.
//
// While a factory is not connected, nothing reads Jira: no feed, no loop, no
// comment. Wave 1 connects only the factory on this machine.

// FeatureFactoryJira is announced in hello when the engine serves the three
// Jira methods.
const FeatureFactoryJira = "factory.jira"

// MaxJiraJQL is the longest JQL factory.jira_connect takes, in bytes.
const MaxJiraJQL = 2000

// FactoryJiraConnectParams is one connect.
type FactoryJiraConnectParams struct {
	Factory string `json:"factory"`
	// Site is the Jira Cloud site, such as https://acme.atlassian.net; a bare
	// host is read as https.
	Site string `json:"site"`
	// Email is the Jira account's sign-in email.
	Email string `json:"email"`
	// Token is an Atlassian API token for that account. It is never sent back.
	Token string `json:"token"`
	// JQL is which tickets become jobs, such as `project = FL AND labels = codeaf`.
	JQL string `json:"jql"`
}

// FactoryJiraStatus is a factory's Jira connection as a person reads it.
// Every field but factory and connected is absent when unknown.
type FactoryJiraStatus struct {
	Factory   string `json:"factory"`
	Connected bool   `json:"connected"`
	Site      string `json:"site,omitempty"`
	Email     string `json:"email,omitempty"`
	JQL       string `json:"jql,omitempty"`
	// Account is the connected account's display name.
	Account string `json:"account,omitempty"`
	// LastRead is when the factory last read Jira without an error.
	LastRead *time.Time `json:"last_read,omitempty"`
	// LastError is what the last read that failed said, cleared by the next
	// read that works.
	LastError string `json:"last_error,omitempty"`
	// ReadEverySeconds is how long the factory's own poll waits between
	// reads of Jira while it runs ([FeatureFactoryJiraReadEvery]); a read that
	// fails doubles the wait, up to ten minutes. Absent while no poll runs.
	ReadEverySeconds int `json:"read_every_seconds,omitempty"`
	// Reads is the factory's earlier reads of Jira, newest first, at most
	// twenty ([FeatureFactoryJiraReads]). Absent before the first read.
	Reads []FactorySourceRead `json:"reads,omitempty"`
	// Refused is the tickets the factory refused before they became jobs,
	// newest first, at most twenty, each listed once at its latest refusal
	// ([FeatureFactoryJiraRefused]). Absent when none was refused.
	Refused []FactorySourceRefusal `json:"refused,omitempty"`
	// Replies is which moments the factory writes back on a ticket
	// ([FeatureFactoryJiraReplies]); present while connected.
	Replies *FactoryJiraReplies `json:"replies,omitempty"`
	// Moves is the status each moment moves a ticket to
	// ([FeatureFactoryJiraMoves]); present while connected, "" for none.
	Moves *FactoryJiraMoves `json:"moves,omitempty"`
	// Week is this UTC week's counts. Hello factory.source_week.
	Week *factory.SourceWeek `json:"week,omitempty"`
	// WriteBack is which ticket comments are on, the pull request's link and
	// the merge, as [FactoryJiraStatus.Replies] holds them; absent while not
	// connected. Hello factory.jira_write_back.
	WriteBack *JiraWriteBack `json:"write_back,omitempty"`
}

// JiraWriteBack is the two ticket comments a person may switch: the pull
// request's link when a job opens it, and again when it merges.
type JiraWriteBack struct {
	PRLink bool `json:"pr_link"`
	Merged bool `json:"merged"`
}

// FeatureFactoryJiraWriteBack says factory.jira_write_back exists and the
// status carries write_back.
const FeatureFactoryJiraWriteBack = "factory.jira_write_back"

// FactoryJiraWriteBackParams switches either comment; an absent one stays.
type FactoryJiraWriteBackParams struct {
	Factory string `json:"factory"`
	PRLink  *bool  `json:"pr_link,omitempty"`
	Merged  *bool  `json:"merged,omitempty"`
}

// FactoryJiraWriteBacker is the engine's half of factory.jira_write_back.
type FactoryJiraWriteBacker interface {
	FactoryJiraWriteBack(ctx context.Context, p FactoryJiraWriteBackParams) (FactoryJiraStatus, error)
}

// FeatureFactoryJiraReads is announced in hello when factory.jira_status
// carries reads, the log of the factory's earlier reads of Jira.
const FeatureFactoryJiraReads = "factory.jira_reads"

// FactorySourceRead is one read of a source: when it ended, whether the read
// itself worked (ok), how many items it fetched and how many new jobs it
// filed, and what went wrong, redacted. A read that worked but refused an
// item is ok with an error.
type FactorySourceRead struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Fetched int       `json:"fetched,omitempty"`
	Filed   int       `json:"filed,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// FeatureFactoryJiraRefused is announced in hello when factory.jira_status
// carries refused, the tickets refused before they became jobs.
const FeatureFactoryJiraRefused = "factory.jira_refused"

// FactorySourceRefusal is one item a source handed over that the factory
// refused before it became a job: when, its id at the source, its title as
// far as it could be read, and why (redacted).
type FactorySourceRefusal struct {
	At    time.Time `json:"at"`
	ID    string    `json:"id,omitempty"`
	Title string    `json:"title,omitempty"`
	Why   string    `json:"why"`
}

// FactoryJira is the engine's half of the three methods.
type FactoryJira interface {
	FactoryJiraConnect(ctx context.Context, p FactoryJiraConnectParams) (FactoryJiraStatus, error)
	FactoryJiraStatus(ctx context.Context, id string) (FactoryJiraStatus, error)
	FactoryJiraDisconnect(ctx context.Context, id string) (FactoryJiraStatus, error)
}

func withFactoryJiraFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryJira); ok {
		hello = withFeature(hello, FeatureFactoryJira)
		hello = withFeature(hello, FeatureFactoryJiraReads)
		hello = withFeature(hello, FeatureFactoryJiraRefused)
	}
	if _, ok := e.(FactoryJiraReplier); ok {
		hello = withFeature(hello, FeatureFactoryJiraReplies)
	}
	if _, ok := e.(FactoryJiraWriteBacker); ok {
		hello = withFeature(hello, FeatureFactoryJiraWriteBack)
	}
	return withFactoryJiraMovesFeature(hello, e)
}

// CheckJiraConnect bounds a connect without asking anyone. It never quotes the
// token in a refusal.
func CheckJiraConnect(p FactoryJiraConnectParams) (FactoryJiraConnectParams, error) {
	var err error
	if p.Factory, err = factoryID(strings.TrimSpace(p.Factory)); err != nil {
		return p, err
	}
	p.Site, p.Email, p.Token, p.JQL = strings.TrimSpace(p.Site), strings.TrimSpace(p.Email), strings.TrimSpace(p.Token), strings.TrimSpace(p.JQL)
	switch {
	case p.Site == "":
		return p, Errorf(CodeBadParams, "site is required: the Jira site, such as https://acme.atlassian.net")
	case p.Email == "":
		return p, Errorf(CodeBadParams, "email is required: the Jira account's sign-in email")
	case p.Token == "":
		return p, Errorf(CodeBadParams, "token is required: an Atlassian API token")
	case strings.ContainsAny(p.Token, " \t\r\n\x00"):
		return p, Errorf(CodeBadParams, "an API token is one word")
	case p.JQL == "":
		return p, Errorf(CodeBadParams, "jql is required: which tickets become jobs, such as project = FL")
	case len(p.JQL) > MaxJiraJQL:
		return p, Errorf(CodeBadParams, "jql is at most %d bytes", MaxJiraJQL)
	case strings.ContainsAny(p.Site+p.Email, " \t\r\n\x00"):
		return p, Errorf(CodeBadParams, "site and email are one word each")
	}
	return p, nil
}

func init() {
	methods[FeatureFactoryJiraWriteBack] = typed(func(e Engine, p FactoryJiraWriteBackParams) (*FactoryJiraStatus, error) {
		w, ok := e.(FactoryJiraWriteBacker)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", FeatureFactoryJiraWriteBack)
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		if p.PRLink == nil && p.Merged == nil {
			return nil, Errorf(CodeBadParams, "name pr_link or merged to switch")
		}
		p.Factory = id
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := w.FactoryJiraWriteBack(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
	const connect = "factory.jira_connect"
	methods[connect] = shaped[FactoryJiraConnectParams, FactoryJiraStatus](func(e Engine, raw json.RawMessage) (*FactoryJiraStatus, error) {
		j, err := jiraEngine(e, connect)
		if err != nil {
			return nil, err
		}
		var p FactoryJiraConnectParams
		// A strict decode's message quotes the bad input, which may be the
		// token itself, so this one says only what shape was wanted.
		if err := decodeStrict(connect, raw, &p); err != nil {
			return nil, Errorf(CodeBadParams, "%s takes {factory, site, email, token, jql}, all strings", connect)
		}
		if p, err = CheckJiraConnect(p); err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := j.FactoryJiraConnect(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
	for name, call := range map[string]func(FactoryJira, context.Context, string) (FactoryJiraStatus, error){
		"factory.jira_status":     FactoryJira.FactoryJiraStatus,
		"factory.jira_disconnect": FactoryJira.FactoryJiraDisconnect,
	} {
		methods[name] = typed(func(e Engine, p FactoryRef) (*FactoryJiraStatus, error) {
			j, err := jiraEngine(e, name)
			if err != nil {
				return nil, err
			}
			id, err := factoryID(strings.TrimSpace(p.Factory))
			if err != nil {
				return nil, err
			}
			ctx, cancel := factoryCall()
			defer cancel()
			out, err := call(j, ctx, id)
			if err != nil {
				return nil, err
			}
			return &out, nil
		})
	}
}

func jiraEngine(e Engine, name string) (FactoryJira, error) {
	j, ok := e.(FactoryJira)
	if _, isFactory := e.(Factory); !ok || !isFactory {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	return j, nil
}
