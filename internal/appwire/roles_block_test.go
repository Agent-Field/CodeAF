package appwire

import (
	"slices"
	"testing"
)

type blockRoles struct {
	Engine
	RoleLibrary
}

func TestRolePostureTakesBlockAndHelloSaysSo(t *testing.T) {
	if err := (RoleSetup{Posture: "deny"}).Check(); err != nil {
		t.Fatalf("deny refused: %v", err)
	}
	if err := (RoleSetup{Posture: "never"}).Check(); err == nil {
		t.Fatal("unknown posture taken")
	}
	if _, ok := AppApprovalPosture("deny"); ok {
		t.Fatal("a chat's own dial must still refuse deny")
	}
	h := withRoleLibraryFeature(Hello{}, blockRoles{})
	if !slices.Contains(h.Features, FeatureRolePostureBlock) {
		t.Fatalf("hello %v lacks %s", h.Features, FeatureRolePostureBlock)
	}
}
