package serve

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/live"
)

// A PERSON WHO LEAVES HANDS THEIR OPEN WORK ON: abir's unfinished tasks go to
// the fallback (mia), with "Handed to mia" in each thread; done work keeps
// who did it, and santosh's own tasks are untouched.
func TestAPersonWhoLeavesHandsTheirOpenTasksToTheRemover(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	in := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "edit"}}
	var shared api.WorkstreamShared
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &in}, 200, &shared)
	rules := shared.Workstream.Rules
	rules.Fallback = &factory.RulesPerson{ID: "mia"}
	o.do(t, "santosh", "PATCH", path, shared.Workstream.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)

	open := o.task(t, "abir", path, api.TaskCreate{Title: "Draft the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	tick := o.task(t, "santosh", path, api.TaskCreate{Title: "Abir approves the layout", Owner: &factory.TaskOwner{Kind: "person", ID: "abir", Name: "abir"},
		DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"}})
	done := o.task(t, "abir", path, api.TaskCreate{Title: "Old work", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	o.do(t, "abir", "PATCH", path+"/tasks/"+done.ID, done.Rev, map[string]any{"state": "done"}, 200, nil)
	mine := o.task(t, "santosh", path, api.TaskCreate{Title: "Mine", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})

	out := []factory.Share{{Kind: "person", ID: "mia", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &out}, 200, nil)

	by := map[string]api.WorkstreamTask{}
	for _, x := range o.tasks(t, "santosh", path) {
		by[x.ID] = x
	}
	// The person who removed them takes their open work, not the fallback.
	if got := by[open.ID]; got.Owner.ID != "santosh" || got.Rev != open.Rev+1 {
		t.Fatalf("abir's open task = %+v", got.Owner)
	}
	if got := by[tick.ID]; got.Owner.ID != "santosh" || got.DoneBy.ID != "santosh" {
		t.Fatalf("abir's person task = owner %+v done by %+v", got.Owner, got.DoneBy)
	}
	if got := by[done.ID]; got.Owner.ID != "abir" {
		t.Fatalf("done work changed hands: %+v", got.Owner)
	}
	if got := by[mine.ID]; got.Owner.ID != "santosh" || got.Rev != mine.Rev {
		t.Fatalf("santosh's task changed: %+v", got)
	}
	var events api.WorkstreamTaskEvents
	o.do(t, "santosh", "GET", path+"/tasks/"+open.ID+"/events", -1, nil, 200, &events)
	if n := len(events.Events); n == 0 || events.Events[n-1].Kind != factory.TaskEventHanded || events.Events[n-1].Text != "Handed to Priya Nair" {
		t.Fatalf("the thread does not say who took it: %+v", events.Events)
	}
}

// A FILE CHANGED UNDER A RUNNING TASK STOPS IT ON A QUESTION TO ITS OWNER: the
// task that read the brief asks whether to carry on; one up next that also
// read it is left alone, and a change that is only a rename flags nothing.
func TestChangingAFileARunningTaskReadAsksItsOwnerWhetherToCarryOn(t *testing.T) {
	o, path := taskOrg(t, "edit")
	// A task made running is started, so the server needs something to run it.
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		<-ctx.Done()
		return AgentTurnEnd{}, nil
	})
	running := o.task(t, "abir", path, api.TaskCreate{Title: "Build the meal grid", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}, State: factory.TaskRunning})
	waiting := o.task(t, "abir", path, api.TaskCreate{Title: "Later", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	var doc api.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Layout", BodyMD: "Two columns"}, 201, &doc)
	used := []string{running.ID, waiting.ID}
	o.do(t, "abir", "PATCH", path+"/files/"+doc.ID, doc.Rev, api.FilePatch{UsedBy: &used}, 200, &doc)

	name := "Layout v2"
	o.do(t, "santosh", "PATCH", path+"/files/"+doc.ID, doc.Rev, api.FilePatch{Name: &name}, 200, &doc)
	for _, x := range o.tasks(t, "santosh", path) {
		if x.ID == running.ID && x.State != factory.TaskRunning {
			t.Fatalf("a rename flagged the task: %+v", x)
		}
	}

	o.do(t, "santosh", "PATCH", path+"/files/"+doc.ID, doc.Rev, api.FilePatch{Name: &name, Edited: "person"}, 200, &doc)
	by := map[string]api.WorkstreamTask{}
	for _, x := range o.tasks(t, "santosh", path) {
		by[x.ID] = x
	}
	got := by[running.ID]
	if got.State != factory.TaskNeeds || got.Ask == nil || got.Ask.Title != "Layout v2 changed while this ran. Carry on?" {
		t.Fatalf("the running task = %s %+v", got.State, got.Ask)
	}
	if by[waiting.ID].State != factory.TaskUpNext {
		t.Fatalf("a task not running was flagged: %+v", by[waiting.ID])
	}
	// Only its owner answers; either answer carries on.
	o.do(t, "santosh", "POST", path+"/tasks/"+running.ID+"/answer", -1, api.TaskAnswer{Option: "carry_on"}, 403, nil)
	var answered api.WorkstreamTask
	o.do(t, "abir", "POST", path+"/tasks/"+running.ID+"/answer", -1, api.TaskAnswer{Option: "carry_on"}, 200, &answered)
	if answered.State != factory.TaskRunning {
		t.Fatalf("answered = %+v", answered)
	}
}

// A SHARE THAT BECOMES A GRANT KEEPS THE WORK WHERE IT IS. The Share sheet
// keeps an end date or an organization's own role as a grant: it adds the
// grant first and then takes the old share away. abir still holds edit
// through the grant, so the open task stays abir's, in the project and in a
// project inside it; a grant that gives less than edit, or none at all, hands
// it on as before.
func TestAShareReplacedByAGrantKeepsTheAssignment(t *testing.T) {
	end := func(o *wsOrg) *time.Time {
		at := o.now.Add(30 * 24 * time.Hour)
		return &at
	}
	for _, c := range []struct {
		name  string
		grant func(o *wsOrg) *api.GrantNew
		child bool
		keeps bool
	}{
		{name: "direct grant", keeps: true, grant: func(o *wsOrg) *api.GrantNew {
			g := personGrant("abir", "edit")
			g.ExpiresAt = end(o)
			return &g
		}},
		{name: "team grant", keeps: true, grant: func(o *wsOrg) *api.GrantNew {
			return &api.GrantNew{Subject: acl.Subject{Kind: "team", ID: "tm_platform"}, Role: "edit", ExpiresAt: end(o)}
		}},
		{name: "organization grant", keeps: true, grant: func(o *wsOrg) *api.GrantNew {
			return &api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "edit", ExpiresAt: end(o)}
		}},
		{name: "inherited grant on a child project's task", child: true, keeps: true, grant: func(o *wsOrg) *api.GrantNew {
			g := personGrant("abir", "edit")
			g.ExpiresAt = end(o)
			return &g
		}},
		{name: "a grant below edit", grant: func(o *wsOrg) *api.GrantNew {
			g := personGrant("abir", "comment")
			g.ExpiresAt = end(o)
			return &g
		}},
		{name: "no grant", grant: func(o *wsOrg) *api.GrantNew { return nil }},
		{name: "no grant, child project", child: true, grant: func(o *wsOrg) *api.GrantNew { return nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := newWSOrg(t)
			ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
			path := "/v1/workstreams/" + ws.ID
			in := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
			o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &in}, 200, nil)
			where := path
			if c.child {
				meal := o.create(t, "santosh", api.WorkstreamNew{Name: "Meal planner", Parent: ws.ID})
				where = "/v1/workstreams/" + meal.ID
			}
			open := o.task(t, "abir", where, api.TaskCreate{Title: "Draft the notes", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"}})
			if open.Owner.ID != "abir" {
				t.Fatalf("the task starts as %+v", open.Owner)
			}
			if g := c.grant(o); g != nil {
				o.do(t, "santosh", "POST", accessWorkstreamPath(ws.ID)+"/grants", -1, g, 201, nil)
			}
			none := []factory.Share{}
			o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &none}, 200, nil)
			var got api.WorkstreamTask
			for _, x := range o.tasks(t, "santosh", where) {
				if x.ID == open.ID {
					got = x
				}
			}
			want := "santosh"
			if c.keeps {
				want = "abir"
			}
			if got.Owner.ID != want || got.DoneBy.ID != want {
				t.Fatalf("after the share went the task is owned by %+v and done by %+v, want %s", got.Owner, got.DoneBy, want)
			}
		})
	}
}

// A GRANT THAT GOES TAKES THE WORK ONLY FROM WHO LOST THE PROJECT. abir and
// mia's Edit shares on Pantry become grants that end in a month; each has an
// open task in Pantry and in Meal planner inside it, and both keep them while
// the grants hold. Then the grants go: santosh removes them, or they run out
// and the sweep finds them. abir can no longer edit either project, so his
// tasks go on: to santosh, who removed the grant, or by the system to the
// fallback (the steward, santosh) when it lapsed. mia keeps edit somewhere
// another way, and keeps her task wherever she still can edit. Sweeping
// again hands nothing and tells nobody twice.
func TestAGrantThatGoesHandsOnOnlyTheWorkOfWhoLostTheProject(t *testing.T) {
	type tasks struct{ abirP, abirC, miaP, miaC string }
	for _, keep := range []struct {
		name string
		// grant gives mia (and maybe others) edit another way, for good.
		grant func(o *wsOrg, ws, meal string)
		// stays is which of the four tasks keep their holder.
		stays tasks
	}{
		{name: "mia's team holds edit on the project", stays: tasks{miaP: "mia", miaC: "mia"},
			grant: func(o *wsOrg, ws, meal string) {
				o.do(t, "santosh", "POST", accessWorkstreamPath(ws)+"/grants", -1,
					api.GrantNew{Subject: acl.Subject{Kind: "team", ID: "tm_design"}, Role: "edit"}, 201, nil)
			}},
		{name: "mia holds edit on the inner project only", stays: tasks{miaC: "mia"},
			grant: func(o *wsOrg, ws, meal string) {
				o.do(t, "santosh", "POST", accessWorkstreamPath(meal)+"/grants", -1, personGrant("mia", "edit"), 201, nil)
			}},
		{name: "the organization holds edit on the inner project", stays: tasks{abirC: "abir", miaC: "mia"},
			grant: func(o *wsOrg, ws, meal string) {
				o.do(t, "santosh", "POST", accessWorkstreamPath(meal)+"/grants", -1,
					api.GrantNew{Subject: acl.Subject{Kind: "org", ID: "*"}, Role: "edit"}, 201, nil)
			}},
	} {
		for _, lapse := range []bool{false, true} {
			how := "removed"
			if lapse {
				how = "lapsed"
			}
			t.Run(keep.name+", grant "+how, func(t *testing.T) {
				o := newWSOrg(t)
				ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
				path := "/v1/workstreams/" + ws.ID
				in := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "edit"}}
				o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &in}, 200, nil)
				meal := o.create(t, "santosh", api.WorkstreamNew{Name: "Meal planner", Parent: ws.ID})
				inner := "/v1/workstreams/" + meal.ID
				where := map[string]string{}
				mine := func(who, at, title string) string {
					x := o.task(t, who, at, api.TaskCreate{Title: title, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: who, Name: who}})
					where[x.ID] = at
					return x.ID
				}
				ids := tasks{abirP: mine("abir", path, "Stock list"), abirC: mine("abir", inner, "Week one"),
					miaP: mine("mia", path, "Labels"), miaC: mine("mia", inner, "Week two")}
				own := mine("santosh", path, "Santosh's own")
				read := func() map[string]api.WorkstreamTask {
					out := map[string]api.WorkstreamTask{}
					for _, at := range []string{path, inner} {
						for _, x := range o.tasks(t, "santosh", at) {
							out[x.ID] = x
						}
					}
					return out
				}
				events := func(id string) []factory.WorkstreamTaskEvent {
					var got api.WorkstreamTaskEvents
					o.do(t, "santosh", "GET", where[id]+"/tasks/"+id+"/events", -1, nil, 200, &got)
					return got.Events
				}
				holders := func(when string, want tasks) {
					t.Helper()
					got := read()
					for id, who := range map[string]string{ids.abirP: want.abirP, ids.abirC: want.abirC, ids.miaP: want.miaP, ids.miaC: want.miaC} {
						if x := got[id]; x.Owner.ID != who || x.DoneBy.ID != who {
							t.Fatalf("%s %q is owned by %+v and done by %+v, want %s", when, x.Title, x.Owner, x.DoneBy, who)
						}
					}
				}

				// The Share sheet's conversion: the timed grants first, then the
				// shares go. Everyone keeps their work while the grants hold.
				end := o.now.Add(30 * 24 * time.Hour)
				var timed []acl.Grant
				for _, who := range []string{"abir", "mia"} {
					body := personGrant(who, "edit")
					body.ExpiresAt = &end
					var g acl.Grant
					o.do(t, "santosh", "POST", accessWorkstreamPath(ws.ID)+"/grants", -1, body, 201, &g)
					timed = append(timed, g)
				}
				keep.grant(o, ws.ID, meal.ID)
				none := []factory.Share{}
				o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &none}, 200, nil)
				everyone := tasks{abirP: "abir", abirC: "abir", miaP: "mia", miaC: "mia"}
				holders("while the grants hold", everyone)
				o.now = end.Add(-time.Hour)
				if err := o.h.sweepGrants(o.now); err != nil {
					t.Fatal(err)
				}
				holders("an hour before the grants end", everyone)
				before := read()

				if lapse {
					o.now = end.Add(time.Minute)
					if err := o.h.sweepGrants(o.now); err != nil {
						t.Fatal(err)
					}
				} else {
					for _, g := range timed {
						o.do(t, "santosh", "DELETE", accessWorkstreamPath(ws.ID)+"/grants/"+g.ID, -1, nil, 204, nil)
					}
				}
				want := tasks{abirP: "santosh", abirC: "santosh", miaP: "santosh", miaC: "santosh"}
				for _, s := range []struct{ id, kept, who *string }{
					{&ids.abirP, &keep.stays.abirP, &want.abirP}, {&ids.abirC, &keep.stays.abirC, &want.abirC},
					{&ids.miaP, &keep.stays.miaP, &want.miaP}, {&ids.miaC, &keep.stays.miaC, &want.miaC},
				} {
					if *s.kept != "" {
						*s.who = *s.kept
					}
				}
				holders("after the grants "+how, want)
				after := read()
				if x := after[own]; x.Owner.ID != "santosh" || x.Rev != before[own].Rev {
					t.Fatalf("santosh's own task changed: %+v", x)
				}
				for id, x := range after {
					if x.Owner.ID == before[id].Owner.ID && x.Rev != before[id].Rev {
						t.Fatalf("%q stayed with %s and still changed", x.Title, x.Owner.ID)
					}
				}

				// Who handed it on: santosh by hand, the system when it lapsed.
				e := events(ids.abirP)
				last := e[len(e)-1]
				by := factory.TaskEventBy{Kind: factory.TaskByPerson, ID: "santosh", Name: "Priya Nair"}
				if lapse {
					by = factory.TaskEventBy{Kind: factory.TaskBySystem, ID: "organization", Name: "Access expiry"}
					if h := after[ids.abirP].HandedBy; h == nil || h.ID != "organization" {
						t.Fatalf("a lapse handed it on as %+v", h)
					}
				}
				if last.Kind != factory.TaskEventHanded || last.By != by || last.Text != "Handed to Priya Nair" {
					t.Fatalf("the thread says %+v, want a hand-off by %+v", last, by)
				}

				// Sweeping again, now and later, hands nothing and tells nobody.
				count := map[string]int{}
				for id := range after {
					count[id] = len(events(id))
				}
				told, _ := noticesTitled(o.activityOf(t, "santosh"), "Task assigned to you")
				if lapse && !slices.ContainsFunc(told, func(n factory.ActivityNotice) bool {
					return n.Target.Object == ids.abirP && strings.HasPrefix(n.Source, "Access expiry · ") && strings.Contains(n.ID, "/assigned/organization/santosh/")
				}) {
					t.Fatalf("santosh was not told the system handed him abir's task: %+v", told)
				}
				for _, at := range []time.Time{o.now, o.now.Add(time.Minute), o.now.Add(time.Hour)} {
					o.now = at
					if err := o.h.sweepGrants(o.now); err != nil {
						t.Fatal(err)
					}
				}
				again := read()
				for id, x := range again {
					if x.Rev != after[id].Rev || x.Owner.ID != after[id].Owner.ID || len(events(id)) != count[id] {
						t.Fatalf("sweeping again changed %q: %+v, rev %d, was rev %d", x.Title, x.Owner, x.Rev, after[id].Rev)
					}
				}
				if now, _ := noticesTitled(o.activityOf(t, "santosh"), "Task assigned to you"); len(now) != len(told) {
					t.Fatalf("sweeping again told santosh %d times, was %d", len(now), len(told))
				}
			})
		}
	}
}

// A SWEEP THAT FAILS AFTER THE HAND-OFF HANDS NOTHING TWICE. abir's Edit share
// on Pantry became a grant that ends; it lapses, and the sweep hands his task
// on before it can write the lapse's event, which fails. The watermark stays,
// so the next sweep finds the same lapse and runs the reconciliation again:
// the task is already santosh's, so there is still one hand-off and one
// notice.
func TestASweepRunAgainAfterAFailureHandsATaskOnOnce(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	in := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &in}, 200, nil)
	open := o.task(t, "abir", path, api.TaskCreate{Title: "Stock list", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "abir", Name: "abir"}})
	end := o.now.Add(24 * time.Hour)
	body := personGrant("abir", "edit")
	body.ExpiresAt = &end
	o.do(t, "santosh", "POST", accessWorkstreamPath(ws.ID)+"/grants", -1, body, 201, nil)
	none := []factory.Share{}
	o.do(t, "santosh", "PUT", path+"/shares", -1, api.WorkstreamSharesPut{Shares: &none}, 200, nil)

	handed := func(when string) api.WorkstreamTask {
		t.Helper()
		var events api.WorkstreamTaskEvents
		o.do(t, "santosh", "GET", path+"/tasks/"+open.ID+"/events", -1, nil, 200, &events)
		n := 0
		for _, e := range events.Events {
			if e.Kind == factory.TaskEventHanded {
				n++
			}
		}
		var got api.WorkstreamTask
		for _, x := range o.tasks(t, "santosh", path) {
			if x.ID == open.ID {
				got = x
			}
		}
		if n != 1 || got.Owner.ID != "santosh" {
			t.Fatalf("%s the task is %+v after %d hand-offs, want santosh's after one", when, got.Owner, n)
		}
		if told, _ := noticesTitled(o.activityOf(t, "santosh"), "Task assigned to you"); len(told) != 1 {
			t.Fatalf("%s santosh was told %d times: %+v", when, len(told), told)
		}
		return got
	}

	o.now = end.Add(time.Minute)
	mark, err := o.st.GrantSweepWatermark()
	if err != nil {
		t.Fatal(err)
	}
	eventPath := filepath.Join(o.st.Root(), live.File)
	if err := os.Rename(eventPath, eventPath+".kept"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(eventPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := o.h.sweepGrants(o.now); err == nil {
		t.Fatal("the sweep reported success though its event could not be written")
	}
	if again, err := o.st.GrantSweepWatermark(); err != nil || again != mark {
		t.Fatalf("the watermark moved after a failed sweep: %d, %v", again, err)
	}
	if err := os.Remove(eventPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(eventPath+".kept", eventPath); err != nil {
		t.Fatal(err)
	}
	first := handed("after the failed sweep")

	if err := o.h.sweepGrants(o.now); err != nil {
		t.Fatal(err)
	}
	if again, err := o.st.GrantSweepWatermark(); err != nil || again != o.now.UnixMilli() {
		t.Fatalf("the watermark after the sweep that worked = %d, %v", again, err)
	}
	if got := handed("after the sweep ran again"); got.Rev != first.Rev {
		t.Fatalf("running the sweep again rewrote the task: rev %d, was %d", got.Rev, first.Rev)
	}
}
