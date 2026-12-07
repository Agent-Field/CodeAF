package factory

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ── AN ORGANIZATION'S AGENTS ───────────────────────────────────────────────
//
// An agent in an organization is a name and its instructions, made by one
// person in their own space (org-space DESIGN §4.6). It runs on the
// organization's server with the organization's key, as a chat in its
// person's space or as a doer in a workstream that lists it. The rules:
//
//   - IT IS ITS PERSON'S. Only they change or delete it. Nobody else is told
//     it exists until they share it: not a colleague, not the operator.
//   - SHARING IT INTO A WORKSTREAM GIVES THE WORKSTREAM A LINK, NOT A COPY
//     (DESIGN §2.2). Everyone in that workstream can use it as a doer; only
//     its person changes it. Unsharing stops new uses.
//   - THE ORGANIZATION'S LIST is the agents the operator approved for
//     everyone: its person asks, the operator approves or declines. Anyone
//     who edits a workstream may add one of those to it. A team tag says
//     whose it mostly is; it limits nothing.

// Where an agent stands on the organization's list.
const (
	// AgentRosterMine is an agent only its person knows of.
	AgentRosterMine = ""
	// AgentRosterAsked is waiting for the operator.
	AgentRosterAsked = "asked"
	// AgentRosterOrg is on the organization's list, for everyone.
	AgentRosterOrg = "org"
)

// OrgAgent is one agent kept by an organization's server.
type OrgAgent struct {
	MonthlyLimitRev        int      `json:"monthly_limit_rev,omitempty"`
	MonthlyLimitUSD        *float64 `json:"monthly_limit_usd,omitempty"`
	MonthlyAlertThresholds []int    `json:"monthly_alert_thresholds,omitempty"`
	ID                     string   `json:"id"`
	Name                   string   `json:"name"`
	// Handle is how the organization @mentions it: lowercase, unique among
	// the organization's agents and never changed once set (a rename keeps
	// it). An agent kept before handles existed gets one from its name.
	Handle       string `json:"handle,omitempty"`
	Instructions string `json:"instructions"`
	Owner        string `json:"owner"`
	OriginChat   string `json:"origin_chat,omitempty"`
	ChatDisabled bool   `json:"chat_disabled,omitempty"`
	ChatModeRev  int    `json:"chat_mode_rev,omitempty"`
	// Helper is the brief of the other member when this agent manages a crew.
	Helper      string `json:"helper,omitempty"`
	CrewProject string `json:"crew_project,omitempty"`
	// CrewStartedAt is when its person first brought helpers into its chat,
	// making it a crew; zero for a crew made before it was recorded.
	CrewStartedAt time.Time `json:"crew_started_at,omitzero"`
	Roster        string    `json:"roster,omitempty"`
	Team          string    `json:"team,omitempty"`
	// Uses counts the chats anyone started with it; UsedAt is when each
	// person last did, by handle, and is read back only to that person.
	Uses      int                  `json:"uses,omitempty"`
	UsedAt    map[string]time.Time `json:"used_at,omitempty"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
}

// OrgAgents is every agent, by id.
type OrgAgents map[string]OrgAgent

// WorkstreamAgentLink is one agent a workstream lists under People and
// rules › Agents: which agent, who added it and when.
type WorkstreamAgentLink struct {
	Agent string    `json:"agent"`
	By    string    `json:"by"`
	At    time.Time `json:"at"`
}

// agentHandlePattern is a handle as kept: lowercase letters, digits, "-" and
// "_", starting with a letter or digit.
var agentHandlePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// AgentHandleFrom is the handle a name gives before any suffix: lowercase,
// every run of other characters one "-" ("Print designer!" is
// "print-designer"); "agent" when nothing is left.
func AgentHandleFrom(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	out := b.String()
	if len(out) > 48 {
		out = strings.TrimRight(out[:48], "-_")
	}
	if out == "" {
		return "agent"
	}
	return out
}

// FillAgentHandles gives every agent without a handle one from its name,
// oldest first, with "-2", "-3"… after a handle already taken. Handles
// already set are left alone. It reports whether it gave any.
func FillAgentHandles(all OrgAgents) bool {
	taken := map[string]bool{}
	var missing []OrgAgent
	for _, a := range all {
		if a.Handle != "" {
			taken[a.Handle] = true
		} else {
			missing = append(missing, a)
		}
	}
	slices.SortFunc(missing, func(a, b OrgAgent) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	for _, a := range missing {
		base := AgentHandleFrom(a.Name)
		handle := base
		for n := 2; taken[handle]; n++ {
			handle = base + "-" + strconv.Itoa(n)
		}
		taken[handle] = true
		a.Handle = handle
		all[a.ID] = a
	}
	return len(missing) > 0
}

// CheckAgentHandles refuses agents whose handles break the rules against
// what was kept before: one not lowercase, two the same, or one that changed.
func CheckAgentHandles(before, after OrgAgents) error {
	seen := map[string]string{}
	for id, a := range after {
		if !agentHandlePattern.MatchString(a.Handle) {
			return errors.New("an agent's handle is lowercase letters, digits, - and _")
		}
		if other, ok := seen[a.Handle]; ok && other != id {
			return errors.New("another agent has the handle @" + a.Handle)
		}
		seen[a.Handle] = id
		if was, ok := before[id]; ok && was.Handle != "" && was.Handle != a.Handle {
			return errors.New("an agent's handle is set once")
		}
	}
	return nil
}
