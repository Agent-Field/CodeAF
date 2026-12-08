package afiresult

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCausesOf(t *testing.T) {
	cases := []struct {
		name string
		tool string
		args string
		want []string
	}{
		{"gmail ids", "gmail_batch_modify", `{"message_ids":["18c2a","18c2b","18c2a"],"thread_id":"t9"}`,
			[]string{"mail:18c2a", "mail:18c2b", "mail:t9"}},
		{"mail single id", "mcp__mail__archive", `{"id":"m1"}`, []string{"mail:m1"}},
		{"calendar", "google_calendar_update_event", `{"eventId":"ev1","event_ids":["ev2"]}`,
			[]string{"calendar:ev2", "calendar:ev1"}},
		{"slack", "slack_add_reaction", `{"channel":"C01","ts":"1700.1"}`, []string{"slack:C01/1700.1"}},
		{"slack thread", "slack_reply", `{"channel":"C01","thread_ts":"1700.2","text":"hi"}`, []string{"slack:C01/1700.2"}},
		{"slack without ts", "slack_post", `{"channel":"C01","text":"hi"}`, nil},
		{"explicit cause", "task.add", `{"title":"Pay","cause":"mail:18c2a"}`, []string{"mail:18c2a"}},
		{"explicit causes validated", "task.add", `{"causes":["calendar:e1","nope","web:x"]}`, []string{"calendar:e1"}},
		{"factory job", "factory_job_cancel", `{"factory":"acme","job":42}`, []string{"job:acme/42"}},
		{"factory job string", "factory_job_retry", `{"factory":"acme","job":"7"}`, []string{"job:acme/7"}},
		{"unrelated id ignored", "task.update", `{"id":"t1"}`, nil},
		{"bad json", "gmail_send", `not json`, nil},
		{"invalid id dropped", "gmail_modify", `{"message_id":"a b"}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := CausesOf(c.tool, json.RawMessage(c.args))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("CausesOf = %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestCausesOfCap(t *testing.T) {
	ids := make([]string, 40)
	for i := range ids {
		ids[i] = fmt.Sprintf("%q", fmt.Sprintf("m%d", i))
	}
	got := CausesOf("gmail_modify", json.RawMessage(`{"ids":[`+strings.Join(ids, ",")+`]}`))
	if len(got) != 32 {
		t.Fatalf("causes = %d, want 32", len(got))
	}
}

func TestActingLeavesOutReadsAndTheHarnessTools(t *testing.T) {
	for _, tool := range []string{"gmail_archive", "work_task_add", "google__calendar_create_event", "automation_report"} {
		if !Acting(tool) {
			t.Errorf("Acting(%q) = false, want true", tool)
		}
	}
	for _, tool := range []string{"", "gmail_list_labels", "work_tasks_get", "bash", "Bash", "read", "glob", "grep", "edit", "write", "webfetch", "websearch", "apply_patch"} {
		if Acting(tool) {
			t.Errorf("Acting(%q) = true: a read or the harness's own tool is never a result", tool)
		}
	}
}
