package factory

import "time"

const (
	AfiBriefInputBytes = 12000
	AfiBriefMaxTokens  = 768
)

// AfiPrice contains dollars per million tokens, as accepted by the model route.
type AfiPrice struct {
	Prompt     float64
	Input      float64
	Completion float64
	QuoteID    string
	RunUSD     float64
	// PricedID is the id whose endpoint listing these rates came from: the
	// alias target for a floating alias. Empty prices the model as written.
	PricedID string
}

type AfiBriefSettings struct {
	Space        string  `json:"space"`
	Timezone     string  `json:"timezone"`
	DailyCapUSD  float64 `json:"daily_cap_usd"`
	Morning      string  `json:"morning,omitempty"`
	Wrap         string  `json:"wrap,omitempty"`
	WriteThrough bool    `json:"write_through_day"`
	NotesPerDay  int     `json:"notes_per_day"`
}

type AfiBriefConfigure struct {
	AfiBriefSettings
	QuoteID string `json:"quote_id,omitempty"`
}

type AfiBriefQuote struct {
	AfiBriefSettings
	ID        string           `json:"quote_id"`
	Model     string           `json:"model"`
	RunUSD    float64          `json:"price_per_run_usd"`
	ExpiresAt time.Time        `json:"expires_at,omitzero"`
	NextRun   time.Time        `json:"next_run,omitzero"`
	Rev       int              `json:"rev"`
	Ledger    string           `json:"ledger"`
	Overrun   *AfiQuoteOverrun `json:"overrun,omitempty"`
}

type AfiQuoteOverrun struct {
	QuoteID     string  `json:"quote_id"`
	Model       string  `json:"model"`
	ApprovedUSD float64 `json:"approved_usd"`
	CeilingUSD  float64 `json:"ceiling_usd"`
	ActualUSD   float64 `json:"actual_usd"`
}

type AfiReference struct {
	Workstream string `json:"workstream"`
	ID         string `json:"id"`
}

type AfiBriefEntry struct {
	At            time.Time      `json:"at"`
	Kind          string         `json:"kind"`
	Paragraphs    []string       `json:"paragraphs"`
	References    []AfiReference `json:"references"`
	InputRevision string         `json:"input_revision"`
	Model         string         `json:"model"`
	SpendUSD      float64        `json:"spend_usd"`
}

type AfiToday struct {
	Rev        int             `json:"rev"`
	Jobs       []AfiJobRef     `json:"jobs,omitempty"`
	Space      string          `json:"space"`
	Date       string          `json:"date"`
	Timezone   string          `json:"timezone"`
	RecordedAt time.Time       `json:"recorded_at"`
	Entries    []AfiBriefEntry `json:"entries"`
	References []AfiReference  `json:"references"`
	Completed  []AfiReference  `json:"completed_work_ids"`
	OrderRuns  []AfiOrderRun   `json:"order_runs"`
	Counts     map[string]int  `json:"counts"`
}

type AfiOrderRun struct {
	AfiReference
	Run int64 `json:"run"`
}

type AfiSourceSettings struct {
	ConnectionID   string   `json:"connection_id,omitempty"`
	SlackFilters   []string `json:"slack_filters,omitempty"`
	Timezone       string   `json:"timezone,omitempty"`
	Space          string   `json:"space"`
	Source         string   `json:"source"`
	Watch          bool     `json:"watch"`
	Repositories   []string `json:"repositories,omitempty"`
	MentionFilters []string `json:"mention_filters,omitempty"`
}

type AfiSource struct {
	Connection *AfiConnection     `json:"connection,omitempty"`
	Mail       *AfiMailCounts     `json:"mail_counts,omitempty"`
	Slack      []AfiSlackMatch    `json:"slack_matches,omitempty"`
	Calendar   []AfiCalendarEvent `json:"calendar_events,omitempty"`
	AfiSourceSettings
	Rev        int          `json:"rev"`
	ReadScopes []string     `json:"read_scopes"`
	SyncedAt   time.Time    `json:"synced_at,omitzero"`
	Error      string       `json:"error,omitempty"`
	Mentions   []AfiMention `json:"mentions,omitempty"`
}

type AfiMention struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
}

type AfiCaptureSettings struct {
	Space    string `json:"space"`
	Date     string `json:"date"`
	Timezone string `json:"timezone"`
}

type AfiCapture struct {
	AfiCaptureSettings
	QuoteID string `json:"quote_id,omitempty"`
}

type AfiCaptureQuote struct {
	AfiCaptureSettings
	ID        string    `json:"quote_id"`
	Rev       int       `json:"rev"`
	PriceUSD  float64   `json:"price_usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

// AfiJobRef binds history to the Factory job store. State is the observed
// task state used for the historical count.
type AfiJobRef struct {
	Job        int    `json:"job"`
	Workstream string `json:"workstream"`
	State      string `json:"state"`
	Completed  bool   `json:"completed,omitempty"`
}

type AfiConnectionRequest struct {
	Space   string `json:"space"`
	Source  string `json:"source"`
	ID      string `json:"connection_id,omitempty"`
	Receipt string `json:"receipt,omitempty"`
}

type AfiConnection struct {
	ID         string   `json:"id,omitempty"`
	Rev        int      `json:"rev"`
	Ready      bool     `json:"ready"`
	Connected  bool     `json:"connected"`
	ReadScopes []string `json:"read_scopes"`
	// Account is the address the provider's own profile gives for this grant
	// (a Gmail row's mailbox), recorded at the last successful read and absent
	// until then.
	Account string `json:"account,omitempty"`
}

type AfiConnectStart struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
}

type AfiMailCounts struct {
	Total  int `json:"total"`
	Unread int `json:"unread"`
	// Today counts Inbox mail received today in the source's timezone, read
	// newest first from at most AfiMailTodayLimit messages; TodayCapped says
	// every one of them arrived today. Absent when the source has no timezone.
	Today       *int `json:"today,omitempty"`
	TodayCapped bool `json:"today_capped,omitempty"`
}

// AfiMailTodayLimit bounds the messages read to count today's mail.
const AfiMailTodayLimit = 100

type AfiCalendarEvent struct {
	ID       string    `json:"id"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Timezone string    `json:"timezone"`
	AllDay   bool      `json:"all_day,omitempty"`
	// Summary, Location, Attendees and Rooms are what the viewer's own
	// calendar says of the event, read live under the same read-only grant
	// and never stored. Each is absent when the calendar gives none: a busy
	// block on a shared calendar, or an event with no guests.
	Summary   string             `json:"summary,omitempty"`
	Location  string             `json:"location,omitempty"`
	Attendees []AfiEventAttendee `json:"attendees,omitempty"`
	Rooms     []string           `json:"rooms,omitempty"`
}

// AfiEventAttendee is one guest of a calendar event: the name the calendar
// shows (its display name, or the address when it has none), whether the
// guest is the viewer, and the guest's answer as the calendar records it
// (needsAction, declined, tentative or accepted).
type AfiEventAttendee struct {
	Name     string `json:"name"`
	Self     bool   `json:"self,omitempty"`
	Response string `json:"response,omitempty"`
}

// AfiEventAttendeesMost bounds the guests one event carries on the wire.
const AfiEventAttendeesMost = 50

type AfiSlackMatch struct {
	Channel   string `json:"channel"`
	Timestamp string `json:"timestamp"`
}
