package connect

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Plugin struct {
	ConnectedAt  string `json:"connected_at,omitempty"`
	KeySavedAt   string `json:"key_saved_at,omitempty"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind" enum:"browser,key,server"`
	Category     string `json:"category"`
	Blurb        string `json:"blurb"`
	Connected    bool   `json:"connected"`
	Account      string `json:"account,omitempty"`
	KeyEnv       string `json:"key_env,omitempty"`
	KeyCheckable bool   `json:"key_checkable"`
	// Reads are the named reads a connected key's probe proved ("invoices"),
	// absent when unprobed or none passed (hello plugins.key_reads).
	Reads   []string       `json:"reads,omitempty"`
	Expired bool           `json:"expired,omitempty"`
	Ask     *PluginAsk     `json:"ask,omitempty"`
	KeyHint *PluginKeyHint `json:"key_hint,omitempty"`
	// AlsoKey says a browser plugin ALSO takes plugins.connect_key: GitHub
	// signs in in the browser or takes a pasted token.
	AlsoKey bool `json:"also_key,omitempty"`
	// LocalLogin is a login already on this computer that plugins.connect_local
	// adopts — for GitHub, gh's own. Absent when there is none.
	LocalLogin *PluginLocalLogin `json:"local_login,omitempty"`
	// Capabilities is what the connector can do, as it declares it, with the
	// person's answer for each: the same id, phrase, acts and state that
	// plugins.describe gives, without describe's tool lists (which a server
	// connector only knows by asking the server). Hello feature
	// plugins.list_capabilities.
	Capabilities []PluginCapabilityLine `json:"capabilities,omitempty"`
	// Scope is who installed the connector: "personal" for every connector
	// this engine holds (keys and sign-ins live in the person's own profile).
	// Hello plugins.scope_used_by.
	Scope string `json:"scope,omitempty" enum:"personal"`
	// UsedBy is what this computer saw use it: chats, work folders, last use.
	// Absent when nothing has. Hello plugins.scope_used_by.
	UsedBy *PluginUse `json:"used_by,omitempty"`
}

// PluginCapabilityLine is one declared capability on a catalog row.
type PluginCapabilityLine struct {
	ID     string          `json:"id"`
	Phrase string          `json:"phrase"`
	Acts   bool            `json:"acts"`
	State  CapabilityState `json:"state" enum:"yes,ask,off"`
}

// capabilityLines is a connector's declared capabilities with the person's
// answers; nil when it declares none.
func (m *Manager) capabilityLines(id string) []PluginCapabilityLine {
	var out []PluginCapabilityLine
	for _, c := range m.Capabilities(id) {
		out = append(out, PluginCapabilityLine{ID: c.ID, Phrase: c.Phrase, Acts: c.Acts, State: m.CapabilityState(id, c.ID)})
	}
	return out
}

// PluginLocalLogin names a login already on this computer and the program
// that holds it.
type PluginLocalLogin struct {
	Account string `json:"account"`
	Source  string `json:"source" enum:"gh"`
}
type PluginAsk struct {
	Label   string   `json:"label"`
	Answers []string `json:"answers,omitempty"`
}
type PluginKeyHint struct {
	Words string `json:"words"`
	URL   string `json:"url,omitempty"`
}
type PluginCapability struct {
	ID     string          `json:"id"`
	Phrase string          `json:"phrase"`
	Covers string          `json:"covers"`
	Acts   bool            `json:"acts"`
	State  CapabilityState `json:"state" enum:"yes,ask,off"`
	Tools  []string        `json:"tools"`
}
type PluginTool struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	ReadOnly bool   `json:"read_only"`
}
type PluginDescription struct {
	Capabilities []PluginCapability `json:"capabilities"`
	ScopesWords  []string           `json:"scopes_words"`
	Tools        []PluginTool       `json:"tools,omitempty"`
	Notes        string             `json:"notes,omitempty"`
	Accounts     []string           `json:"accounts,omitempty"`
	KeyNote      string             `json:"key_note,omitempty"`
}

// PluginBlurb shortens the catalog's own words without a second row catalog.
func PluginBlurb(s Service) string {
	if _, tail, ok := strings.Cut(s.Blurb, "'s own tools — "); ok {
		words, _, _ := strings.Cut(tail, " — ")
		r, n := utf8.DecodeRuneInString(words)
		return string(unicode.ToUpper(r)) + words[n:]
	}
	if s.Auth == AuthKey {
		line := "Your account"
		if _, tail, ok := strings.Cut(s.Blurb, " account at "); ok {
			host, _, _ := strings.Cut(tail, ", with a key")
			line += " at " + host
		}
		return line + " · with your key"
	}
	return s.Blurb
}

func (m *Manager) Plugins() []Plugin {
	out := []Plugin{}
	for _, s := range m.Services() {
		kind := s.Auth
		if m.MCPService(s.ID) {
			kind = "server"
		}
		p := Plugin{ID: s.ID, Name: s.Name, Kind: kind, Category: s.Category, Blurb: PluginBlurb(s.Service), Connected: s.Connected, Account: s.Account, KeyEnv: s.KeyEnv, Reads: allowanceNames(s.Allowances)}
		p.Capabilities = m.capabilityLines(s.ID)
		p.Scope, p.UsedBy = "personal", m.Use(s.ID)
		if plug, err := m.plug(s.ID); err == nil {
			if keyed, ok := plug.(*keyPlug); ok {
				p.KeyCheckable = keyed.probe.address != ""
			}
		}
		if s.Blank != "" {
			p.Ask = &PluginAsk{Label: s.Blank, Answers: s.Answers}
		} else if s.KeyAsk != "" {
			if plug, err := m.plug(s.ID); err == nil {
				if keyed, ok := plug.(*keyPlug); ok && keyed.blank.label != "" {
					p.Ask = &PluginAsk{Label: keyed.blank.label}
				}
			}
		}
		if s.KeyHint != "" {
			p.KeyHint = &PluginKeyHint{Words: "Where's my key?", URL: s.KeyHint}
		}
		if s.ID == GitHubID {
			m.githubPlugin(&p)
			out = append(out, p)
			continue
		}
		if record, ok, _ := m.store.get(s.ID); ok {
			p.ConnectedAt, p.KeySavedAt = record.ConnectedAt, record.KeySavedAt
			if record.Keys != nil && !record.Keys.Valid() && record.Keys.RefreshToken == "" {
				p.Expired = true
				p.Connected = false
			}
		}
		out = append(out, p)
	}
	return out
}

func (m *Manager) DescribePlugin(ctx context.Context, id string) (PluginDescription, error) {
	plug, err := m.plug(id)
	if err != nil {
		return PluginDescription{}, err
	}
	s := plug.Service()
	d := PluginDescription{Capabilities: []PluginCapability{}, ScopesWords: []string{}}
	for _, scope := range s.Scopes {
		switch scope {
		case "https://www.googleapis.com/auth/gmail.readonly":
			d.ScopesWords = append(d.ScopesWords, "Read your Gmail")
		case "https://www.googleapis.com/auth/gmail.send":
			d.ScopesWords = append(d.ScopesWords, "Send email as you")
		case "https://www.googleapis.com/auth/calendar.events":
			d.ScopesWords = append(d.ScopesWords, "See and edit your calendar events")
		default:
			d.ScopesWords = append(d.ScopesWords, scope)
		}
	}
	if _, tail, ok := strings.Cut(s.Blurb, "signed in in your browser."); ok {
		d.Notes = strings.TrimSpace(tail)
	}
	toolCaps := map[string][]string{}
	capabilityMu.RLock()
	for tool, capability := range capabilityRegistry[normalize(id)].tools {
		toolCaps[capability] = append(toolCaps[capability], tool)
	}
	capabilityMu.RUnlock()
	if m.MCPService(id) && m.Connected(id) {
		tools, err := m.MCPTools(ctx, id)
		if err != nil {
			return d, err
		}
		for _, tool := range tools {
			d.Tools = append(d.Tools, PluginTool{Name: tool.Name, Title: tool.Title, ReadOnly: tool.ReadOnly})
			cap := MCPToolCapability(tool)
			toolCaps[cap] = append(toolCaps[cap], tool.Name)
		}
	}
	for _, cap := range m.Capabilities(id) {
		names := toolCaps[cap.ID]
		if names == nil {
			names = []string{}
		}
		sort.Strings(names)
		d.Capabilities = append(d.Capabilities, PluginCapability{ID: cap.ID, Phrase: cap.Phrase, Covers: strings.Join(names, " · "), Acts: cap.Acts, State: m.CapabilityState(id, cap.ID), Tools: names})
	}
	if s.ID == GitHubID {
		d.ScopesWords = []string{githubScopesWords}
		if token, _ := m.githubToken(ctx); token != "" {
			if login := m.githubAccount(token, githubDescribeWait); login != "" {
				d.Accounts = []string{login}
			}
		}
		return d, nil
	}
	if record, ok, _ := m.store.get(s.ID); ok {
		if record.Account != "" {
			d.Accounts = []string{record.Account}
		}
		if record.KeyEnv != "" {
			d.KeyNote = fmt.Sprintf("Read from $%s on this computer · codeaf never shows the key itself", record.KeyEnv)
		}
	}
	return d, nil
}

// How long a list and a description wait for GitHub to say whose token it is.
// The list is drawn often and waits little; the description is opened on
// purpose and can wait for the answer.
const (
	githubListWait     = 1500 * time.Millisecond
	githubDescribeWait = 10 * time.Second
)

// githubPlugin fills GitHub's row: browser when this build can sign in in the
// browser (and a pasted token besides), key when it cannot, and gh's login
// when there is one to adopt.
func (m *Manager) githubPlugin(p *Plugin) {
	p.KeyCheckable = true
	p.KeyHint = &PluginKeyHint{Words: "Create a token", URL: GitHubTokenLink}
	if m.GitHubDeviceFlow() {
		p.Kind, p.AlsoKey = AuthBrowser, true
	} else {
		p.Kind = AuthKey
	}
	if p.Connected {
		token, _ := m.githubToken(context.Background())
		p.Account = m.githubAccount(token, githubListWait)
	}
	ctx, cancel := context.WithTimeout(context.Background(), githubListWait)
	defer cancel()
	if login := m.GitHubLocalLogin(ctx); login != "" {
		p.LocalLogin = &PluginLocalLogin{Account: login, Source: "gh"}
	}
}
