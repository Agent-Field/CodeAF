package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/inbox"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ── HOW A FACTORY IS CONNECTED TO JIRA ──────────────────────────────────────
//
// A connection is three things kept in two places. The site, the account's
// email, the JQL and the account's time zone are the factory's settings, in
// jira.json beside the floor's other settings. The API token is a secret and
// is kept THE WAY THE GITHUB TOKEN IS KEPT: by the desktop app when the app
// started this process, otherwise in the profile (config.KeyJiraToken), never
// in the factory's folder and never in an answer. A factory is connected only
// while both halves are there, and NOTHING READS JIRA WHILE IT IS NOT: no
// feed, no loop, no comment.

// settingsFile lives in the floor's folder. It is not a number, so the store
// never reads it as a job.
const settingsFile = "jira.json"

// ErrNotKept is what a connect or disconnect is (errors.Is) when Jira said
// yes but this machine could not keep or forget the answer.
var ErrNotKept = errors.New("codeaf could not keep the Jira connection")

// MaxJQL is the longest query a person may connect with, in bytes.
const MaxJQL = 2000

// Settings are the factory's own record of its Jira connection. They hold no
// secret.
type Settings struct {
	Site  string `json:"site"`
	Email string `json:"email"`
	JQL   string `json:"jql"`
	// Zone is the account's time zone as /myself answered it.
	Zone string `json:"time_zone,omitempty"`
	// Account is the connected account's display name.
	Account string `json:"account,omitempty"`
	// Replies is which moments the factory writes back on a ticket; nil, as
	// a connection kept before the setting existed reads, is every one.
	Replies *Replies `json:"replies,omitempty"`
	// Moves is the status the factory moves a ticket to at each moment;
	// nil, as every connection starts, moves nothing.
	Moves *Moves `json:"moves,omitempty"`
	// NoPRComment and NoMergeComment are the older write-back switches
	// (factory.jira_write_back) as a connection kept before Replies existed
	// holds them; they apply only while Replies is nil, and setting either
	// through [Connection.SetWriteBack] moves them into Replies.
	NoPRComment    bool `json:"no_pr_comment,omitempty"`
	NoMergeComment bool `json:"no_merge_comment,omitempty"`
}

// Moves is the status a ticket a job came from is moved to at each moment,
// each on its own: PROpened when the job opens its pull request, Merged when
// that merges, NeedsPerson when the job stops for a person. "" moves nothing.
// A ticket moves only through a transition Jira offers the connected
// credential on that ticket ([Client.Transitions]); a status it does not
// offer moves nothing.
type Moves struct {
	PROpened    string `json:"pr_opened,omitempty"`
	Merged      string `json:"merged,omitempty"`
	NeedsPerson string `json:"needs_person,omitempty"`
}

// MaxStatus is the longest status name a move names, in bytes.
const MaxStatus = 255

// For is the status ev moves a ticket to, "" for none.
func (m Moves) For(ev inbox.Event) string {
	switch ev.Kind {
	case inbox.EventPROpened:
		return m.PROpened
	case inbox.EventMerged:
		return m.Merged
	case inbox.EventStuck, inbox.EventQuestion:
		return m.NeedsPerson
	}
	return ""
}

// Clean is m with each status trimmed, refusing one that is not one line of
// at most [MaxStatus] bytes.
func (m Moves) Clean() (Moves, error) {
	for _, s := range []*string{&m.PROpened, &m.Merged, &m.NeedsPerson} {
		*s = strings.TrimSpace(*s)
		if len(*s) > MaxStatus || strings.ContainsAny(*s, "\r\n") {
			return Moves{}, errors.New("a status is one line of at most 255 bytes")
		}
	}
	return m, nil
}

// Replies is which moments the factory comments on a ticket a job came from,
// each on its own: PROpened the pull request's link, Merged the merge, and
// NeedsPerson the job's own words when it stops for a person (a question or
// a stop). A moment turned off writes nothing on the ticket.
type Replies struct {
	PROpened    bool `json:"pr_opened"`
	Merged      bool `json:"merged"`
	NeedsPerson bool `json:"needs_person"`
}

// AllReplies is every moment on, a new connection's setting.
var AllReplies = Replies{PROpened: true, Merged: true, NeedsPerson: true}

// Allows says whether the moment ev is written back.
func (r Replies) Allows(ev inbox.Event) bool {
	switch ev.Kind {
	case inbox.EventPROpened:
		return r.PROpened
	case inbox.EventMerged:
		return r.Merged
	case inbox.EventStuck, inbox.EventQuestion:
		return r.NeedsPerson
	}
	return true
}

// replies is the kept setting as it applies.
func (s Settings) replies() Replies {
	if s.Replies != nil {
		return *s.Replies
	}
	r := AllReplies
	if s.NoPRComment {
		r.PROpened = false
	}
	if s.NoMergeComment {
		r.Merged = false
	}
	return r
}

// WritesBack says whether ev's comment is switched on.
func (s Settings) WritesBack(ev inbox.Event) bool { return s.replies().Allows(ev) }

// Health is what the last reads said. It is read from the poll's own record
// of the source (store.SourceMeta, written by inbox.PollOnce), never kept a
// second time here, so the two can never disagree.
type Health struct {
	LastRead  time.Time
	LastError string
	// Reads is the poll's earlier passes, newest first (store.SourceRead).
	Reads []store.SourceRead
	// Refused is the tickets the poll refused before they became jobs, newest
	// first (store.SourceRefusal).
	Refused []store.SourceRefusal
	// Week is this UTC week's counts (store.SourceMeta.WeekOf).
	Week *factory.SourceWeek
}

// Status is a connection as a person reads it. It never carries the token.
// Replies is the write-back setting as it applies, every moment on when
// none was chosen.
type Status struct {
	Connected bool
	Settings
	Health
	Replies Replies
	// Moves is the status each moment moves a ticket to; none until set.
	Moves Moves
}

// Connection is one factory's Jira connection: Store is the floor (its
// folder keeps the settings, its source record the health), Profile the
// profile the token is kept in. HTTP is the transport every client it makes
// uses; nil is http.DefaultClient.
type Connection struct {
	Store   *store.Store
	Profile string
	HTTP    *http.Client

	mu sync.Mutex
}

// Connect checks the credentials against /myself and the JQL with one
// search, then keeps the token and the settings. A check that fails keeps
// nothing, so a connection is never half made.
func (c *Connection) Connect(ctx context.Context, site, email, token, jql string) (Status, error) {
	site, err := NormalizeSite(site)
	if err != nil {
		return Status{}, err
	}
	email, token, jql = strings.TrimSpace(email), strings.TrimSpace(token), strings.TrimSpace(jql)
	switch {
	case email == "" || !strings.Contains(email, "@"):
		return Status{}, errors.New("the email is the Jira account's sign-in email")
	case token == "":
		return Status{}, errors.New("an API token is needed: make one at id.atlassian.com, under Security, API tokens")
	case strings.ContainsAny(token, " \t\r\n"):
		return Status{}, errors.New("an API token is one word")
	case len(jql) > MaxJQL:
		return Status{}, errors.New("the JQL is longer than codeaf keeps")
	}
	first, err := Query(jql, "")
	if err != nil {
		return Status{}, err
	}
	client := &Client{Site: site, Email: email, Token: token, HTTP: c.HTTP}
	me, err := client.Myself(ctx)
	if err != nil {
		return Status{}, err
	}
	if _, err := client.Search(ctx, first, ""); err != nil {
		return Status{}, err
	}
	kept := Settings{Site: site, Email: email, JQL: jql, Zone: me.TimeZone, Account: me.DisplayName}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Connecting again (a new query, a new token) keeps what a person chose
	// to write back.
	if old, ok := c.settings(); ok {
		kept.Replies = old.Replies
		kept.Moves = old.Moves
		kept.NoPRComment, kept.NoMergeComment = old.NoPRComment, old.NoMergeComment
	}
	if err := keepToken(c.Profile, token); err != nil {
		return Status{}, fmt.Errorf("%w: the token was not kept", ErrNotKept)
	}
	if err := writePrivate(c.path(), kept); err != nil {
		_ = forgetToken(c.Profile)
		return Status{}, ErrNotKept
	}
	c.forgetHealth()
	return Status{Connected: true, Settings: kept, Replies: kept.replies()}, nil
}

// SetReplies keeps which moments are written back on tickets, and answers the
// connection as it stands. A factory that is not connected keeps nothing.
func (c *Connection) SetReplies(r Replies) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	settings, ok := c.settings()
	if !ok || config.JiraTokenAt(c.Profile) == "" {
		return Status{}, errors.New("Jira is not connected")
	}
	settings.Replies = &r
	if err := writePrivate(c.path(), settings); err != nil {
		return Status{}, ErrNotKept
	}
	return c.statusLocked(), nil
}

// SetMoves keeps the status each moment moves a ticket to, and answers the
// connection as it stands. A factory that is not connected keeps nothing.
func (c *Connection) SetMoves(m Moves) (Status, error) {
	m, err := m.Clean()
	if err != nil {
		return Status{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	settings, ok := c.settings()
	if !ok || config.JiraTokenAt(c.Profile) == "" {
		return Status{}, errors.New("Jira is not connected")
	}
	settings.Moves = &m
	if m == (Moves{}) {
		settings.Moves = nil
	}
	if err := writePrivate(c.path(), settings); err != nil {
		return Status{}, ErrNotKept
	}
	return c.statusLocked(), nil
}

// Disconnect forgets the token and the settings. Disconnecting a factory
// that is not connected is not an error.
func (c *Connection) Disconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	tokenErr := forgetToken(c.Profile)
	if err := os.Remove(c.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: its settings were not forgotten", ErrNotKept)
	}
	c.forgetHealth()
	if tokenErr != nil {
		return fmt.Errorf("%w: the token was not forgotten", ErrNotKept)
	}
	return nil
}

// SetWriteBack switches the pull-request and merge comments; nil keeps one.
// It is the older two-switch form of [Connection.SetReplies] and keeps its
// choice in Replies, leaving the needs-person moment as it was.
func (c *Connection) SetWriteBack(prLink, merged *bool) (Status, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	settings, ok := c.settings()
	if !ok || config.JiraTokenAt(c.Profile) == "" {
		return Status{}, errors.New("Jira is not connected")
	}
	r := settings.replies()
	if prLink != nil {
		r.PROpened = *prLink
	}
	if merged != nil {
		r.Merged = *merged
	}
	settings.Replies = &r
	settings.NoPRComment, settings.NoMergeComment = false, false
	if err := writePrivate(c.path(), settings); err != nil {
		return Status{}, ErrNotKept
	}
	return c.statusLocked(), nil
}

// Status is the connection as it is kept now.
func (c *Connection) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.statusLocked()
}

// statusLocked is [Connection.Status]; the caller holds mu.
func (c *Connection) statusLocked() Status {
	settings, ok := c.settings()
	if !ok {
		return Status{}
	}
	meta, _ := c.Store.SourceMeta(Source)
	health := Health{LastRead: meta.Polled, LastError: meta.Trouble, Reads: meta.Reads, Refused: meta.Refused}
	if items, err := c.Store.ListReadOnly(); err == nil {
		health.Week = meta.WeekOf(Source, items, time.Now())
	}
	st := Status{Connected: config.JiraTokenAt(c.Profile) != "", Settings: settings, Health: health, Replies: settings.replies()}
	if settings.Moves != nil {
		st.Moves = *settings.Moves
	}
	return st
}

// Feed is the feed over the kept connection, and false when the factory is
// not connected: then there is nothing to read and no loop may start.
func (c *Connection) Feed() (*Feed, bool) {
	client, settings, ok := c.client()
	if !ok {
		return nil, false
	}
	return &Feed{Client: client, JQL: settings.JQL, Zone: zoneOf(settings.Zone), RuleQueries: c.ruleQueries}, true
}

// Replier answers through whatever connection is kept when a job's moment
// arrives, so it is registered once and a disconnect silences it: a factory
// that is no longer connected comments nothing.
func (c *Connection) Replier() inbox.Replier { return liveReplier{c} }

type liveReplier struct{ c *Connection }

func (r liveReplier) Reply(ctx context.Context, key string, ev inbox.Event) error {
	client, settings, ok := r.c.client()
	if !ok {
		return errors.New("Jira is not connected")
	}
	if settings.replies().Allows(ev) {
		if err := (Replier{Client: client}).Reply(ctx, key, ev); err != nil {
			return err
		}
	}
	if settings.Moves == nil {
		return nil
	}
	return client.MoveTo(ctx, key, settings.Moves.For(ev))
}

// client is a client over the kept connection, or false.
func (c *Connection) client() (*Client, Settings, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	settings, ok := c.settings()
	if !ok {
		return nil, Settings{}, false
	}
	token := config.JiraTokenAt(c.Profile)
	if token == "" {
		return nil, Settings{}, false
	}
	return &Client{Site: settings.Site, Email: settings.Email, Token: token, HTTP: c.HTTP}, settings, true
}

// settings reads jira.json; the caller holds mu.
func (c *Connection) settings() (Settings, bool) {
	var s Settings
	if c.Store == nil || readJSON(c.path(), &s) != nil {
		return Settings{}, false
	}
	return s, s.Site != "" && s.Email != "" && s.JQL != ""
}

func (c *Connection) path() string { return filepath.Join(c.Store.Root(), settingsFile) }

// forgetHealth clears the poll's record of the source, so a new connection
// never shows the last one's read or error.
func (c *Connection) forgetHealth() { _ = c.Store.SetSourceMeta(Source, store.SourceMeta{}) }

// NormalizeSite is a site's base URL, scheme and host only: acme.atlassian.net
// and https://acme.atlassian.net/jira/your-work both read as
// https://acme.atlassian.net. Plain http is accepted only for this machine
// (a stub in a test), because basic auth over http sends the token in the
// clear.
func NormalizeSite(site string) (string, error) {
	site = strings.TrimSpace(site)
	if site == "" {
		return "", errors.New("the Jira site is its web address, such as https://acme.atlassian.net")
	}
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("the Jira site is its web address, such as https://acme.atlassian.net")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !loopback(u.Hostname()) {
			return "", errors.New("the Jira site must use https")
		}
	default:
		return "", errors.New("the Jira site must use https")
	}
	return u.Scheme + "://" + u.Host, nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// zoneOf is the named zone, or nil when it is not known on this machine
// (see [Feed.Zone]).
func zoneOf(name string) *time.Location {
	if name == "" {
		return nil
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return nil
}

// keepToken keeps the token where the GitHub token is kept: handed to the
// app to keep in app mode (config.AppCredentials.Keep), otherwise in the
// profile.
func keepToken(profile, token string) error {
	if keys := config.AppCredentialSource(); keys != nil {
		keys.Keep(config.AppJiraProvider, token)
		return nil
	}
	return config.WriteJiraToken(profile, token)
}

func forgetToken(profile string) error {
	if keys := config.AppCredentialSource(); keys != nil {
		keys.Forget(config.AppJiraProvider)
		return nil
	}
	if config.JiraTokenAt(profile) == "" {
		return nil
	}
	return config.ForgetJiraToken(profile)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// writePrivate writes v as JSON, owner-readable only, replacing path whole.
func writePrivate(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
