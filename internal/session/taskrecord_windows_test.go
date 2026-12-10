package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsTaskRecordReadsItsOwnFileURI(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "task %23 journal.jsonl")
	const line = "{}\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	record, err := ReadTaskRecordUnder([]string{root}, taskURI(path), 10)
	if err != nil || !record.Kept || string(record.Journal) != line {
		t.Fatalf("read %q: %+v, %v", taskURI(path), record, err)
	}
}
