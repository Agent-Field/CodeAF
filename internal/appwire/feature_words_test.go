package appwire

import (
	"encoding/json"
	"slices"
	"testing"
)

// EACH CAPABILITY THE DESK OFFERS ON AN ORGANIZATION HAS ITS OWN WORD, said
// by an engine that carries organization requests and by no other. The words
// are the desk's: it reads them from hello before it calls the methods.
func TestOrgActivityAppearanceResourceAndCanvasCommandAreAnnounced(t *testing.T) {
	said := func(e Engine) []string {
		hello := Hello{}
		for _, with := range []func(Hello, Engine) Hello{
			withFactoryOrgActivityFeature, withFactoryOrgProfileAppearanceFeature, withFactoryOrgAccessFeature, withFactoryOrgCanvasFeature,
		} {
			hello = with(hello, e)
		}
		return hello.Features
	}
	words := map[string][]string{
		"org_activity":           {"factory.org_activity", "factory.org_activity_update"},
		"org_profile_appearance": {"factory.org_profile_appearance", "factory.org_profile_appearance_set"},
		"org_resource":           {"factory.org_resource"},
		"org_access_batch":       {"factory.org_access_batch"},
		"org_access_exact":       {"factory.org_access_batch"},
		"org_access_batch_large": {"factory.org_access_batch"},
		"org_shares_expect":      {"factory.org_workstream_shares", "factory.org_canvas_shares"},
		"org_canvas_command":     {"factory.org_canvas_command"},
		"org_canvas_reply":       {"factory.org_canvas_command"},
		"org_access":             {"factory.org_policy", "factory.org_policy_set", "factory.org_grant_preview"},
	}
	org := said(&orgAccessEngine{})
	for word, served := range words {
		if !slices.Contains(org, word) {
			t.Errorf("an engine that carries organization requests did not say %q: %v", word, org)
		}
		for _, method := range served {
			if _, ok := methods[method]; !ok {
				t.Errorf("%q is said for %s, which the wire does not serve", word, method)
			}
		}
	}
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		got := said(e)
		for word := range words {
			if slices.Contains(got, word) {
				t.Errorf("%T said %q", e, word)
			}
		}
		if _, err := methods["factory.org_activity"].call(e, json.RawMessage(`{"connection":"c1"}`)); wireCode(t, err) != CodeUnknownMethod {
			t.Errorf("%T answered factory.org_activity: %v", e, err)
		}
	}
}

// hostedListEngine lists hosted chats and nothing more.
type hostedListEngine struct{ fakeEngine }

func (*hostedListEngine) HostedList(string) (HostedListResult, error) { return HostedListResult{}, nil }

// hostedDoorsEngine also keeps a hosted chat's files and names its doors.
type hostedDoorsEngine struct {
	hostedListEngine
	doors []string
}

func (*hostedDoorsEngine) HostedFiles(HostedFileAsk) (HostedFileResult, error) {
	return HostedFileResult{}, nil
}
func (e *hostedDoorsEngine) HostedChatDoors() []string { return e.doors }

// A HOSTED CHAT'S DOORS ARE EACH THEIR OWN WORD: files, attachments, a queued
// message, the organization's models and delete are said only by an engine
// that has that door, and only beside agents.hosted.
func TestHostedChatDoorsAreEachTheirOwnWord(t *testing.T) {
	all := []string{FeatureHostedFiles, FeatureHostedAttachments, FeatureHostedQueue, FeatureHostedModels, FeatureHostedDelete, FeatureHostedProject, FeatureHostedCaller}
	for _, tc := range []struct {
		name   string
		engine Engine
		want   []string
	}{
		{"no hosted chats", &fakeEngine{}, nil},
		{"hosted chats alone", &hostedListEngine{}, []string{FeatureAgentsHosted}},
		{"files and two doors", &hostedDoorsEngine{doors: []string{FeatureHostedQueue, FeatureHostedDelete, "something.else"}},
			[]string{FeatureAgentsHosted, FeatureHostedFiles, FeatureHostedQueue, FeatureHostedDelete}},
		{"every door", &hostedDoorsEngine{doors: all}, append([]string{FeatureAgentsHosted}, all...)},
	} {
		if got := withHostedFeatures(Hello{}, tc.engine).Features; !slices.Equal(got, tc.want) {
			t.Errorf("%s: hello said %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := []string{FeatureHostedFiles, FeatureHostedAttachments, FeatureHostedQueue, FeatureHostedModels, FeatureHostedDelete, FeatureHostedProject, FeatureHostedCaller}; !slices.Equal(got,
		[]string{"agents.hosted_files", "agents.hosted.attachments", "agents.hosted.queue", "agents.hosted.models", "agents.hosted.delete", "agents.hosted.project", "agents.hosted.caller"}) {
		t.Fatalf("the hosted words changed spelling: %v", got)
	}
}

// WHAT A PROJECT'S PAGES LET EACH ROLE DO has its own words, said by an
// engine that carries organization requests and by no other: talking on a
// page with the comment verb, a rename that takes manage, a commenter's
// suggested edit, and a page's format gate.
func TestOrgPageRoleWordsAreAnnounced(t *testing.T) {
	said := func(e Engine) []string {
		hello := Hello{}
		for _, with := range []func(Hello, Engine) Hello{withFactoryOrgPageCommentsFeature, withFactoryOrgFeature, withFactoryOrgPartsFeature} {
			hello = with(hello, e)
		}
		return hello.Features
	}
	words := map[string][]string{
		"org_page_comment_verb":    {"factory.org_workstream_page_comment", "factory.org_workstream_page_comment_reply", "factory.org_workstream_page_comment_resolve"},
		"org_rename_manage":        {"factory.org_workstream_update"},
		"org_page_suggest_comment": {"factory.org_workstream_page_suggest", "factory.org_workstream_suggestion_update"},
		"org_page_format": {"factory.org_workstream_page_format", "factory.org_doc_read", "factory.org_doc_send", "factory.org_doc_snapshot",
			"factory.org_workstream_page_snapshot", "factory.org_workstream_page_restore"},
	}
	org := said(&orgAccessEngine{})
	for word, served := range words {
		if !slices.Contains(org, word) {
			t.Errorf("an engine that carries organization requests did not say %q: %v", word, org)
		}
		for _, method := range served {
			if _, ok := methods[method]; !ok {
				t.Errorf("%q is said for %s, which the wire does not serve", word, method)
			}
		}
	}
	for _, e := range []Engine{&fakeEngine{}, &factoryEngine{}} {
		for word := range words {
			if slices.Contains(said(e), word) {
				t.Errorf("%T said %q", e, word)
			}
		}
	}
}
