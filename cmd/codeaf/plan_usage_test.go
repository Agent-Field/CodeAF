package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const fakeQuotaKey = "fixture-zai-quota-secret-3268"

const quotaFixture = `{"code":200,"success":true,"data":{"level":"pro","limits":[
	{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12.5,"nextResetTime":1796929200000},
	{"type":"CREDIT_LIMIT","unit":6,"number":1,"percentage":40,"nextResetTime":1797206400000},
	{"type":"TIME_LIMIT","percentage":3}
]}}`

func TestZAIQuotaParser(t *testing.T) {
	for _, tc := range []struct {
		name, payload, level, want, err string
		status                          int
	}{
		{name: "legacy five hour", payload: `{"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":0}]}}`, want: "five_hour 0"},
		{name: "weekly precedes five hour", payload: `{"data":{"limits":[{"type":"TOKENS_LIMIT","unit":"6","number":1,"percentage":"40"},{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12.5}]}}`, want: "weekly 40, five_hour 12.5"},
		{name: "credit and tool windows", payload: quotaFixture, level: "pro", want: "five_hour 12.5, weekly 40, monthly_tools 3"},
		{name: "unknown windows and clamped readings", payload: `{"data":{"limits":[{"type":"BURST","unit":"day","number":2,"percentage":120},{"type":"TOKENS_LIMIT","unit":3,"number":2,"percentage":-1}]}}`, want: "other:BURST:day:2 100, other:TOKENS_LIMIT:3:2 0"},
		{name: "missing window metadata", payload: `{"data":{"limits":[{"percentage":50}]}}`, want: "other::: 50"},
		{name: "missing windows", payload: `{"data":{}}`, err: "invalid quota response"},
		{name: "missing percentage", payload: `{"data":{"limits":[{"type":"TIME_LIMIT"}]}}`, err: "invalid quota response"},
		{name: "empty windows", payload: `{"data":{"level":null,"limits":[]}}`},
		{name: "malformed JSON", payload: `{"data":`, err: "invalid quota response"},
		{name: "error envelope", payload: `{"code":401,"success":false,"msg":"` + fakeQuotaKey + `"}`, err: "provider rejected the quota request (401: [redacted])"},
		{name: "provider code and message", payload: `{"code":1001,"success":false,"msg":"Authorization Token Missing"}`, err: "provider rejected the quota request (1001: Authorization Token Missing)"},
		{name: "non-200", status: 401, payload: fakeQuotaKey, err: "HTTP 401"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := tc.status
			if status == 0 {
				status = http.StatusOK
			}
			level, windows, err := parseZAIQuota(status, strings.NewReader(tc.payload), fakeQuotaKey)
			if tc.err != "" {
				if err == nil || err.Error() != tc.err || len(windows) != 0 {
					t.Fatalf("parse = %v, %v", windows, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.level == "" && level != nil || tc.level != "" && (level == nil || *level != tc.level) {
				t.Fatal("wrong plan level")
			}
			var got []string
			for _, w := range windows {
				got = append(got, fmt.Sprintf("%s %g", w.Kind, w.UsedPercent))
			}
			if line := strings.Join(got, ", "); line != tc.want {
				t.Fatalf("windows = %q, want %q", line, tc.want)
			}
		})
	}
}

// The subprocess runs the real command. This transport forwards its one
// request to a test server while retaining the original host for assertion.
type quotaTestTransport struct {
	server *url.URL
	direct *http.Transport
}

func (tr quotaTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("X-Test-Quota-Host", copy.URL.Host)
	copy.URL.Scheme, copy.URL.Host = tr.server.Scheme, tr.server.Host
	copy.Host = tr.server.Host
	return tr.direct.RoundTrip(copy)
}

func TestRunUsageSubprocess(t *testing.T) {
	server := os.Getenv("CODEAF_TEST_QUOTA_SERVER")
	if server == "" {
		return
	}
	target, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	// The package's test startup clears inherited profile overrides.
	t.Setenv(config.ProfileDirEnv, os.Getenv("CODEAF_TEST_QUOTA_PROFILE"))
	http.DefaultTransport = quotaTestTransport{server: target, direct: &http.Transport{}}
	os.Args = append([]string{"codeaf", "usage"}, os.Args[slices.Index(os.Args, "--")+1:]...)
	main()
}

func TestUsageCommandReadsOneQuotaAndKeepsTheKeyPrivate(t *testing.T) {
	for _, tc := range []struct {
		name, region, door, host, body, args, want string
		status                                     int
	}{
		{"international JSON", "intl", "coding-plan", "api.z.ai", quotaFixture, "--json", `"kind":"weekly","usedPercent":40,"resetsAt":"2026-12-14T00:00:00Z"`, 200},
		{"China human", "cn", "coding-plan", "open.bigmodel.cn", quotaFixture, "", "z-ai coding plan · monthly tools 3% used", 200},
		{"with denied authentication", "intl", "coding-plan", "api.z.ai", fakeQuotaKey, "--json", `"windows":[],"error":"HTTP 401"`, 401},
		{"with redirect", "intl", "coding-plan", "api.z.ai", fakeQuotaKey, "--json", `"windows":[],"error":"HTTP 307"`, 307},
		{"with reflected fields", "intl", "coding-plan", "api.z.ai", `{"data":{"level":"` + fakeQuotaKey + `","limits":[{"type":"` + fakeQuotaKey + `","unit":"` + fakeQuotaKey + `","percentage":10}]}}`, "--json", `"level":"[redacted]"`, 200},
		{"pay as you go", "intl", "metered", "", "", "--json", `{"providers":[]}`, 0},
		{"no connected provider", "", "", "", "", "--json", `{"providers":[]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.status == 0 {
					t.Error("unexpected quota request")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				if r.URL.Path != "/api/monitor/usage/quota/limit" || r.URL.RawQuery != "" || r.Method != http.MethodGet {
					t.Error("wrong quota request")
				}
				if r.Header.Get("Authorization") != fakeQuotaKey {
					t.Error("quota request did not send raw authorization")
				}
				if r.Header.Get("X-Test-Quota-Host") != tc.host || r.UserAgent() != provider.DirectUserAgent {
					t.Error("wrong region or user agent")
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/second-request")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			dir := t.TempDir()
			var before []byte
			path := config.BudgetConfigPath(dir)
			if tc.door != "" {
				before = fmt.Appendf(nil, `{"model_sources":[{"id":"z-ai","written":"z-ai-direct","region":%q,"door":%q,"key":%q}]}`, tc.region, tc.door, fakeQuotaKey)
				if err := os.WriteFile(path, before, 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-test.run=^TestRunUsageSubprocess$", "--"}
			cmd := exec.CommandContext(t.Context(), os.Args[0], append(args, strings.Fields(tc.args)...)...)
			cmd.Env = []string{"HOME=" + dir, "CODEAF_HOME=" + dir, "CODEAF_TEST_QUOTA_PROFILE=" + dir, "CODEAF_TEST_QUOTA_SERVER=" + server.URL}
			output, err := cmd.CombinedOutput()
			if bytes.Contains(output, []byte(fakeQuotaKey)) {
				t.Fatal("the command disclosed the fake credential")
			}
			if err != nil || !strings.Contains(string(output), tc.want) {
				t.Fatalf("usage output = %s, error = %v", output, err)
			}
			if tc.host != "" && calls.Load() != 1 || tc.host == "" && calls.Load() != 0 {
				t.Fatalf("quota requests = %d", calls.Load())
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) > 1 {
				t.Fatal("usage changed the profile directory")
			}
			if before != nil {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("usage rewrote the saved connection")
				}
			}
			if tc.name == "international JSON" {
				t.Logf("sample usage output: %s", output)
			}
		})
	}
}

const teamQuotaFixture = `{"code":200,"msg":"Operation successful","data":{"limits":[
	{"type":"CREDIT_LIMIT","unit":3,"number":5,"usage":15000,"currentValue":136,"remaining":14863,"percentage":1,"nextResetTime":1796937737930},
	{"type":"CREDIT_LIMIT","unit":6,"number":1,"usage":66000,"currentValue":136,"remaining":65863,"percentage":1,"nextResetTime":1796943772984}
],"level":"pro"},"success":true}`

func teamCustomerFixture(teamProjects ...string) string {
	projects := []string{`{"projectId":"proj_fixture-personal","organizationId":"org-fixture-personal","projectType":1,"status":"active"}`}
	for _, id := range teamProjects {
		projects = append(projects, fmt.Sprintf(`{"projectId":%q,"projectType":2,"status":"ACTIVE"}`, id))
	}
	projects = append(projects, `{"projectId":"proj_fixture-closed","organizationId":"org-fixture-team","projectType":2,"status":"disabled"}`)
	return `{"code":200,"success":true,"data":{"organizations":[{"organizationId":"org-fixture-team","projects":[` + strings.Join(projects, ",") + `]}]}}`
}

func TestUsageCommandReadsATeamPlanSeat(t *testing.T) {
	reset := func(millis int64) string { return time.UnixMilli(millis).UTC().Format(time.RFC3339Nano) }
	for _, tc := range []struct {
		name, customer, project, args string
		env, want                     []string
		calls                         int32
	}{
		{name: "one seat JSON", customer: teamCustomerFixture("proj_fixture-seat-1"), project: "proj_fixture-seat-1", args: "--json", calls: 3, want: []string{
			`"plan":"team-coding-plan"`, `"level":"pro"`,
			`"kind":"five_hour","usedPercent":0.9,"resetsAt":"` + reset(1796937737930) + `"`,
			`"kind":"weekly","usedPercent":0.2,"resetsAt":"` + reset(1796943772984) + `"`,
		}},
		{name: "one seat human", customer: teamCustomerFixture("proj_fixture-seat-1"), project: "proj_fixture-seat-1", calls: 3, want: []string{"z-ai team plan · weekly 0.2% used"}},
		{name: "several seats", customer: teamCustomerFixture("proj_fixture-seat-1", "proj_fixture-seat-2"), args: "--json", calls: 2, want: []string{
			`"plan":"coding-plan"`, `"error":"several Z.ai team seats; set CODEAF_ZAI_ORGANIZATION and CODEAF_ZAI_PROJECT"`,
		}},
		{name: "environment picks a seat", customer: teamCustomerFixture("proj_fixture-seat-1", "proj_fixture-seat-2"), project: "proj_fixture-seat-2", args: "--json", calls: 2,
			env: []string{"CODEAF_ZAI_ORGANIZATION=org-fixture-team", "CODEAF_ZAI_PROJECT=proj_fixture-seat-2"}, want: []string{`"plan":"team-coding-plan"`, `"usedPercent":0.2`}},
		{name: "no team seat", customer: teamCustomerFixture(), args: "--json", calls: 2, want: []string{
			`"error":"provider rejected the quota request (500: no coding plan for this user)"`,
		}},
		{name: "account lookup fails", customer: `{"code":401,"success":false}`, args: "--json", calls: 2, want: []string{
			`"error":"provider rejected the quota request (500: no coding plan for this user)"`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != fakeQuotaKey || r.UserAgent() != provider.DirectUserAgent || r.Method != http.MethodGet {
					t.Error("wrong credentials, user agent or method")
				}
				organization, project := r.Header.Get("bigmodel-organization"), r.Header.Get("bigmodel-project")
				switch {
				case r.URL.Path == "/api/monitor/usage/quota/limit" && r.URL.RawQuery == "":
					if organization != "" || project != "" {
						t.Error("the personal request named a seat")
					}
					io.WriteString(w, `{"code":500,"msg":"no coding plan for this user","success":false}`)
				case r.URL.Path == "/api/biz/customer/getCustomerInfo":
					io.WriteString(w, tc.customer)
				case r.URL.Path == "/api/monitor/usage/quota/limit" && r.URL.RawQuery == "type=2":
					if organization != "org-fixture-team" || project != tc.project {
						t.Errorf("team request named %q/%q", organization, project)
					}
					io.WriteString(w, teamQuotaFixture)
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			saved := fmt.Appendf(nil, `{"model_sources":[{"id":"z-ai","written":"z-ai-direct","region":"intl","door":"coding-plan","key":%q}]}`, fakeQuotaKey)
			if err := os.WriteFile(config.BudgetConfigPath(dir), saved, 0600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"-test.run=^TestRunUsageSubprocess$", "--"}, strings.Fields(tc.args)...)
			cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
			cmd.Env = append([]string{"HOME=" + dir, "CODEAF_HOME=" + dir, "CODEAF_TEST_QUOTA_PROFILE=" + dir, "CODEAF_TEST_QUOTA_SERVER=" + server.URL}, tc.env...)
			output, err := cmd.CombinedOutput()
			for _, secret := range []string{fakeQuotaKey, "org-fixture", "proj_fixture"} {
				if bytes.Contains(output, []byte(secret)) {
					t.Fatalf("the command disclosed %s: %s", secret, output)
				}
			}
			if err != nil {
				t.Fatalf("usage output = %s, error = %v", output, err)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(output), want) {
					t.Fatalf("usage output = %s, want %s", output, want)
				}
			}
			if calls.Load() != tc.calls {
				t.Fatalf("requests = %d, want %d", calls.Load(), tc.calls)
			}
		})
	}
}

func TestZAIQuotaPrefersExactCounts(t *testing.T) {
	_, windows, err := parseZAIQuota(http.StatusOK, strings.NewReader(teamQuotaFixture), fakeQuotaKey)
	if err != nil || len(windows) != 2 || windows[0].UsedPercent != 0.9 || windows[1].UsedPercent != 0.2 {
		t.Fatalf("windows = %+v, %v", windows, err)
	}
	_, windows, err = parseZAIQuota(http.StatusOK, strings.NewReader(`{"data":{"limits":[{"type":"TIME_LIMIT","usage":0,"currentValue":5,"percentage":7}]}}`), fakeQuotaKey)
	if err != nil || len(windows) != 1 || windows[0].UsedPercent != 7 {
		t.Fatalf("zero total should keep percentage: %+v, %v", windows, err)
	}
}
