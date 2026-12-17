package factory

import (
	"strings"
	"testing"
)

func TestPublicationUsesFinalSummaryAndCommandScopedEvidence(t *testing.T) {
	it := Item{Kind: KindIssue, Num: 12, Title: "Merge retrieval", Stream: &Stream{Phases: []Phase{
		{Name: "write", Result: &StageResult{Output: "An obsolete partial implementation. All 50+ tests pass."}},
		{Name: "proof", Result: &StageResult{PublishSummary: []string{"Merge both retrieval sources and validate required warehouse settings."}, Notes: []string{`Command receipt: {"command":"go test -race ./retrieval","outcome":"passed"}`}, Tests: &TestCounts{Passed: 17}}},
	}}}
	body := PublishBody(it, "")
	if !strings.Contains(body, "Merge both retrieval sources") || !strings.Contains(body, "go test -race ./retrieval") || strings.Contains(body, "obsolete") || strings.Contains(body, "17 passed") || strings.Contains(body, "50+") {
		t.Fatal(body)
	}
}

// workFolderItem is the item of the public pull request that showed the
// runner's work folder: its proof ran in /data/codeaf/v3/factory/work/
// agentfield-1184, the folder WorkFolderName makes for it.
func workFolderItem() Item {
	return Item{
		ID: 21, Kind: KindIssue, Num: 1184, Repo: "Agent-Field/agentfield", Title: "Merge the SDK's AI tests",
		Stream: &Stream{Phases: []Phase{
			{Name: "write", Result: &StageResult{Output: "Added /data/codeaf/v3/factory/work/agentfield-1184/sdk/go/ai/x_test.go."}},
			{Name: "proof", Result: &StageResult{Notes: []string{
				`Command receipt: {"command":"cd /data/codeaf/v3/factory/work/agentfield-1184/sdk/go && go test ./...","outcome":"passed"}`,
				`Command receipt: {"command":"cd /data/codeaf/v3/factory/work/agentfield-1184 && make test","outcome":"passed"}`,
				`Command receipt: {"command":"cd /data/codeaf/v3/factory/work/agentfield-1184 && /usr/local/bin/go vet ./...","outcome":"passed"}`,
			}}},
		}},
		Proof: []Claim{{Text: "The tests in /data/codeaf/v3/factory/work/agentfield-1184/sdk/go/ai/x_test.go pass.", OK: true}},
	}
}

func TestPublicationNamesPathsRelativeToRepository(t *testing.T) {
	body := PublishBody(workFolderItem(), "")
	for _, want := range []string{"cd sdk/go && go test ./...", "sdk/go/ai/x_test.go", "`make test`", "`/usr/local/bin/go vet ./...`"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
	for _, folder := range []string{"/data/codeaf", "agentfield-1184/"} {
		if strings.Contains(body, folder) {
			t.Errorf("body still names the work folder (%q):\n%s", folder, body)
		}
	}
}

func TestRepoRelative(t *testing.T) {
	it := workFolderItem()
	if it.KeyRef() != "#1184" {
		t.Fatalf("KeyRef = %q, want #1184", it.KeyRef())
	}
	for _, tc := range []struct{ in, want string }{
		{"cd /data/codeaf/v3/factory/work/agentfield-1184/sdk/go && go test ./...", "cd sdk/go && go test ./..."},
		{"cd /data/codeaf/v3/factory/work/agentfield-1184 && make test", "make test"},
		{"cd /data/codeaf/v3/factory/work/agentfield-1184/ && make test", "make test"},
		{"ran in /data/codeaf/v3/factory/work/agentfield-1184/sdk/go/ai", "ran in sdk/go/ai"},
		{"the folder /data/codeaf/v3/factory/work/agentfield-1184 holds it", "the folder . holds it"},
		{"/usr/local/bin/go test ./...", "/usr/local/bin/go test ./..."},
		{"ls /data/codeaf/v3/factory/work/agentfield-11845 /x/agentfield-1184-old", "ls /data/codeaf/v3/factory/work/agentfield-11845 /x/agentfield-1184-old"},
		{"ended in /data/codeaf/v3/factory/work/agentfield-1184.", "ended in .."},
		{"cd /data/codeaf/v3/factory/work/agentfield-1185 && make test", "cd /data/codeaf/v3/factory/work/agentfield-1185 && make test"},
	} {
		if got := repoRelative(it, tc.in); got != tc.want {
			t.Errorf("repoRelative(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWorkFolderName(t *testing.T) {
	for _, tc := range []struct {
		it   Item
		want string
	}{
		{Item{Kind: KindIssue, Num: 1184, Repo: "Agent-Field/agentfield"}, "agentfield-1184"},
		{Item{Kind: KindPR, Num: 7, Repo: " Agent-Field/agentfield "}, "agentfield-7"},
		{Item{Kind: KindPR, Num: 7, Repo: ""}, "item-7"},
		{Item{ID: 9, Repo: "Agent-Field/agentfield"}, "agentfield-9"},
		{Item{Kind: KindCI, ID: 3, Repo: "Agent-Field/agentfield"}, "agentfield-ci-3"},
	} {
		if got := WorkFolderName(tc.it); got != tc.want {
			t.Errorf("WorkFolderName(%+v) = %q, want %q", tc.it, got, tc.want)
		}
	}
}

func TestAcceptedCheckKeepsItsRepositoryFolder(t *testing.T) {
	it := workFolderItem()
	for _, tc := range []struct{ in, want string }{
		{"'go' 'test' './...' (in /data/codeaf/v3/factory/work/agentfield-1184/examples/go_agent_nodes) · failed", "go test ./... (in examples/go_agent_nodes) · failed"},
		{"'go' 'test' './...' (in /data/codeaf/v3/factory/work/agentfield-1184) · failed", "go test ./... · failed"},
		{"'go' 'test' './...' (in /work/codeaf-1758) · failed", "go test ./... · failed"},
	} {
		if got := publicAccepted(it, tc.in); got != tc.want {
			t.Errorf("publicAccepted(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
