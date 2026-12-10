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
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const (
	planUsageSynopsis = "codeaf usage [--json]"
	planUsageHelp     = "usage: " + planUsageSynopsis
	zaiQuotaPath      = "/api/monitor/usage/quota/limit"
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

type quotaReader func(context.Context, *http.Client, modelsource.Connected) (*string, []quotaWindow, error)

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
		level, windows, err := read(context.Background(), client, service)
		result := planQuota{
			Provider: source.ID, Name: source.Name, Plan: door.ID, planName: door.Name,
			Level: level, Windows: windows, AsOf: time.Now().UTC().Truncate(time.Second),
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

func readZAIQuota(ctx context.Context, client *http.Client, service modelsource.Connected) (*string, []quotaWindow, error) {
	base, err := url.Parse(service.Address)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return nil, nil, errors.New("invalid quota endpoint")
	}
	endpoint := url.URL{Scheme: base.Scheme, Host: base.Host, Path: zaiQuotaPath}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, nil, errors.New("invalid quota endpoint")
	}
	request.Header.Set("Authorization", service.Key)
	request.Header.Set("User-Agent", provider.DirectUserAgent)
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, errors.New("quota request timed out")
		}
		return nil, nil, errors.New("quota request failed")
	}
	defer response.Body.Close()
	return parseZAIQuota(response.StatusCode, response.Body, service.Key)
}

type zaiLimit struct {
	Type          json.RawMessage
	Unit          json.RawMessage
	Number        json.RawMessage
	Percentage    json.RawMessage
	NextResetTime json.RawMessage
}

var errQuotaResponse = errors.New("invalid quota response")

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
		return nil, nil, errors.New(quotaRejection(code, quotaField(envelope.Msg), key))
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
