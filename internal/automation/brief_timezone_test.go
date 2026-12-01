package automation

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func TestBriefZoneClearWhileClockReaderIsOpen(t *testing.T) {
	root := t.TempDir()
	if err := SaveBriefZone(root, BriefZone{Zone: "America/Toronto"}); err != nil {
		t.Fatal(err)
	}
	reader, err := openBriefZone(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := SaveBriefZone(root, BriefZone{}); err != nil {
		t.Fatal(err)
	}
	if got := BriefTimeZone(root); got != time.Local {
		t.Fatalf("new clock reader used old zone %v", got)
	}
	if old, err := io.ReadAll(reader); err != nil || !bytes.Contains(old, []byte("America/Toronto")) {
		t.Fatalf("open clock reader lost its generation: %q %v", old, err)
	}
}
