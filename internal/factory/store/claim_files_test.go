package store

import (
	"bytes"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A JOB KEEPS ITS CLAIMS' FILES by content id: a file kept again is the same
// file, another job's are its own, bytes that are not their id are refused,
// and dropping the job deletes them.
func TestClaimFilesAreKeptPerJobByTheirContent(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("ok 12 tests\n")
	id := factory.DescribeClaimFile("run.log", data).ID
	if _, found, err := st.ClaimFileData(7, id); err != nil || found {
		t.Fatalf("nothing kept yet: found=%v err=%v", found, err)
	}
	for range 2 {
		if err := st.PutClaimFile(7, id, data); err != nil {
			t.Fatal(err)
		}
	}
	got, found, err := st.ClaimFileData(7, id)
	if err != nil || !found || !bytes.Equal(got, data) {
		t.Fatalf("kept %q found=%v err=%v", got, found, err)
	}
	if _, found, _ := st.ClaimFileData(8, id); found {
		t.Fatal("another job reads this job's file")
	}
	if err := st.PutClaimFile(7, id, []byte("other bytes")); err == nil {
		t.Fatal("bytes that are not their id were kept")
	}
	if err := st.PutClaimFile(7, "../../x", data); err == nil {
		t.Fatal("a path was taken for an id")
	}
	if _, _, err := st.ClaimFileData(7, "../x"); err == nil {
		t.Fatal("a path was read for an id")
	}
	if err := st.DeleteClaimFiles(7); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := st.ClaimFileData(7, id); found {
		t.Fatal("a dropped job still keeps its files")
	}
}
