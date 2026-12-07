package appwire

import (
	"slices"
	"testing"
)

// A local Factory keeps the desk's own tasks, and the desk's store archives a finished one; an organization-capable engine
// keeps its own and says so with its own word. The personal capability is also available with organization connections.
func TestLocalFactoryAnnouncesTheDeskTaskArchiveWord(t *testing.T) {
	hello := withFactoryOrgTasksFeature(Hello{}, &factoryEngine{})
	if !slices.Contains(hello.Features, FeatureWorkstreamTaskArchivePersonal) {
		t.Fatalf("a local Factory says %v", hello.Features)
	}
	if slices.Contains(hello.Features, FeatureWorkstreamTaskArchive) {
		t.Fatalf("a local Factory must not claim an organization's task archive: %v", hello.Features)
	}
	org := withFactoryOrgTasksFeature(Hello{}, &orgTaskActionEngine{})
	if !slices.Contains(org.Features, FeatureWorkstreamTaskArchive) {
		t.Fatalf("an organization says %v", org.Features)
	}
	if !slices.Contains(org.Features, FeatureWorkstreamTaskArchivePersonal) {
		t.Fatalf("an organization-capable desk still uses its local store: %v", org.Features)
	}
}
