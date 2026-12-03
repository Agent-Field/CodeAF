package filesdoor

import (
	"context"
	"testing"
	"time"
)

func TestChatStartAuthenticatesTheOriginatingDevice(t *testing.T) {
	w := newWorld(t)
	cfg := w.config(wrap(t, newDisk(t)))
	cfg.ChatStart = func(_ context.Context, device string, raw []byte) []byte {
		return []byte(device + ":" + string(raw))
	}
	w.serve(cfg)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := ChatStart(ctx, SourceConfig{Service: w.service, Identity: w.id, Device: w.b, TargetID: w.a.ID()}, []byte("test"))
	if err != nil || string(got) != w.b.ID()+":test" {
		t.Fatalf("authenticated answer = %q, %v", got, err)
	}
}
