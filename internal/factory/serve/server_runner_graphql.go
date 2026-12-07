package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// ── A JOB'S GRAPHQL THROUGH ITS GITHUB API DOOR ────────────────────────────
//
// A GraphQL query can name any repository, so the door does not forward
// GraphQL as such. It forwards only the operations a job sends to follow up
// its pull request ([jobGraphQLOps]), matched word for word, with exactly
// the variables each takes, and only when they reach the job's own
// repository:
//
//   - reviewThreads names the repository in its variables, which must be the
//     job's;
//   - every other operation names a node by id, which the door first asks
//     GitHub about with the starter's access ([jobGraphQLNodeQuery]): it must
//     be of the operation's kind and in the job's repository.
//
// Anything else, another mutation included, is refused before it reaches
// GitHub. Each call is recorded like the door's REST calls, as graphql/{op}.

const (
	jobGraphQLCap       = 64 << 10
	jobGraphQLOnly      = "A job's GitHub API door opens the GraphQL a job sends to follow up its pull request only."
	jobGraphQLOtherRepo = "This job's GitHub API door opens its own repository's pull requests only."
	// jobGraphQLNodeQuery is the door's own question about a node id: its
	// kind and its repository.
	jobGraphQLNodeQuery = "query($id:ID!){node(id:$id){__typename ... on PullRequest{repository{nameWithOwner}} ... on PullRequestReviewThread{repository{nameWithOwner}}}}"
)

// jobGraphQLOp is one GraphQL operation the door opens: the name it is
// recorded by, the node kind its $id must be ("" when it names the
// repository in $owner and $repo), and its variables with their JSON kinds.
type jobGraphQLOp struct {
	query string
	name  string
	node  string
	vars  map[string]string
}

// jobGraphQLOps are the operations a job sends ([forge.GraphQLMarkReady] and
// the rest), keyed by their exact query.
var jobGraphQLOps = map[string]jobGraphQLOp{
	forge.GraphQLMarkReady:      {name: "markPullRequestReadyForReview", node: "PullRequest", vars: map[string]string{"id": "id"}},
	forge.GraphQLResolveThread:  {name: "resolveReviewThread", node: "PullRequestReviewThread", vars: map[string]string{"id": "id"}},
	forge.GraphQLThreadComments: {name: "reviewThreadComments", node: "PullRequestReviewThread", vars: map[string]string{"id": "id", "cursor": "cursor"}},
	forge.GraphQLReviewThreads:  {name: "reviewThreads", vars: map[string]string{"owner": "name", "repo": "name", "number": "number", "cursor": "cursor"}},
}

// jobGraphQL is POST {door}/graphql.
func (h *Handler) jobGraphQL(w http.ResponseWriter, r *http.Request, job int) {
	call := &api.FactoryGitCall{Job: job, Door: api.FactoryDoorAPI, Method: r.Method, Class: "graphql"}
	rec := &doorStatus{ResponseWriter: w}
	defer h.auditJobDoor(call, rec)
	key, ok := h.jobDoorOpen(rec, r, job, "", call)
	if !ok {
		return
	}
	it, err := h.config.Store.Get(job)
	if err != nil {
		http.Error(rec, jobGitNotHeld, http.StatusForbidden)
		return
	}
	repo := factory.RepoOf(it)
	call.Repo = repo
	body, err := io.ReadAll(io.LimitReader(r.Body, jobGraphQLCap+1))
	if err != nil || len(body) > jobGraphQLCap {
		http.Error(rec, jobGraphQLOnly, http.StatusNotFound)
		return
	}
	op, vars, ok := parseJobGraphQL(body)
	if !ok {
		http.Error(rec, jobGraphQLOnly, http.StatusNotFound)
		return
	}
	call.Class = "graphql/" + op.name
	if op.node == "" {
		owner, _ := vars["owner"].(string)
		name, _ := vars["repo"].(string)
		ok = repo != "" && strings.EqualFold(owner+"/"+name, repo)
	} else {
		id, _ := vars["id"].(string)
		ok = h.jobGraphQLNodeIn(r.Context(), key, id, op.node, repo)
	}
	if !ok {
		http.Error(rec, jobGraphQLOtherRepo, http.StatusForbidden)
		return
	}
	// GITHUB IS SENT WHAT WAS CHECKED, rebuilt, and no query in the address.
	checked, err := json.Marshal(map[string]any{"query": op.query, "variables": vars})
	if err != nil {
		http.Error(rec, jobGraphQLOnly, http.StatusNotFound)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(checked))
	r.ContentLength = int64(len(checked))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Del("Content-Encoding")
	r.URL.RawQuery = ""
	h.proxyJobAPI(rec, r, "graphql", key)
}

// parseJobGraphQL reads body as one of [jobGraphQLOps] with exactly its
// variables, each of its kind. Keys are matched exactly, never without regard
// to case, and the caller forwards the body this answers, rebuilt from what
// was checked, never the bytes it was sent.
func parseJobGraphQL(body []byte) (jobGraphQLOp, map[string]any, bool) {
	var top map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(body))
	if dec.Decode(&top) != nil || dec.More() {
		return jobGraphQLOp{}, nil, false
	}
	var req struct {
		Query     string
		Variables map[string]any
	}
	for key, raw := range top {
		var err error
		switch key {
		case "query":
			err = json.Unmarshal(raw, &req.Query)
		case "variables":
			vars := json.NewDecoder(bytes.NewReader(raw))
			vars.UseNumber()
			err = vars.Decode(&req.Variables)
		default:
			return jobGraphQLOp{}, nil, false
		}
		if err != nil {
			return jobGraphQLOp{}, nil, false
		}
	}
	op, ok := jobGraphQLOps[req.Query]
	if !ok || len(req.Variables) > len(op.vars) {
		return jobGraphQLOp{}, nil, false
	}
	op.query = req.Query
	for name, kind := range op.vars {
		v, present := req.Variables[name]
		switch kind {
		case "id":
			s, isString := v.(string)
			ok = isString && s != "" && len(s) <= 200
		case "name":
			s, isString := v.(string)
			ok = isString && gitName.MatchString(s)
		case "number":
			n, isNumber := v.(json.Number)
			ok = isNumber && jobAPINumber.MatchString(n.String())
		case "cursor":
			s, isString := v.(string)
			ok = !present || v == nil || isString && len(s) <= 200
		}
		if !ok || !present && kind != "cursor" {
			return jobGraphQLOp{}, nil, false
		}
	}
	for name := range req.Variables {
		if _, known := op.vars[name]; !known {
			return jobGraphQLOp{}, nil, false
		}
	}
	return op, req.Variables, true
}

// jobGraphQLNodeIn asks GitHub, with key, whether node id is a kind in repo.
func (h *Handler) jobGraphQLNodeIn(ctx context.Context, key, id, kind, repo string) bool {
	if repo == "" {
		return false
	}
	payload, err := json.Marshal(map[string]any{"query": jobGraphQLNodeQuery, "variables": map[string]any{"id": id}})
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	target := h.runnerGitHubAPI()
	target.Path = strings.TrimRight(target.Path, "/") + "/graphql"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := (&http.Client{Transport: h.runnerGitTransport(), CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}).Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	var reply struct {
		Data struct {
			Node *struct {
				Type       string `json:"__typename"`
				Repository struct {
					Name string `json:"nameWithOwner"`
				} `json:"repository"`
			} `json:"node"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil || reply.Data.Node == nil {
		return false
	}
	return reply.Data.Node.Type == kind && strings.EqualFold(reply.Data.Node.Repository.Name, repo)
}
