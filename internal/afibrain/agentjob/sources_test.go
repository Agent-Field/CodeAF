package agentjob

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

const calendarAnswer = `{"name":"meetings","altNames":[],"job":"watch","summary":"Meeting changes as they arrive","sources":["%s"],"schedule":"","mayAlone":[],"budgetUsd":0}`

// One name space for sources: the draft schema offers the same ids the host
// reports as connected, so a calendar job with Google connected (the host's
// Connected says gmail and the calendar source) misses nothing.
func TestACalendarJobWithGoogleConnectedMissesNoSource(t *testing.T) {
	r := newRig(t, ab.SourceGmail, ab.SourceCalendar)
	r.say(fmt.Sprintf(calendarAnswer, ab.SourceCalendar))
	d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, "tell me when a meeting moves")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(d.Sources) != fmt.Sprint([]string{ab.SourceCalendar}) || len(d.Missing) != 0 {
		t.Fatalf("sources %v missing %v, want the calendar connected and nothing missing", d.Sources, d.Missing)
	}

	var schema struct {
		Properties struct {
			Sources struct {
				Items struct {
					Enum []string `json:"enum"`
				} `json:"items"`
			} `json:"sources"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(r.model.calls[0].Schema, &schema); err != nil {
		t.Fatal(err)
	}
	enum := schema.Properties.Sources.Items.Enum
	if !slices.Contains(enum, ab.SourceCalendar) || !slices.Contains(enum, ab.SourceGmail) {
		t.Fatalf("the draft schema offers sources %v, want the connector ids", enum)
	}
}

// A job saved under an older spelling ("calendar") still reads as the
// connected calendar source.
func TestAnOlderCalendarSpellingReadsAsTheConnectedSource(t *testing.T) {
	r := newRig(t, ab.SourceGmail, ab.SourceCalendar)
	r.say(fmt.Sprintf(calendarAnswer, "calendar"))
	d, err := r.jobs.Draft(context.Background(), ab.ScopePersonal, "tell me when a meeting moves")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(d.Sources) != fmt.Sprint([]string{ab.SourceCalendar}) || len(d.Missing) != 0 {
		t.Fatalf("sources %v missing %v, want the calendar connected and nothing missing", d.Sources, d.Missing)
	}
}
