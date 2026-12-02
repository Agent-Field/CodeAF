package main

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// The all-clear notice's Details: while a factory does not answer, the list
// says since when it has not (the first failed attempt since it last
// answered), how many attempts have failed since, and the last one's time and
// words. Any answer at all ends the trouble, and the engine claims no next
// attempt: it retries nothing by itself, the client's own read is the next.
func TestAFactoryThatStopsAnsweringSaysSinceWhenAndHowManyTries(t *testing.T) {
	var down atomic.Bool
	stub := startStub(t, func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			// Hang up without an answer, as a factory that went away does.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
					return
				}
			}
			panic(http.ErrAbortHandler)
		}
		switch r.URL.Path {
		case "/v1/me":
			io.WriteString(w, `{"mode":"solo","handle":"solo"}`)
		default:
			io.WriteString(w, `{}`)
		}
	})
	w := newFactoryWire(t, testFactoryHub(t))
	if !strings.Contains(w.hello, appwire.FeatureFactoryConnectionTrouble) {
		t.Fatalf("hello does not announce %s", appwire.FeatureFactoryConnectionTrouble)
	}
	var conn appwire.FactoryConnection
	w.must("factory.attach", map[string]any{"url": stub.srv.URL}, &conn)
	w.must("factory.queue", map[string]any{"factory": conn.ID}, nil)
	var list appwire.FactoryList
	w.must("factory.list", map[string]any{}, &list)
	if list.Factories[0].Trouble != nil {
		t.Fatalf("an answering factory has trouble: %+v", list.Factories[0].Trouble)
	}

	down.Store(true)
	w.mustFail("factory.queue", map[string]any{"factory": conn.ID}, appwire.CodeUnreachable)
	w.mustFail("factory.queue", map[string]any{"factory": conn.ID}, appwire.CodeUnreachable)
	w.must("factory.list", map[string]any{}, &list)
	got := list.Factories[0]
	if got.State != appwire.FactoryUnreachable || got.Trouble == nil {
		t.Fatalf("down: %+v", got)
	}
	tr := got.Trouble
	if tr.Attempts < 3 || tr.Since.IsZero() || tr.LastAt.Before(tr.Since) || tr.LastError != "the factory is not answering" {
		t.Fatalf("trouble: %+v", tr)
	}

	down.Store(false)
	list = appwire.FactoryList{}
	w.must("factory.list", map[string]any{}, &list)
	if list.Factories[0].State != appwire.FactoryOK || list.Factories[0].Trouble != nil {
		t.Fatalf("back: %+v", list.Factories[0])
	}
}
