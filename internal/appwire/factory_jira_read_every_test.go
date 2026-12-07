package appwire

import (
	"context"
	"testing"
)

// HOW OFTEN THE FACTORY READS JIRA IS ANNOUNCED with the Jira methods.
func TestJiraReadEveryIsAnnouncedWithJira(t *testing.T) {
	if h := withFactoryJiraReadEveryFeature(Hello{}, &fakeEngine{}); len(h.Features) != 0 {
		t.Fatalf("an engine without Jira announced %v", h.Features)
	}
	if h := withFactoryJiraReadEveryFeature(Hello{}, &jiraReadEngine{}); len(h.Features) != 1 || h.Features[0] != FeatureFactoryJiraReadEvery {
		t.Fatalf("announced %v", h.Features)
	}
}

type jiraReadEngine struct{ fakeEngine }

func (*jiraReadEngine) FactoryJiraConnect(context.Context, FactoryJiraConnectParams) (FactoryJiraStatus, error) {
	return FactoryJiraStatus{}, nil
}
func (*jiraReadEngine) FactoryJiraStatus(context.Context, string) (FactoryJiraStatus, error) {
	return FactoryJiraStatus{}, nil
}
func (*jiraReadEngine) FactoryJiraDisconnect(context.Context, string) (FactoryJiraStatus, error) {
	return FactoryJiraStatus{}, nil
}
