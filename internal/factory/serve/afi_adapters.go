package serve

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var afiSlackFilter = regexp.MustCompile(`^[A-Za-z0-9_#@. -]{1,80}$`)

func (h *Handler) afiConfigureConnectedSource(w http.ResponseWriter, viewer string, rev int, body factory.AfiSourceSettings) {
	if len(body.Repositories) != 0 || len(body.MentionFilters) != 0 ||
		(body.Source != "slack" && len(body.SlackFilters) != 0) ||
		(body.Source != "calendar" && body.Source != "mail" && body.Timezone != "") ||
		len(body.SlackFilters) > 5 || (body.Source == "slack" && body.Watch && len(body.SlackFilters) == 0) {
		h.fail(w, 422, "use filters supported by this source")
		return
	}
	for _, filter := range body.SlackFilters {
		if !afiSlackFilter.MatchString(filter) || strings.TrimSpace(filter) == "" {
			h.fail(w, 422, "Slack filters are short search phrases")
			return
		}
	}
	if (body.Source == "calendar" && body.Watch) || (body.Source == "mail" && body.Timezone != "") {
		if _, err := time.LoadLocation(body.Timezone); err != nil || body.Timezone == "" || body.Timezone == "Local" {
			h.fail(w, 422, "choose an IANA timezone for calendar events")
			return
		}
	}
	body.SlackFilters = slices.Clone(body.SlackFilters)
	slices.Sort(body.SlackFilters)
	body.SlackFilters = slices.Compact(body.SlackFilters)
	_, ready := h.afiOAuthConfig(body.Source)
	out := factory.AfiSource{AfiSourceSettings: body, Rev: rev + 1}
	err := h.config.Store.EditAfi(viewer, func(state *store.AfiViewer) error {
		if state.Sources[body.Source].Rev != rev {
			return errAfiRevision
		}
		g := state.Connections[body.Source]
		if body.Watch && (!ready || g.ID == "" || g.ID != body.ConnectionID) {
			return errAfiGrant
		}
		if !body.Watch {
			out.ConnectionID = ""
		}
		connection := afiGrantView(g, ready)
		out.ReadScopes = connection.ReadScopes
		if state.Sources == nil {
			state.Sources = map[string]factory.AfiSource{}
		}
		state.Sources[body.Source] = out
		out.Connection = &connection
		return nil
	})
	h.afiGrantReply(w, out, err)
}

func (h *Handler) afiConnectedSource(r *http.Request, owner string, grant store.AfiSourceGrant, row *factory.AfiSource, snapshot bool) error {
	_, ready := h.afiOAuthConfig(row.Source)
	conn := afiGrantView(grant, ready)
	row.Connection = &conn
	switch {
	case !ready:
		row.Error = "the organization has not configured this source"
	case !conn.Connected:
		row.Error = "not connected"
	default:
		row.ReadScopes = conn.ReadScopes
		if snapshot && row.Watch && row.ConnectionID == conn.ID {
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			defer cancel()
			token, err := h.afiSourceAccess(ctx, owner, row.Source, grant)
			if err == nil {
				err = h.afiReadSource(ctx, token, row)
			}
			if err != nil {
				row.Error = errAfiSourceRead.Error()
			} else {
				row.SyncedAt, row.Error = h.clock(), ""
			}
			return h.recordAfiSourceRead(owner, *row)
		}
	}
	return nil
}

// Refresh is serialized so rotating credentials cannot be redeemed twice.
// The save checks the grant again so revoke and replacement win over refresh.
func (h *Handler) afiSourceAccess(ctx context.Context, owner, source string, want store.AfiSourceGrant) (string, error) {
	select {
	case h.afiRefresh <- struct{}{}:
		defer func() { <-h.afiRefresh }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	all, err := h.config.Store.AfiViewers()
	if err != nil {
		return "", err
	}
	grant := all[owner].Connections[source]
	if grant.ID == "" || grant.ID != want.ID || grant.Rev != want.Rev {
		return "", errAfiGrant
	}
	key, err := parseServerKey(h.config.AfiSources.Key)
	if err != nil {
		return "", errAfiGrant
	}
	defer wipe(key)
	token, err := grant.Open(key, owner, source)
	if err != nil {
		return "", errAfiGrant
	}
	if token.Expiry.IsZero() || h.clock().Add(30*time.Second).Before(token.Expiry) {
		return token.Access, nil
	}
	cfg, ok := h.afiOAuthConfig(source)
	if !ok || token.Refresh == "" {
		return "", errAfiGrant
	}
	fresh, _, err := h.afiExchange(ctx, cfg, source, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token.Refresh}}, grant.Scopes)
	if err != nil {
		return "", err
	}
	if fresh.Refresh == "" {
		fresh.Refresh = token.Refresh
	}
	if err := grant.Seal(key, owner, source, fresh); err != nil {
		return "", err
	}
	err = h.config.Store.EditAfi(owner, func(state *store.AfiViewer) error {
		cur := state.Connections[source]
		if cur.ID != want.ID || cur.Rev != want.Rev {
			return errAfiGrant
		}
		state.Connections[source] = grant
		return nil
	})
	if err != nil {
		return "", err
	}
	return fresh.Access, nil
}

func (h *Handler) afiSourceGET(ctx context.Context, endpoint, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errAfiSourceRead
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return h.afiSourceJSON(req, out)
}

func (h *Handler) afiReadSource(ctx context.Context, token string, row *factory.AfiSource) error {
	switch row.Source {
	case "mail":
		var counts struct {
			Total  *int `json:"messagesTotal"`
			Unread *int `json:"messagesUnread"`
		}
		err := h.afiSourceGET(ctx, "https://gmail.googleapis.com/gmail/v1/users/me/labels/INBOX?fields=messagesTotal,messagesUnread", token, &counts)
		if err != nil || counts.Total == nil || counts.Unread == nil {
			return errAfiSourceRead
		}
		row.Mail = &factory.AfiMailCounts{Total: *counts.Total, Unread: *counts.Unread}
		// The mailbox's address is Google's own answer for this grant; a
		// profile that cannot be read leaves the account unnamed and the counts
		// stand.
		var profile struct {
			Email string `json:"emailAddress"`
		}
		if h.afiSourceGET(ctx, "https://gmail.googleapis.com/gmail/v1/users/me/profile?fields=emailAddress", token, &profile) == nil && row.Connection != nil {
			if email := strings.TrimSpace(profile.Email); email != "" {
				row.Connection.Account = email
			}
		}
		if row.Timezone != "" {
			today, capped, err := h.afiMailToday(ctx, token, row.Timezone)
			if err != nil {
				return err
			}
			row.Mail.Today, row.Mail.TodayCapped = &today, capped
		}
		return nil
	case "slack":
		matches, err := h.afiSlackMatches(ctx, token, row.SlackFilters)
		row.Slack = matches
		return err
	case "calendar":
		events, err := h.afiCalendarEvents(ctx, token, row.Timezone)
		row.Calendar = events
		return err
	}
	return errAfiSourceRead
}

func (h *Handler) afiSlackMatches(ctx context.Context, token string, filters []string) ([]factory.AfiSlackMatch, error) {
	out := []factory.AfiSlackMatch{}
	seen := map[factory.AfiSlackMatch]bool{}
	for _, filter := range filters {
		query := url.Values{"query": {filter}, "count": {"50"}, "sort": {"timestamp"}, "sort_dir": {"desc"}}
		var result struct {
			OK       bool `json:"ok"`
			Messages struct {
				Matches []struct {
					Channel struct {
						ID string `json:"id"`
					} `json:"channel"`
					Timestamp string `json:"ts"`
				} `json:"matches"`
			} `json:"messages"`
		}
		if err := h.afiSourceGET(ctx, "https://slack.com/api/search.messages?"+query.Encode(), token, &result); err != nil || !result.OK {
			return nil, errAfiSourceRead
		}
		for _, match := range result.Messages.Matches {
			row := factory.AfiSlackMatch{Channel: match.Channel.ID, Timestamp: match.Timestamp}
			if row.Channel != "" && row.Timestamp != "" && !seen[row] {
				out = append(out, row)
				seen[row] = true
			}
		}
	}
	slices.SortFunc(out, func(a, b factory.AfiSlackMatch) int {
		if byTime := strings.Compare(b.Timestamp, a.Timestamp); byTime != 0 {
			return byTime
		}
		return strings.Compare(a.Channel, b.Channel)
	})
	return out, nil
}

// afiMailToday counts Inbox messages received today in zone. gmail.metadata
// cannot search, so it lists the newest Inbox ids and reads each one's
// internalDate, newest first, stopping at the first batch holding an older
// message; capped says all AfiMailTodayLimit were today's.
func (h *Handler) afiMailToday(ctx context.Context, token, zone string) (int, bool, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return 0, false, errAfiSourceRead
	}
	now := h.clock().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var list struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	query := url.Values{"labelIds": {"INBOX"}, "maxResults": {strconv.Itoa(factory.AfiMailTodayLimit)}, "fields": {"messages/id"}}
	if err := h.afiSourceGET(ctx, "https://gmail.googleapis.com/gmail/v1/users/me/messages?"+query.Encode(), token, &list); err != nil {
		return 0, false, errAfiSourceRead
	}
	const batch = 8
	count := 0
	for i := 0; i < len(list.Messages); i += batch {
		chunk := list.Messages[i:min(i+batch, len(list.Messages))]
		dates := make([]time.Time, len(chunk))
		errs := make([]error, len(chunk))
		var wg sync.WaitGroup
		for j, m := range chunk {
			wg.Go(func() {
				var got struct {
					Date string `json:"internalDate"`
				}
				errs[j] = h.afiSourceGET(ctx, "https://gmail.googleapis.com/gmail/v1/users/me/messages/"+url.PathEscape(m.ID)+"?format=minimal&fields=internalDate", token, &got)
				ms, err := strconv.ParseInt(got.Date, 10, 64)
				if errs[j] == nil && err != nil {
					errs[j] = errAfiSourceRead
				}
				dates[j] = time.UnixMilli(ms)
			})
		}
		wg.Wait()
		older := false
		for j := range chunk {
			if errs[j] != nil {
				return 0, false, errAfiSourceRead
			}
			if dates[j].Before(start) {
				older = true
			} else {
				count++
			}
		}
		if older {
			return count, false, nil
		}
	}
	return count, len(list.Messages) == factory.AfiMailTodayLimit, nil
}

type afiCalendarTime struct {
	DateTime string `json:"dateTime"`
	Date     string `json:"date"`
}

func (t afiCalendarTime) parse(loc *time.Location) (time.Time, error) {
	if t.DateTime != "" {
		at, err := time.Parse(time.RFC3339, t.DateTime)
		return at.In(loc), err
	}
	return time.ParseInLocation(time.DateOnly, t.Date, loc)
}

// afiCalendarGuest is one entry of an event's attendees as the calendar API
// returns it. A resource is a room or other bookable thing, not a person.
type afiCalendarGuest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Self        bool   `json:"self"`
	Resource    bool   `json:"resource"`
	Response    string `json:"responseStatus"`
}

// afiCalendarGuests splits an event's attendees into people and rooms, each
// named as the calendar names it. A guest with neither a name nor an address
// is left out rather than shown blank.
func afiCalendarGuests(guests []afiCalendarGuest) ([]factory.AfiEventAttendee, []string) {
	var people []factory.AfiEventAttendee
	var rooms []string
	for _, guest := range guests {
		name := strings.TrimSpace(guest.DisplayName)
		if name == "" {
			name = strings.TrimSpace(guest.Email)
		}
		switch {
		case name == "":
		case guest.Resource:
			rooms = append(rooms, name)
		case len(people) < factory.AfiEventAttendeesMost:
			people = append(people, factory.AfiEventAttendee{Name: name, Self: guest.Self, Response: guest.Response})
		}
	}
	return people, rooms
}

func (h *Handler) afiCalendarEvents(ctx context.Context, token, zone string) ([]factory.AfiCalendarEvent, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, errAfiSourceRead
	}
	now := h.clock().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	query := url.Values{
		"timeMin": {start.Format(time.RFC3339)}, "timeMax": {end.Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {"250"},
		"fields": {"timeZone,nextPageToken,items(id,summary,location,start(dateTime,date),end(dateTime,date),attendees(displayName,email,self,resource,responseStatus))"},
	}
	out := []factory.AfiCalendarEvent{}
	for page := 0; page < 4; page++ {
		var result struct {
			Next  string `json:"nextPageToken"`
			Zone  string `json:"timeZone"`
			Items []struct {
				ID        string             `json:"id"`
				Summary   string             `json:"summary"`
				Location  string             `json:"location"`
				Start     afiCalendarTime    `json:"start"`
				End       afiCalendarTime    `json:"end"`
				Attendees []afiCalendarGuest `json:"attendees"`
			} `json:"items"`
		}
		if err := h.afiSourceGET(ctx, "https://www.googleapis.com/calendar/v3/calendars/primary/events?"+query.Encode(), token, &result); err != nil {
			return nil, err
		}
		eventLoc := loc
		if apiLoc, err := time.LoadLocation(result.Zone); result.Zone != "" && result.Zone != "Local" && err == nil {
			eventLoc = apiLoc
		}
		for _, event := range result.Items {
			from, fromErr := event.Start.parse(eventLoc)
			to, toErr := event.End.parse(eventLoc)
			if event.ID != "" && fromErr == nil && toErr == nil && from.Before(end) && to.After(start) && !to.Before(from) {
				row := factory.AfiCalendarEvent{ID: event.ID, Start: from.In(loc), End: to.In(loc), Timezone: zone, AllDay: event.Start.Date != "",
					Summary: strings.TrimSpace(event.Summary), Location: strings.TrimSpace(event.Location)}
				row.Attendees, row.Rooms = afiCalendarGuests(event.Attendees)
				out = append(out, row)
			}
		}
		if result.Next == "" {
			return out, nil
		}
		query.Set("pageToken", result.Next)
	}
	return nil, errAfiSourceRead
}
