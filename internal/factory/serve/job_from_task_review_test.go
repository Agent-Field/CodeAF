package serve

import (
	"encoding/json"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// handScene is an org repo scene with abir's Afi task in its workstream,
// shared with abir and kim, so Afi's work on it waits for abir's review.
// openReview, when set, runs as the hand-over makes its job.
func handScene(t *testing.T, openReview *func()) (*orgRepoScene, factory.WorkstreamTask) {
	t.Helper()
	sc := newOrgRepoScene(t, func(s *factory.Seam, _ *store.Store) {
		made := s.NewJob
		s.NewJob = func(repo, title, text string) (int, error) {
			if openReview != nil && *openReview != nil {
				(*openReview)()
			}
			return made(repo, title, text)
		}
	})
	sc.turnOn(t, "acme/api")
	w := sc.do("POST", "/v1/workstreams/"+sc.ws.ID+"/tasks", sc.santosh, factory.TaskCreate{Title: "Write the recommendation",
		Owner: &factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: "abir", Name: "abir"}, DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}}, "")
	var made factory.WorkstreamTask
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &made) != nil {
		t.Fatalf("task = %d %s", w.Code, w.Body)
	}
	return sc, made
}

// putInReview is Afi's done on t, as its run would leave it: waiting for
// abir's review.
func putInReview(t *testing.T, sc *orgRepoScene, made factory.WorkstreamTask) factory.WorkstreamTask {
	t.Helper()
	prev := made.Rev
	ask := factory.ReviewAsk(made, "Notion wins.", nil, nil, "1")
	made.State, made.Ask, made.Handoff, made.Rev = factory.TaskNeeds, &ask, "Notion wins.", prev+1
	if err := sc.st.EditWorkstreamTasks(func(tw store.TaskWrite) error { return tw.Put(made, prev) }); err != nil {
		t.Fatal(err)
	}
	return made
}

func (sc *orgRepoScene) jobs(t *testing.T) int {
	t.Helper()
	items, err := sc.st.List()
	if err != nil {
		t.Fatal(err)
	}
	return len(items)
}

// handTo is who handing task id to a new Factory job: the status and the
// refusal's words.
func (sc *orgRepoScene) handTo(t *testing.T, who string, id string) (int, string) {
	t.Helper()
	w := sc.do("POST", "/v1/jobs", who, api.NewJob{Repo: "acme/api", Title: "Write it", Text: "Write it", Workstream: sc.ws.ID, FromTask: id}, "")
	var refused struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &refused)
	return w.Code, refused.Error
}

func (sc *orgRepoScene) taskNow(t *testing.T, id string) (factory.WorkstreamTask, bool) {
	t.Helper()
	w := sc.do("GET", "/v1/workstreams/"+sc.ws.ID+"/tasks", sc.abir, nil, "")
	var list api.WorkstreamTasks
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil {
		t.Fatalf("tasks = %d %s", w.Code, w.Body)
	}
	for _, x := range list.Tasks {
		if x.ID == id {
			return x, true
		}
	}
	return factory.WorkstreamTask{}, false
}

// A JOB IS A NEW DOER (review round 8 of PR 3170): santosh, who looks after
// the workstream, handed abir's Afi task, its review open, to a Factory job;
// the review was gone, and the task was done when the job ended. Now a task
// in review is not handed to a job, by anyone, and no job is made.
func TestATaskInReviewIsNotHandedToAJob(t *testing.T) {
	sc, made := handScene(t, nil)
	made = putInReview(t, sc, made)
	for name, who := range map[string]string{"santosh": sc.santosh, "abir": sc.abir} {
		before := sc.jobs(t)
		if status, words := sc.handTo(t, who, made.ID); status != 403 || words != factory.ErrInReviewDoer {
			t.Fatalf("%s handed a task in review: %d %q", name, status, words)
		}
		if sc.jobs(t) != before {
			t.Fatalf("%s's refused hand-over made a job", name)
		}
	}
	if got, ok := sc.taskNow(t, made.ID); !ok || !factory.InReview(got) {
		t.Fatalf("the review ended: %+v", got.Ask)
	}
}

// ONLY THE OWNER HANDS AFI'S REVIEWED WORK TO A JOB (review round 8 of PR
// 3170): a job's done needs nobody's Accept, so handing Afi's work to one is
// taking it off Afi, which only its owner does where it is reviewed.
func TestOnlyTheOwnerHandsReviewedAfiWorkToAJob(t *testing.T) {
	sc, made := handScene(t, nil)
	before := sc.jobs(t)
	if status, words := sc.handTo(t, sc.santosh, made.ID); status != 403 || words != factory.ErrReviewedDoer {
		t.Fatalf("santosh handed abir's Afi work: %d %q", status, words)
	}
	if sc.jobs(t) != before {
		t.Fatal("a refused hand-over made a job")
	}
	if status, words := sc.handTo(t, sc.abir, made.ID); status != 201 {
		t.Fatalf("abir's own hand-over: %d %q", status, words)
	}
	if _, ok := sc.taskNow(t, made.ID); ok {
		t.Fatal("abir's task is still listed beside its job")
	}
}

// A REVIEW THAT OPENS DURING THE HAND-OVER STANDS (review round 8 of PR
// 3170): the hand-over is checked again in its write, so a review Afi opened
// while the job was being made keeps the task, and the review, where they
// are; the job stays as made.
func TestAReviewThatOpensDuringTheHandOverStands(t *testing.T) {
	var openReview func()
	sc, made := handScene(t, &openReview)
	openReview = func() {
		openReview = nil
		made = putInReview(t, sc, made)
	}
	if status, words := sc.handTo(t, sc.abir, made.ID); status != 403 || words != factory.ErrInReviewDoer {
		t.Fatalf("a hand-over past a review that opened meanwhile: %d %q", status, words)
	}
	if got, ok := sc.taskNow(t, made.ID); !ok || !factory.InReview(got) || got.DoneBy.Kind != factory.TaskByAfi {
		t.Fatalf("the review did not stand: listed %v, %+v", ok, got)
	}
}
