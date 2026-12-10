package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const (
	planUsageSynopsis = "codeaf usage [--json]"
	planUsageHelp     = "usage: " + planUsageSynopsis
	zaiQuotaPath      = "/api/monitor/usage/quota/limit"
	zaiCustomerPath   = "/api/biz/customer/getCustomerInfo"
	zaiTeamPlan       = "team-coding-plan"
	zaiTeamPlanName   = "team plan"
	zaiOrgEnv         = "CODEAF_ZAI_ORGANIZATION"
	zaiProjectEnv     = "CODEAF_ZAI_PROJECT"
	maxCustomerBytes  = 256 << 10
	maxSeatScan       = 64
	quotaTimeout      = 10 * time.Second
	maxQuotaBytes     = 1 << 20

	quotaFiveHour     = "five_hour"
	quotaWeekly       = "weekly"
	quotaMonthlyTools = "monthly_tools"
)

type planQuota struct {
	Provider string        `json:"provider"`
	Name     string        `json:"name"`
	Plan     string        `json:"plan"`
	Level    *string       `json:"level"`
	AsOf     time.Time     `json:"asOf"`
	Windows  []quotaWindow `json:"windows"`
	Error    *string       `json:"error"`
	planName string
}

type quotaWindow struct {
	Kind        string     `json:"kind"`
	UsedPercent float64    `json:"usedPercent"`
	ResetsAt    *time.Time `json:"resetsAt"`
}

// quotaReading is one provider's answer. An empty plan keeps the
// connection's own plan name.
type quotaReading struct {
	plan, planName string
	level          *string
	windows        []quotaWindow
}

type quotaReader func(context.Context, *http.Client, modelsource.Connected) (quotaReading, error)

type quotaConnection struct{ provider, door string }

var planQuotaReaders = map[quotaConnection]quotaReader{
	{"z-ai", "coding-plan"}: readZAIQuota,
}

func planUsageMain(args []string, out, stderr io.Writer) int {
	jsonOutput := false
	switch {
	case len(args) == 0:
	case len(args) == 1 && args[0] == "--json":
		jsonOutput = true
	case len(args) == 1 && askedForHelp(args):
		fmt.Fprintln(out, planUsageHelp)
		return 0
	default:
		fmt.Fprintln(stderr, planUsageHelp)
		return 1
	}
	profile := config.ProfileDir()
	sources := config.ResolveSources(profile, config.APIKeyAt(profile), config.DefaultBaseURL)
	client := &http.Client{
		Timeout: quotaTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	report := struct {
		Providers []planQuota `json:"providers"`
	}{Providers: []planQuota{}}
	seen := map[string]bool{}
	for _, service := range sources.All() {
		source, door := service.Source, service.Door
		read := planQuotaReaders[quotaConnection{source.ID, door.ID}]
		if read == nil || seen[source.ID] || !service.HasCredentials() {
			continue
		}
		seen[source.ID] = true
		reading, err := read(context.Background(), client, service)
		result := planQuota{
			Provider: source.ID, Name: source.Name, Plan: door.ID, planName: door.Name,
			Level: reading.level, Windows: reading.windows, AsOf: time.Now().UTC().Truncate(time.Second),
		}
		if reading.plan != "" {
			result.Plan, result.planName = reading.plan, reading.planName
		}
		if err != nil {
			message := quotaRedact(err.Error(), service.Key)
			result.Level, result.Windows, result.Error = nil, []quotaWindow{}, &message
		}
		if result.Windows == nil {
			result.Windows = []quotaWindow{}
		}
		report.Providers = append(report.Providers, result)
	}
	var err error
	if jsonOutput {
		err = json.NewEncoder(out).Encode(report)
	} else {
		err = writePlanUsage(out, report.Providers)
	}
	if err != nil {
		fmt.Fprintln(stderr, "could not write plan usage")
		return 1
	}
	return 0
}

func writePlanUsage(out io.Writer, quotas []planQuota) error {
	if len(quotas) == 0 {
		_, err := fmt.Fprintln(out, "No connected provider reports plan quota.")
		return err
	}
	for _, q := range quotas {
		name := q.Provider + " " + q.planName
		if len(q.Windows) == 0 {
			text := "no quota windows reported"
			if q.Error != nil {
				text = *q.Error
			}
			if _, err := fmt.Fprintf(out, "%s · %s\n", name, text); err != nil {
				return err
			}
		}
		for _, window := range q.Windows {
			label := window.Kind
			switch label {
			case quotaFiveHour:
				label = "5-hour"
			case quotaMonthlyTools:
				label = "monthly tools"
			default:
				label = strings.Map(func(r rune) rune {
					if unicode.IsControl(r) {
						return ' '
					}
					return r
				}, label)
			}
			reset := ""
			if window.ResetsAt != nil {
				reset = " · " + quotaResetText(window.ResetsAt.Sub(q.AsOf))
			}
			if _, err := fmt.Fprintf(out, "%s · %s %g%% used%s\n", name, label, window.UsedPercent, reset); err != nil {
				return err
			}
		}
	}
	return nil
}

func quotaResetText(left time.Duration) string {
	if left <= 0 {
		return "resets now"
	}
	hours, minutes := int(left/time.Hour), int(left%time.Hour/time.Minute)
	switch {
	case hours >= 24:
		return fmt.Sprintf("resets in %dd %dh", hours/24, hours%24)
	case hours > 0:
		return fmt.Sprintf("resets in %dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("resets in %dm", minutes)
	default:
		return "resets in <1m"
	}
}

func readZAIQuota(ctx context.Context, client *http.Client, service modelsource.Connected) (quotaReading, error) {
	base, err := url.Parse(service.Address)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return quotaReading{}, errors.New("invalid quota endpoint")
	}
	quota := url.URL{Scheme: base.Scheme, Host: base.Host, Path: zaiQuotaPath}
	level, windows, err := getZAIQuota(ctx, client, quota, service.Key, nil)
	var refused *quotaRefusal
	if err == nil || !errors.As(err, &refused) {
		return quotaReading{level: level, windows: windows}, err
	}
	// A Team Plan seat has no personal plan. Its quota is read per
	// organization and project, which the account lists.
	customer := url.URL{Scheme: base.Scheme, Host: base.Host, Path: zaiCustomerPath}
	seat, err2 := zaiTeamSeat(ctx, client, customer, service.Key)
	if err2 != nil {
		return quotaReading{}, err2
	}
	if seat == nil {
		return quotaReading{}, err
	}
	quota.RawQuery = "type=2"
	level, windows, err = getZAIQuota(ctx, client, quota, service.Key, seat)
	if err != nil {
		return quotaReading{}, errors.New(seat.redact(err.Error()))
	}
	if level != nil {
		value := seat.redact(*level)
		level = &value
	}
	for i := range windows {
		windows[i].Kind = seat.redact(windows[i].Kind)
	}
	return quotaReading{plan: zaiTeamPlan, planName: zaiTeamPlanName, level: level, windows: windows}, nil
}

func getZAIQuota(ctx context.Context, client *http.Client, endpoint url.URL, key string, seat *zaiSeat) (*string, []quotaWindow, error) {
	response, err := zaiGet(ctx, client, endpoint, key, seat)
	if err != nil {
		return nil, nil, err
	}
	defer response.Body.Close()
	return parseZAIQuota(response.StatusCode, response.Body, key)
}

func zaiGet(ctx context.Context, client *http.Client, endpoint url.URL, key string, seat *zaiSeat) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("invalid quota endpoint")
	}
	request.Header.Set("Authorization", key)
	request.Header.Set("User-Agent", provider.DirectUserAgent)
	request.Header.Set("Accept", "application/json")
	if seat != nil {
		request.Header.Set("bigmodel-organization", seat.organization)
		request.Header.Set("bigmodel-project", seat.project)
	}
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("quota request timed out")
		}
		return nil, errors.New("quota request failed")
	}
	return response, nil
}

// zaiSeat names one Team Plan seat. Its IDs never appear in output.
type zaiSeat struct{ organization, project string }

func (s *zaiSeat) redact(value string) string {
	value = strings.ReplaceAll(value, s.organization, "[organization]")
	return strings.ReplaceAll(value, s.project, "[project]")
}

// zaiTeamSeat finds the key's one active Team Plan seat. The environment
// chooses when the account has several. A failed lookup is no seat, so the
// caller keeps the personal plan's own answer.
func zaiTeamSeat(ctx context.Context, client *http.Client, endpoint url.URL, key string) (*zaiSeat, error) {
	organization, project := strings.TrimSpace(env.Get(zaiOrgEnv)), strings.TrimSpace(env.Get(zaiProjectEnv))
	if organization != "" && project != "" {
		if !zaiSeatID(organization) || !zaiSeatID(project) {
			return nil, errors.New("invalid " + zaiOrgEnv + " or " + zaiProjectEnv)
		}
		return &zaiSeat{organization, project}, nil
	}
	response, err := zaiGet(ctx, client, endpoint, key, nil)
	if err != nil {
		return nil, nil
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxCustomerBytes+1))
	if err != nil || len(raw) > maxCustomerBytes {
		return nil, nil
	}
	var info struct {
		Data *struct {
			Organizations []struct {
				OrganizationID json.RawMessage `json:"organizationId"`
				Projects       []struct {
					ProjectID      json.RawMessage `json:"projectId"`
					OrganizationID json.RawMessage `json:"organizationId"`
					ProjectType    json.RawMessage `json:"projectType"`
					Status         json.RawMessage `json:"status"`
				} `json:"projects"`
			} `json:"organizations"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &info) != nil || info.Data == nil {
		return nil, nil
	}
	var seats []zaiSeat
	organizations := info.Data.Organizations
	for _, org := range organizations[:min(len(organizations), maxSeatScan)] {
		for _, p := range org.Projects[:min(len(org.Projects), maxSeatScan)] {
			status := quotaField(p.Status)
			if quotaField(p.ProjectType) != "2" || (status != "" && !strings.EqualFold(status, "active")) {
				continue
			}
			seat := zaiSeat{organization: quotaField(p.OrganizationID), project: quotaField(p.ProjectID)}
			if seat.organization == "" {
				seat.organization = quotaField(org.OrganizationID)
			}
			if zaiSeatID(seat.organization) && zaiSeatID(seat.project) && !slices.Contains(seats, seat) {
				seats = append(seats, seat)
			}
		}
	}
	switch len(seats) {
	case 0:
		return nil, nil
	case 1:
		return &seats[0], nil
	}
	return nil, errors.New("several Z.ai team seats; set " + zaiOrgEnv + " and " + zaiProjectEnv)
}

func zaiSeatID(id string) bool {
	if id == "" || len(id) > 256 {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] <= ' ' || id[i] > '~' {
			return false
		}
	}
	return true
}

type zaiLimit struct {
	Type          json.RawMessage
	Usage         json.RawMessage
	CurrentValue  json.RawMessage
	Unit          json.RawMessage
	Number        json.RawMessage
	Percentage    json.RawMessage
	NextResetTime json.RawMessage
}

var errQuotaResponse = errors.New("invalid quota response")

// quotaRefusal is the provider answering with a business failure, as
// opposed to a transport or HTTP failure.
type quotaRefusal struct{ message string }

func (r *quotaRefusal) Error() string { return r.message }

func parseZAIQuota(status int, body io.Reader, key string) (*string, []quotaWindow, error) {
	if status != http.StatusOK {
		return nil, nil, fmt.Errorf("HTTP %d", status)
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxQuotaBytes+1))
	if err != nil || len(raw) > maxQuotaBytes {
		return nil, nil, errQuotaResponse
	}
	var envelope struct {
		Code    json.RawMessage
		Msg     json.RawMessage
		Success *bool
		Error   json.RawMessage
		Data    *struct {
			Level  json.RawMessage
			Limits *[]zaiLimit
		}
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, nil, errQuotaResponse
	}
	code := quotaField(envelope.Code)
	if (envelope.Success != nil && !*envelope.Success) ||
		(len(envelope.Error) != 0 && string(envelope.Error) != "null") ||
		(code != "" && code != "200" && code != "0") {
		return nil, nil, &quotaRefusal{quotaRejection(code, quotaField(envelope.Msg), key)}
	}
	if envelope.Data == nil || envelope.Data.Limits == nil {
		return nil, nil, errQuotaResponse
	}
	limits := *envelope.Data.Limits
	tokenWindows := 0
	for _, limit := range limits {
		switch quotaField(limit.Type) {
		case "TOKENS_LIMIT", "CREDIT_LIMIT":
			tokenWindows++
		}
	}
	windows := make([]quotaWindow, 0, len(limits))
	for _, limit := range limits {
		percent, err := strconv.ParseFloat(quotaField(limit.Percentage), 64)
		if exact, ok := zaiExactPercent(limit); ok {
			percent, err = exact, nil
		}
		if err != nil || math.IsNaN(percent) || math.IsInf(percent, 0) {
			return nil, nil, errQuotaResponse
		}
		w := quotaWindow{
			Kind:        quotaRedact(zaiWindowKind(limit, tokenWindows), key),
			UsedPercent: min(100, max(0, percent)),
		}
		if millis, err := strconv.ParseInt(quotaField(limit.NextResetTime), 10, 64); err == nil && millis > 0 {
			if reset := time.UnixMilli(millis).UTC(); reset.Year() <= 9999 {
				w.ResetsAt = &reset
			}
		}
		windows = append(windows, w)
	}
	var level *string
	if value := quotaRedact(quotaField(envelope.Data.Level), key); value != "" {
		level = &value
	}
	return level, windows, nil
}

// zaiExactPercent reads the share from the window's own counts. Team
// seats round percentage to a whole number: 136 of 15000 reads as 1.
func zaiExactPercent(limit zaiLimit) (float64, bool) {
	total, err := strconv.ParseFloat(quotaField(limit.Usage), 64)
	if err != nil || !(total > 0) || math.IsInf(total, 0) {
		return 0, false
	}
	used, err := strconv.ParseFloat(quotaField(limit.CurrentValue), 64)
	if err != nil || math.IsNaN(used) || math.IsInf(used, 0) {
		return 0, false
	}
	return math.Round(used/total*1000) / 10, true
}

func zaiWindowKind(limit zaiLimit, tokenWindows int) string {
	kind, unit, number := quotaField(limit.Type), quotaField(limit.Unit), quotaField(limit.Number)
	switch kind {
	case "TIME_LIMIT":
		return quotaMonthlyTools
	case "TOKENS_LIMIT", "CREDIT_LIMIT":
		// The legacy reading can omit the window descriptor. Only infer its
		// length when it is the sole TOKENS_LIMIT or CREDIT_LIMIT.
		switch {
		case unit == "3" && number == "5", tokenWindows == 1 && unit == "" && number == "":
			return quotaFiveHour
		case unit == "6" && number == "1":
			return quotaWeekly
		}
	}
	return "other:" + kind + ":" + unit + ":" + number
}

func quotaField(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		return strings.TrimSpace(value)
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return string(number)
	}
	return ""
}

// quotaRejection names the provider's own code and message so a refused
// request can be acted on. The key never appears in it.
func quotaRejection(code, message, key string) string {
	text := "provider rejected the quota request"
	code = quotaRedact(strings.TrimSpace(code), key)
	message = quotaRedact(strings.TrimSpace(message), key)
	if len(message) > 160 {
		message = message[:160]
	}
	switch {
	case code != "" && message != "":
		return text + " (" + code + ": " + message + ")"
	case code != "":
		return text + " (" + code + ")"
	case message != "":
		return text + " (" + message + ")"
	}
	return text
}

func quotaRedact(value, key string) string {
	if key != "" {
		return strings.ReplaceAll(value, key, "[redacted]")
	}
	return value
}
