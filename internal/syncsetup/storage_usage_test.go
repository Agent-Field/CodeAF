package syncsetup

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/blobstore"
)

func TestStorageUsageKeepsTheRelaysBytesForThisAccount(t *testing.T) {
	home := t.TempDir()
	used, limit := int64(1_200_000_000), int64(5_000_000_000)
	if err := SaveStorageCounts(home, "https://relay.example", "id-a", blobstore.Counts{Storage: "on", StoredBytes: &used, LimitBytes: &limit}); err != nil {
		t.Fatal(err)
	}
	gotUsed, gotLimit := StorageUsage(home, "https://relay.example", "id-a")
	if gotUsed == nil || *gotUsed != used || gotLimit == nil || *gotLimit != limit {
		t.Fatalf("usage = %v of %v", gotUsed, gotLimit)
	}
	if u, l := StorageUsage(home, "https://relay.example", "id-b"); u != nil || l != nil {
		t.Fatal("another account read this account's bytes")
	}
	if StorageState(home, "https://relay.example", "id-a") != "on" {
		t.Fatal("saving bytes changed the storage state")
	}
}
