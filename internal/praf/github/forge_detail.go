package github

// forge_detail.go is what the factory reads about ONE item beyond its row in
// a list: the issue by its number, its last few comments, a pull request's
// changed files, and the check runs on its head by name. Each is one or two
// GETs under the same read discipline as the lists ([client.read]).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

// Comment is one issue comment.
type Comment struct {
	User    string
	Body    string
	Created time.Time
	// ID is GitHub's comment id and URL its page; "" when GitHub left them out.
	ID  string
	URL string
}

// FileChange is one file a pull request changes.
type FileChange struct {
	Path      string
	Additions int
	Deletions int
}

// CheckRun is one check run on a commit: its name, its status (`queued`,
// `in_progress`, `completed`), its conclusion once completed, and its page.
type CheckRun struct {
	Source     string
	AppID      int
	Name       string
	Status     string
	Conclusion string
	URL        string
	// StartedAt and CompletedAt are when GitHub says a check run began and
	// finished; zero when GitHub gave none (a commit status, or a run that
	// has not started or finished yet).
	StartedAt   time.Time
	CompletedAt time.Time
}

// FilesMost is how many of a pull request's files are kept, the most changed
// first. A pull request touching more is still read in one page of a hundred.
const FilesMost = 20

type noIssueRedirect struct{}

var errIssueRedirect = errors.New("GitHub issue redirected")

// Issue reads one issue (or the issue side of a pull request) by its number.
func (c *client) Issue(ctx context.Context, owner, repo string, number int) (Issue, error) {
	headers, err := c.headersForRepo(ctx, owner, repo)
	if err != nil {
		return Issue{}, err
	}
	body, _, err := c.requestTagged(context.WithValue(ctx, noIssueRedirect{}, true), http.MethodGet, c.repoURL(owner, repo, "/issues/"+strconv.Itoa(number)), headers, nil, 30*time.Second, "")
	if errors.Is(err, errIssueRedirect) {
		return Issue{Redirected: true}, nil
	}
	if err != nil {
		return Issue{}, err
	}
	var r issueJSON
	if err := json.Unmarshal(body, &r); err != nil {
		return Issue{}, err
	}
	return Issue{
		ID:     r.ID,
		Number: r.Number, Title: r.Title, Body: deref(r.Body), User: r.User.Login,
		Labels: labelNames(r.Labels), Created: r.CreatedAt, Updated: r.UpdatedAt,
		URL: r.HTMLURL, Pull: r.PullRequest != nil, Comments: r.Comments,
		Assignees: assigneeLogins(r.Assignees), State: r.State,
	}, nil
}

// IssueComments reads the last `most` comments of an issue or pull request,
// oldest first. count is how many the issue says it has, which is what finds
// the last page without reading the first: GitHub lists comments oldest
// first, so the newest are on the page count/100 rounds up to, and the page
// before it when that page holds fewer than most. A count of 0 reads nothing.
func (c *client) IssueComments(ctx context.Context, owner, repo string, number, count, most int) ([]Comment, error) {
	if count <= 0 || most <= 0 {
		return nil, nil
	}
	const per = 100
	last := (count + per - 1) / per
	page := func(n int) ([]Comment, error) {
		q := url.Values{"per_page": {strconv.Itoa(per)}, "page": {strconv.Itoa(n)}}
		body, _, err := c.read(ctx, c.repoURL(owner, repo, "/issues/"+strconv.Itoa(number)+"/comments?"+q.Encode()), "")
		if err != nil {
			return nil, err
		}
		var rows []struct {
			ID        int64     `json:"id"`
			HTMLURL   string    `json:"html_url"`
			User      userJSON  `json:"user"`
			Body      string    `json:"body"`
			CreatedAt time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, err
		}
		out := make([]Comment, 0, len(rows))
		for _, r := range rows {
			c := Comment{User: r.User.Login, Body: r.Body, Created: r.CreatedAt, URL: r.HTMLURL}
			if r.ID > 0 {
				c.ID = strconv.FormatInt(r.ID, 10)
			}
			out = append(out, c)
		}
		return out, nil
	}
	got, err := page(last)
	if err != nil {
		return nil, err
	}
	if len(got) < most && last > 1 {
		before, err := page(last - 1)
		if err != nil {
			return nil, err
		}
		got = append(before, got...)
	}
	if len(got) > most {
		got = got[len(got)-most:]
	}
	return got, nil
}

// PullFile is one file of a pull request's change as GitHub lists it: its
// path, GitHub's status word (added, modified, removed, renamed, copied,
// changed or unchanged), its line counts, and the path it had before a rename
// or copy.
type PullFile struct {
	Path      string
	Status    string
	Additions int
	Deletions int
	Previous  string
}

// PullFileList reads a pull request's changed files in GitHub's own order, at
// most most of them, a page of a hundred at a time. Unlike [client.PullFiles]
// it keeps each file's status, because a reader deciding whether to merge
// must see what a change removes. GitHub itself stops listing at 3000 files;
// the pull request's own count ([Pull.Files]) is the whole change's size.
func (c *client) PullFileList(ctx context.Context, owner, repo string, number, most int) ([]PullFile, error) {
	const page = 100
	out := []PullFile{}
	for n := 1; len(out) < most; n++ {
		body, _, err := c.read(ctx, c.repoURL(owner, repo, "/pulls/"+strconv.Itoa(number)+"/files?per_page="+strconv.Itoa(page)+"&page="+strconv.Itoa(n)), "")
		if err != nil {
			return nil, err
		}
		var rows []fileResp
		if err := json.Unmarshal(body, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			f := PullFile{Path: r.Filename, Status: "modified", Additions: r.Additions, Deletions: r.Deletions}
			if r.Status != nil && *r.Status != "" {
				f.Status = *r.Status
			}
			if r.PreviousFilename != nil {
				f.Previous = *r.PreviousFilename
			}
			out = append(out, f)
		}
		if len(rows) < page {
			break
		}
	}
	if len(out) > most {
		out = out[:most]
	}
	return out, nil
}

// PullFiles reads a pull request's changed files, the most changed first, at
// most [FilesMost].
func (c *client) PullFiles(ctx context.Context, owner, repo string, number int) ([]FileChange, error) {
	body, _, err := c.read(ctx, c.repoURL(owner, repo, "/pulls/"+strconv.Itoa(number)+"/files?per_page=100"), "")
	if err != nil {
		return nil, err
	}
	var rows []fileResp
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, err
	}
	out := make([]FileChange, 0, len(rows))
	for _, r := range rows {
		out = append(out, FileChange{Path: r.Filename, Additions: r.Additions, Deletions: r.Deletions})
	}
	sort.SliceStable(out, func(a, b int) bool {
		return out[a].Additions+out[a].Deletions > out[b].Additions+out[b].Deletions
	})
	if len(out) > FilesMost {
		out = out[:FilesMost]
	}
	return out, nil
}

// checkPagesMost bounds each paged CI list at 1000 entries; a commit with more
// is reported incomplete rather than judged from a partial read.
const checkPagesMost = 10

// CheckRuns is what the commit statuses and check runs on sha add up to, and
// the check runs themselves: any failure is a failure, else anything
// unfinished is running, else anything that passed is passed, and a commit
// nothing checked is [ChecksNone]. [client.Checks] is this without the runs.
func (c *client) CheckRuns(ctx context.Context, owner, repo, sha string) (CheckState, []CheckRun, error) {
	if sha == "" {
		return ChecksNone, nil, nil
	}
	// Both lists are paged (GitHub's default status page is 30). Read every
	// page up to checkPagesMost before judging completeness, so a busy matrix
	// is read whole rather than reported as permanently unreadable.
	type status struct {
		Context string `json:"context"`
		URL     string `json:"target_url"`
		State   string `json:"state"`
	}
	access := &CheckAccessError{Repository: owner + "/" + repo}
	var statuses []status
	statusTotal := 0
	for page := 1; page <= checkPagesMost; page++ {
		body, _, err := c.readChecks(ctx, owner, repo, "status", c.repoURL(owner, repo, "/commits/"+url.PathEscape(sha)+"/status?per_page=100&page="+strconv.Itoa(page)))
		if checkPermissionDenied(err) {
			access.StatusesDenied = true
			statuses, statusTotal = nil, 0
			break
		}
		if err != nil {
			return ChecksNone, nil, err
		}
		var combined struct {
			Total    int      `json:"total_count"`
			Statuses []status `json:"statuses"`
		}
		if err := json.Unmarshal(body, &combined); err != nil {
			return ChecksNone, nil, err
		}
		if page > 1 && combined.Total != statusTotal {
			return ChecksNone, nil, fmt.Errorf("commit statuses changed while paging; cannot assert current-head CI passed")
		}
		statusTotal = combined.Total
		statuses = append(statuses, combined.Statuses...)
		if len(combined.Statuses) < 100 || len(statuses) >= statusTotal {
			break
		}
	}
	if statusTotal > len(statuses) {
		return ChecksNone, nil, fmt.Errorf("commit statuses are incomplete; cannot assert current-head CI passed")
	}
	failed, running, passed := false, false, false
	for _, s := range statuses {
		switch s.State {
		case "failure", "error":
			failed = true
		case "pending":
			running = true
		case "success":
			passed = true
		}
	}
	type run struct {
		App struct {
			ID int `json:"id"`
		} `json:"app"`
		Name        string     `json:"name"`
		Status      string     `json:"status"`
		Conclusion  string     `json:"conclusion"`
		HTMLURL     string     `json:"html_url"`
		StartedAt   *time.Time `json:"started_at"`
		CompletedAt *time.Time `json:"completed_at"`
	}
	var checkRuns []run
	runTotal := 0
	for page := 1; page <= checkPagesMost; page++ {
		body, _, err := c.readChecks(ctx, owner, repo, "check-runs", c.repoURL(owner, repo, "/commits/"+url.PathEscape(sha)+"/check-runs?per_page=100&page="+strconv.Itoa(page)))
		if checkPermissionDenied(err) {
			access.RunsDenied = true
			checkRuns, runTotal = nil, 0
			break
		}
		if err != nil {
			return ChecksNone, nil, err
		}
		var runs struct {
			Total     int   `json:"total_count"`
			CheckRuns []run `json:"check_runs"`
		}
		if err := json.Unmarshal(body, &runs); err != nil {
			return ChecksNone, nil, err
		}
		if page > 1 && runs.Total != runTotal {
			return ChecksNone, nil, fmt.Errorf("check runs changed while paging; cannot assert current-head CI passed")
		}
		runTotal = runs.Total
		checkRuns = append(checkRuns, runs.CheckRuns...)
		if len(runs.CheckRuns) < 100 || len(checkRuns) >= runTotal {
			break
		}
	}
	if runTotal > len(checkRuns) {
		return ChecksNone, nil, fmt.Errorf("check runs are incomplete; cannot assert current-head CI passed")
	}
	var out []CheckRun
	for _, s := range statuses {
		conclusion := s.State
		status := "completed"
		if s.State == "pending" {
			status = "in_progress"
			conclusion = ""
		}
		if s.State == "error" {
			conclusion = "failure"
		}
		out = append(out, CheckRun{Source: "status", Name: s.Context, Status: status, Conclusion: conclusion, URL: s.URL})
	}
	for _, r := range checkRuns {
		c := CheckRun{Source: "check_run", AppID: r.App.ID, Name: r.Name, Status: r.Status, Conclusion: r.Conclusion, URL: r.HTMLURL}
		if r.StartedAt != nil {
			c.StartedAt = r.StartedAt.UTC()
		}
		if r.CompletedAt != nil {
			c.CompletedAt = r.CompletedAt.UTC()
		}
		out = append(out, c)
		if r.Status != "completed" {
			running = true
			continue
		}
		switch r.Conclusion {
		case "failure", "timed_out", "cancelled", "action_required", "startup_failure":
			failed = true
		case "success":
			passed = true
		}
	}
	var accessErr error
	if access.RunsDenied || access.StatusesDenied {
		accessErr = access
	}
	switch {
	case failed:
		return ChecksFailed, out, accessErr
	case running:
		return ChecksRunning, out, accessErr
	case passed:
		return ChecksPassed, out, accessErr
	}
	return ChecksNone, out, accessErr
}
